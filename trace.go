package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Trace keeps what the app has been doing. Lines hold IDs, never names, words or addresses.
type Trace struct {
	mu    sync.Mutex
	ring  []string
	warns []string
	debug func() bool
	file  string
	start time.Time
}

func (t *Trace) add(kind, s string, took time.Duration) string {
	line := fmt.Sprintf("%s %-8s %s", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), kind, strings.ReplaceAll(s, "\n", " "))
	if took > 0 {
		line += fmt.Sprintf("  %d ms", took.Milliseconds())
	}
	t.ring = append(t.ring, line)
	if len(t.ring) > 1500 {
		t.ring = slices.Clone(t.ring[500:])
	}
	return line
}
func (t *Trace) Line(kind, s string, took time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	line := t.add(kind, s, took)
	if t.debug != nil && t.debug() {
		if st, err := os.Stat(t.file); err == nil && st.Size() > 8<<20 {
			os.Rename(t.file, t.file+".old")
		}
		if f, err := os.OpenFile(t.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintln(f, line)
			f.Close()
		}
	}
}
func (t *Trace) Warn(kind, s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.warns = append(t.warns, t.add("! "+kind, s, 0))
	if len(t.warns) > 200 {
		t.warns = slices.Clone(t.warns[100:])
	}
	fmt.Println(t.warns[len(t.warns)-1])
}

type Check struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Say  string `json:"say"`
}

// checkAll walks the app's main job step by step and says in plain words where it stops.
func (l *Library) checkAll(ctx context.Context) []Check {
	var out []Check
	add := func(name string, err error, good string) bool {
		c := Check{name, err == nil, good}
		if err != nil {
			c.Say = plainErr(err)
		}
		out = append(out, c)
		return err == nil
	}
	err := l.scan()
	l.mu.RLock()
	n, left := len(l.recs), 0
	var sample *Rec
	for _, r := range l.recs {
		if !r.Analyzed && r.Err == "" {
			left++
		}
		if r.Probed && r.Err == "" && (sample == nil || r.Size < sample.Size) {
			sample = r.clone()
		}
	}
	l.mu.RUnlock()
	add("Reading the recordings folder", err, fmt.Sprintf("%d recordings found", n))

	const a, b = ".sineshelf-check", ".sineshelf-check/a"
	err = func() error {
		defer l.root.RemoveAll(a)
		if err := l.root.MkdirAll(a, 0o777); err != nil {
			return err
		}
		if err := l.root.WriteFile(b, []byte("x"), 0o666); err != nil {
			return err
		}
		old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
		if err := l.root.Chtimes(b, old, old); err != nil {
			return fmt.Errorf("file dates can't be set: %w", err)
		}
		if err := l.root.Rename(b, a+"/b"); err != nil {
			return err
		}
		st, err := l.root.Stat(a + "/b")
		if err == nil && !st.ModTime().Equal(old) {
			err = fmt.Errorf("file dates aren't kept")
		}
		return err
	}()
	add("Changing files there", err, "Files can be written, renamed and dated")
	add("Writing to /data", os.WriteFile(filepath.Join(l.data, ".check"), nil, 0o644), "It works")
	os.Remove(filepath.Join(l.data, ".check"))
	var fs syscall.Statfs_t
	if err := syscall.Statfs(l.data, &fs); err == nil {
		free := float64(fs.Bavail) * float64(fs.Bsize) / 1e9
		var e error
		if free < 1 {
			e = fmt.Errorf("only %.1f GB is free", free)
		}
		add("Room in /data", e, fmt.Sprintf("%.0f GB free", free))
	}
	v, err := tool(ctx, "ffmpeg", "-version").Output()
	s, _, _ := strings.Cut(string(v), " Copyright")
	add("The decoder", err, s)
	if sample != nil {
		b, err := l.pcm(ctx, sample, 0)
		if err == nil && len(b) == 0 {
			err = fmt.Errorf("a recording gave no sound")
		}
		add("Playing a recording", err, "Sound comes out")
	}
	if left > 0 {
		add("Waveforms", nil, fmt.Sprintf("%d still to draw. This runs by itself", left))
	} else {
		add("Waveforms", nil, "All drawn")
	}
	return out
}

func (l *Library) report(ctx context.Context, w io.Writer) error {
	z := zip.NewWriter(w)
	cs := l.checkAll(ctx)
	var b strings.Builder
	fmt.Fprintf(&b, "# SineShelf %s report\n\n%s, up %s, %s/%s\n\nNames of recordings and folders, labels, addresses and passwords are left out.\n\n", version, time.Now().UTC().Format(time.RFC3339), time.Since(l.log.start).Round(time.Second), runtime.GOOS, runtime.GOARCH)
	bad := 0
	for _, c := range cs {
		m := "ok "
		if !c.OK {
			m = "BAD"
			bad++
		}
		fmt.Fprintf(&b, "- %s **%s:** %s\n", m, c.Name, c.Say)
	}
	if bad == 0 {
		b.WriteString("\nEvery check passed.\n")
	}
	type kind struct{ N, Failed, Sidecar int }
	kinds := map[string]*kind{}
	l.mu.RLock()
	for _, r := range l.recs {
		k := strings.ToLower(filepath.Ext(r.Path)) + " " + r.Codec
		if kinds[k] == nil {
			kinds[k] = &kind{}
		}
		kinds[k].N++
		if r.Err != "" {
			kinds[k].Failed++
		}
		if r.Sidecar {
			kinds[k].Sidecar++
		}
	}
	l.mu.RUnlock()
	l.log.mu.Lock()
	warns, ring := slices.Clone(l.log.warns), slices.Clone(l.log.ring)
	l.log.mu.Unlock()
	b.WriteString("\n## Newest trouble\n\n")
	if len(warns) == 0 {
		b.WriteString("None since the last start.\n")
	}
	for _, x := range warns[max(0, len(warns)-25):] {
		b.WriteString("    " + x + "\n")
	}
	put := func(name string, data []byte) {
		if f, err := z.Create(name); err == nil {
			f.Write(data)
		}
	}
	put("summary.md", []byte(b.String()))
	put("timeline.log", []byte(strings.Join(ring, "\n")))
	st, _ := json.MarshalIndent(map[string]any{"version": version, "settings": l.set.get(), "kinds": kinds, "goroutines": runtime.NumGoroutine()}, "", "  ")
	put("state.json", st)
	if d, err := os.ReadFile(l.log.file); err == nil {
		put("debug.log", d)
	}
	return z.Close()
}
