package main

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/au12/SineShelf/internal/tags"
	"github.com/au12/SineShelf/internal/when"
)

func (n Labels) fields(r *Rec) tags.Fields {
	f := tags.Fields{"TITLE": n.Title, "DATE": when.Parse(n.When).Plain, "DATE_EDTF": n.When, "ARTIST": strings.Join(n.Who, "; "), "LOCATION": n.Where, "MEDIA": n.Source,
		"KEYWORDS": strings.Join(n.Tags, "; "), "COMMENT": n.Notes, "ORIGINALFILENAME": r.OrigName, "ORIGINALFILEDATE": r.OrigDate, "SINESHELF_ID": r.Key, "RATING": ""}
	if n.Star {
		f["RATING"] = "100"
	}
	return f
}

func split(s string) []string {
	out := []string{}
	for p := range strings.SplitSeq(s, ";") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func labelsFrom(get func(...string) string) Labels {
	n := Labels{Title: get("TITLE"), Who: split(get("ARTIST")), Where: get("LOCATION"), Source: get("MEDIA", "TMED"), Tags: split(get("KEYWORDS")), Notes: strings.ReplaceAll(get("COMMENT"), "\r\n", "\n")}
	n.When = get("DATE_EDTF")
	if n.When == "" {
		if d, ok := when.Say(strings.TrimSpace(get("DATE")[:min(10, len(get("DATE")))])); ok { // the time of day, if any, isn't kept
			n.When = d.EDTF
		}
	}
	switch get("RATING") {
	case "100", "80", "4", "5":
		n.Star = true
	}
	return n
}

// setLabels stores labels in the file, or beside it when the file has no safe place for them.
func (l *Library) setLabels(ctx context.Context, r *Rec, n Labels) error {
	p := l.abs(r.Path)
	st, err := l.root.Stat(r.Path)
	if err != nil {
		return errGone
	}
	if st.Size() != r.Size || st.ModTime().UnixNano() != r.Mod {
		go l.scan()
		return errors.New("this file is still being written, or was just changed by another program. Try again in a moment")
	}
	if r.OrigName == "" {
		r.OrigName, r.OrigDate = r.base(), st.ModTime().UTC().Format(time.RFC3339)
	}
	if r.Key == "" {
		r.Key = newID()
	}
	keepAt := l.keepAt(r)
	kept, _ := os.ReadFile(keepAt)
	keep := func(b []byte) error {
		if b == nil {
			return os.Remove(keepAt)
		}
		return os.WriteFile(keepAt, b, 0o644)
	}
	err = tags.ErrSidecar
	if !l.set.get().NeverTouch && !r.Sidecar {
		t0 := time.Now()
		// Only what changed is written. A date or rating we don't understand stays as another program left it.
		now, was := n.fields(r), r.Labels.fields(r)
		for k, v := range now {
			if v == was[k] && !strings.HasPrefix(k, "ORIGINAL") && k != "SINESHELF_ID" {
				delete(now, k)
			}
		}
		err = tags.Write(ctx, p, now, soundHash, kept, keep)
		l.log.Line("save", r.ID+" "+plainErr(err), time.Since(t0))
	}
	if errors.Is(err, tags.ErrSidecar) {
		err = l.writeSidecar(r, n)
		r.Sidecar = true
	}
	if err != nil {
		return err
	}
	if st, err = l.root.Stat(r.Path); err != nil {
		return err
	}
	r.Labels, r.Size, r.Mod = n, st.Size(), st.ModTime().UnixNano()
	l.update(r.ID, func(x *Rec) {
		l.moves++
		x.Labels, x.Size, x.Mod, x.OrigName, x.OrigDate, x.Sidecar, x.Key = n, r.Size, r.Mod, r.OrigName, r.OrigDate, r.Sidecar, r.Key
	})
	return nil
}

var sideKeys = []struct{ show, key string }{{"Title", "TITLE"}, {"When", "DATE_EDTF"}, {"Who", "ARTIST"}, {"Where", "LOCATION"}, {"Source", "MEDIA"}, {"Tags", "KEYWORDS"}, {"Star", "RATING"}, {"First name", "ORIGINALFILENAME"}, {"First date", "ORIGINALFILEDATE"}, {"ID", "SINESHELF_ID"}}

func (l *Library) writeSidecar(r *Rec, n Labels) error {
	f := n.fields(r)
	var b strings.Builder
	for _, k := range sideKeys {
		if f[k.key] != "" {
			b.WriteString(k.show + ": " + f[k.key] + "\n")
		}
	}
	if n.Notes != "" {
		b.WriteString("\n" + n.Notes + "\n")
	}
	p := r.Path + sidecarExt
	tmp := path.Join(path.Dir(p), tags.TempPrefix+"labels")
	if err := l.root.WriteFile(tmp, []byte(b.String()), 0o666); err != nil {
		return err
	}
	return l.root.Rename(tmp, p)
}

func (l *Library) readSidecar(r *Rec) bool {
	b, err := l.root.ReadFile(r.Path + sidecarExt)
	if err != nil || len(b) > 1<<20 {
		return false
	}
	head, notes, _ := strings.Cut(string(b), "\n\n")
	m := map[string]string{"COMMENT": strings.TrimSpace(notes)}
	for line := range strings.Lines(head) {
		k, v, _ := strings.Cut(line, ":")
		for _, s := range sideKeys {
			if s.show == k {
				m[s.key] = strings.TrimSpace(v)
			}
		}
	}
	r.Labels = labelsFrom(func(ks ...string) string { return m[ks[0]] })
	r.OrigName, r.OrigDate, r.Sidecar = m["ORIGINALFILENAME"], m["ORIGINALFILEDATE"], true
	r.Key = cmp.Or(cleanKey(m["SINESHELF_ID"]), r.Key)
	return true
}

// restore gives back the file exactly as it was before SineShelf first saved a label, under its first name.
func (l *Library) restore(ctx context.Context, id string) (*Rec, error) {
	l.write.Lock()
	defer l.write.Unlock()
	r := l.get(id)
	if r == nil {
		return nil, errGone
	}
	name := r.OrigName
	kept, err := os.ReadFile(l.keepAt(r))
	switch {
	case err == nil:
		if err := tags.Restore(l.abs(r.Path), kept); err != nil {
			return nil, err
		}
	case !r.Sidecar:
		return nil, errors.New("SineShelf has no record of this file's original")
	}
	if r.Sidecar {
		if err := l.root.Remove(r.Path + sidecarExt); err != nil {
			return nil, err
		}
	}
	if name != "" && name != r.base() && path.Base(name) == name {
		if _, err := l.move(r, path.Join(r.dir(), name)); err != nil {
			return nil, err
		}
		r = l.get(id)
	}
	st, err := l.root.Stat(r.Path)
	if err != nil {
		return nil, err
	}
	fresh := &Rec{ID: id, Path: r.Path, Size: st.Size(), Mod: st.ModTime().UnixNano()}
	fresh = l.probe(ctx, fresh)
	fresh.Analyzed, fresh.Loud, fresh.Hash, fresh.Mini, fresh.First, fresh.Spots, fresh.Flaw = r.Analyzed, r.Loud, r.Hash, r.Mini, r.First, r.Spots, r.Flaw
	l.mu.Lock()
	l.recs[id] = fresh
	l.moves++
	l.dirty = true
	l.mu.Unlock()
	var past []*Change // the file is as it was before all of these
	l.mu.Lock()
	for _, c := range l.hist {
		if c.ID == id && !c.Undone {
			c.Undone = true
			past = append(past, c)
		}
	}
	l.mu.Unlock()
	for _, c := range past {
		l.record(c)
	}
	l.record(&Change{What: "Gave back the original of", To: fresh.Path})
	l.hub.tell()
	return l.get(id), nil
}

func (l *Library) hasOriginal(r *Rec) bool {
	if r.OrigName == "" {
		return false
	}
	_, err := os.Stat(l.keepAt(r))
	return err == nil || r.Sidecar
}

func (l *Library) keepAt(r *Rec) string {
	return filepath.Join(l.data, "originals", cmp.Or(r.Key, "none"))
}

// cleanKey takes an ID from a file, which anyone may have written, before it becomes part of a path.
func cleanKey(s string) string {
	if b, err := hex.DecodeString(s); err != nil || len(b) != 6 {
		return ""
	}
	return s
}

func plainErr(err error) string {
	if err == nil {
		return "ok"
	}
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Sprintf("SineShelf isn't allowed to, running as user %d and group %d. Give them the right to write there, or change PUID and PGID", os.Getuid(), os.Getgid())
	}
	if errors.Is(err, syscall.EROFS) {
		return "The folder is mounted read-only. Make the path read/write in the container's settings"
	}
	if errors.Is(err, syscall.ENOSPC) {
		return "The disk is full"
	}
	var pe *os.PathError
	if errors.As(err, &pe) { // names of recordings are personal: say what went wrong, not where
		return pe.Op + ": " + pe.Err.Error()
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Op + ": " + le.Err.Error()
	}
	return err.Error()
}
