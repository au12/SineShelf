package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/au12/SineShelf/internal/tags"
)

// Every file goes to ffmpeg as a separate process, so a damaged one can only stop that process.
// It may open local files of these kinds and nothing else.
var guard = []string{"-protocol_whitelist", "file,pipe", "-format_whitelist", "wav,w64,aiff,flac,mp3,mov,aac,caf,ogg,asf,amr,amrnb,amrwb,au,ape,wv,tta,dsf,voc,dss,gsm,matroska,ac3,oma,alac"}

func tool(ctx context.Context, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = 3 * time.Second
	return c
}

func ffmpegArgs(in string, before, after []string) []string {
	a := slices.Concat([]string{"-v", "error", "-nostdin", "-threads", "1"}, before, guard, []string{"-i", in}, after)
	return a
}

// soundHash is a checksum of the stored sound alone, the same whatever labels a file carries.
func soundHash(ctx context.Context, p string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, 20*time.Minute)
	defer stop()
	out, err := tool(ctx, "ffmpeg", ffmpegArgs(p, nil, []string{"-map", "0:a:0", "-c", "copy", "-f", "hash", "-hash", "sha256", "-"})...).Output()
	s := strings.TrimSpace(string(out))
	if err == nil && !strings.HasPrefix(s, "SHA256=") {
		err = errors.New("no sound found")
	}
	return s, err
}

func (l *Library) probe(ctx context.Context, was *Rec) *Rec {
	r := &Rec{ID: was.ID, Path: was.Path, Size: was.Size, Mod: was.Mod, Probed: true}
	r.Who, r.Tags = []string{}, []string{}
	if _, err := l.root.Stat(r.Path); err != nil {
		r.Err = "It can't be opened"
		return r
	}
	ctx, stop := context.WithTimeout(ctx, time.Minute)
	defer stop()
	out, err := tool(ctx, "ffprobe", slices.Concat([]string{"-v", "error", "-of", "json", "-show_format", "-show_streams"}, guard, []string{"-i", l.abs(r.Path)})...).Output()
	var j struct {
		Format struct {
			Duration string
			Tags     map[string]string
		}
		Streams []struct {
			CodecType  string `json:"codec_type"`
			CodecName  string `json:"codec_name"`
			SampleRate string `json:"sample_rate"`
			Channels   int
			Bits       int    `json:"bits_per_sample"`
			RawBits    string `json:"bits_per_raw_sample"`
			Duration   string
			Tags       map[string]string
		}
	}
	json.Unmarshal(out, &j)
	m := map[string]string{}
	found := false
	for _, s := range j.Streams {
		if s.CodecType != "audio" || found {
			continue
		}
		found = true
		r.Codec, r.Channels, r.Bits = s.CodecName, s.Channels, s.Bits
		r.Rate, _ = strconv.Atoi(s.SampleRate)
		if r.Bits == 0 {
			r.Bits, _ = strconv.Atoi(s.RawBits)
		}
		r.Dur, _ = strconv.ParseFloat(s.Duration, 64)
		for k, v := range s.Tags {
			m[strings.ToUpper(k)] = v
		}
	}
	if err != nil || !found {
		r.Err = "No sound can be read from this file. The recorder may not have finished it"
	}
	if d, _ := strconv.ParseFloat(j.Format.Duration, 64); d > 0 {
		r.Dur = d
	}
	if math.IsNaN(r.Dur) || math.IsInf(r.Dur, 0) || r.Dur < 0 {
		r.Dur = 0
	}
	for k, v := range j.Format.Tags {
		m[strings.ToUpper(k)] = v
	}
	get := func(ks ...string) string {
		for _, k := range ks {
			if v := strings.TrimSpace(strings.ToValidUTF8(m[k], "")); v != "" {
				return v
			}
		}
		return ""
	}
	for k, v := range tags.Lists(l.abs(r.Path)) {
		m[k] = strings.Join(v, "; ")
	}
	r.Labels = labelsFrom(get)
	r.Key = cleanKey(get("SINESHELF_ID"))
	r.OrigName, r.OrigDate = get("ORIGINALFILENAME", "TOFN"), get("ORIGINALFILEDATE")
	r.Device = get("COM.APPLE.QUICKTIME.MODEL", "COM.ANDROID.MODEL", "ENCODED_BY", "ORIGINATOR")
	if d := get("ORIGINATION_DATE", "COM.APPLE.QUICKTIME.CREATIONDATE", "CREATION_TIME"); len(d) >= 10 {
		d = strings.NewReplacer(":", "-", "/", "-", "_", "-").Replace(d[:10]) + d[10:]
		if t, err := time.Parse(time.RFC3339, d); err == nil && strings.HasSuffix(d, "Z") {
			d = t.In(time.Local).Format("2006-01-02T15:04:05") // phones store UTC; people remember local time
		}
		if goodDate(d[:10]) {
			r.Made = d
		}
	}
	l.readSidecar(r)
	return r
}

// goodDate refuses the dates a recorder shows when nobody set its clock.
func goodDate(d string) bool {
	t, err := time.Parse("2006-01-02", d)
	return err == nil && t.Year() >= 1985 && t.Before(time.Now().Add(24*time.Hour)) && !(t.YearDay() == 1 && (t.Year() == 2000 || t.Year() == 1990 || t.Year() == 2010 || t.Year() == 2020))
}

// ---- analysis: one pass gives the waveform, the levels, the loudness and the checksum ----

const perSec = 25 // columns of waveform a second; each is peak left, peak right, level left, level right

type biquad struct{ b0, b1, b2, a1, a2 float64 }

// The two filters of ITU-R BS.1770 at 48 kHz.
var shelfF = biquad{1.53512485958697, -2.69169618940638, 1.19839281085285, -1.69065929318241, 0.73248077421585}
var highF = biquad{1, -2, 1, -1.99004745483398, 0.99007225036621}

func (l *Library) analyze(ctx context.Context, was *Rec) *Rec {
	r := was.clone()
	r.Analyzed = true
	if r.Err != "" {
		return r
	}
	ctx, stop := context.WithTimeout(ctx, time.Hour)
	defer stop()
	hr, hw, err := os.Pipe()
	if err != nil {
		return was
	}
	defer hr.Close()
	cmd := tool(ctx, "ffmpeg", ffmpegArgs(l.abs(r.Path), nil, []string{"-map", "0:a:0", "-ac", "2", "-ar", "48000", "-f", "f32le", "pipe:1", "-map", "0:a:0", "-c", "copy", "-f", "hash", "-hash", "sha256", "pipe:3"})...)
	cmd.ExtraFiles = []*os.File{hw}
	out, err := cmd.StdoutPipe()
	if err != nil {
		hw.Close()
		return was
	}
	if err := cmd.Start(); err != nil {
		hw.Close()
		return was
	}
	syscall.Setpriority(syscall.PRIO_PGRP, cmd.Process.Pid, 15)
	hw.Close()
	hash := make(chan string, 1)
	go func() { b, _ := io.ReadAll(io.LimitReader(hr, 200)); hash <- strings.TrimSpace(string(b)) }()

	const win = 48000 / perSec
	in := bufio.NewReaderSize(out, 1<<18)
	buf := make([]byte, win*8)
	var cols []byte
	var energy []float64 // a value every 40 ms, filtered as the ear hears
	var st [2][4]float64
	var side [2]float64
	frames := 0
	for {
		n, e := io.ReadFull(in, buf)
		k := n / 8
		if k > 0 {
			var pk, sq [2]float64
			sum := 0.0
			for i := range k {
				for c := range 2 {
					v := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[i*8+c*4:])))
					if v != v || v > 16 || v < -16 {
						v = 0
					}
					pk[c] = max(pk[c], math.Abs(v))
					sq[c] += v * v
					s := &st[c]
					y := shelfF.b0*v + s[0]
					s[0] = shelfF.b1*v - shelfF.a1*y + s[1]
					s[1] = shelfF.b2*v - shelfF.a2*y
					w := y + s[2]
					s[2] = highF.b1*y - highF.a1*w + s[3]
					s[3] = y - highF.a2*w
					sum += w * w
				}
			}
			frames += k
			side[0] += sq[0]
			side[1] += sq[1]
			lvl := func(x float64) byte { return byte(max(0, min(255, (10*math.Log10(x/float64(k)+1e-12)+60)*255/60))) }
			amp := func(x float64) byte { return byte(min(255, math.Ceil(x*255))) }
			cols = append(cols, amp(pk[0]), amp(pk[1]), lvl(sq[0]), lvl(sq[1]))
			energy = append(energy, sum/float64(k))
		}
		if e != nil {
			break
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return was
	}
	if len(cols) == 0 {
		r.Err = "No sound can be read from this file. The recorder may not have finished it"
		return r
	}
	r.Hash = <-hash
	if d := float64(frames) / 48000; math.Abs(d-r.Dur) > .5 || r.Dur == 0 {
		r.Dur = d // the header was wrong; the sound isn't
	}
	r.Loud = loudness(energy)
	r.Mini = mini(cols, 58)
	r.First, r.Spots = lively(cols)
	a, b := 10*math.Log10(side[0]/float64(frames)+1e-12), 10*math.Log10(side[1]/float64(frames)+1e-12)
	switch {
	case a < -65 && b < -65:
		r.Flaw = "silent"
	case r.Channels == 2 && a-b > 40:
		r.Flaw = "left"
	case r.Channels == 2 && b-a > 40:
		r.Flaw = "right"
	}
	if err := os.WriteFile(filepath.Join(l.data, "peaks", r.ID), cols, 0o644); err != nil {
		l.log.Warn("analyze", "can't store a waveform: "+plainErr(err))
	}
	return r
}

func loudness(e []float64) float64 {
	const w = perSec * 2 / 5 // 400 ms
	gated := func(floor float64) float64 {
		s, n := 0.0, 0
		for i := 0; i+w <= max(len(e), w); i += w / 4 {
			x := 0.0
			for _, v := range e[i:min(i+w, len(e))] {
				x += v
			}
			if x /= float64(min(w, len(e)-i)); x > floor {
				s += x
				n++
			}
		}
		if n == 0 {
			return 0
		}
		return s / float64(n)
	}
	abs := math.Pow(10, (-70+.691)/10)
	m := gated(abs)
	if m == 0 {
		return -99
	}
	return math.Round((-.691+10*math.Log10(gated(max(m/10, abs))))*10) / 10
}

func mini(cols []byte, n int) []byte {
	out := make([]byte, n)
	k := len(cols) / 4
	top := byte(1)
	for i := range n {
		for j := i * k / n; j < max((i+1)*k/n, i*k/n+1) && j < k; j++ {
			out[i] = max(out[i], cols[j*4], cols[j*4+1])
		}
		top = max(top, out[i])
	}
	for i := range out {
		out[i] = byte(int(out[i]) * 255 / int(top))
	}
	return out
}

// lively finds where the sound starts and the liveliest moments, spread over the whole recording.
func lively(cols []byte) (first float64, spots []float64) {
	k := len(cols) / 4
	lv := make([]float64, k)
	top := 0.0
	for i := range lv {
		lv[i] = float64(max(cols[i*4+2], cols[i*4+3]))
		top = max(top, lv[i])
	}
	floor := max(top-25*255/60., 40)
	for i, v := range lv {
		if v >= floor {
			first = max(0, float64(i)/perSec-.3)
			break
		}
	}
	const w = perSec * 5 / 2
	n := min(11, k/(w*2))
	for i := range n {
		a, b := i*k/n, (i+1)*k/n-w
		best, at, sum := -1.0, a, 0.0
		for j := a; j < a+w; j++ {
			sum += lv[j]
		}
		for j := a; ; j++ {
			if sum > best {
				best, at = sum, j
			}
			if j >= b {
				break
			}
			sum += lv[j+w] - lv[j]
		}
		spots = append(spots, float64(at)/perSec)
	}
	return first, spots
}

// ---- sound for the browser ----

const pcmRate, pcmSecs = 24000, 10

var pcmSlots = make(chan struct{}, 4)

// pcm is ten seconds of plain samples, for scrubbing by hand.
func (l *Library) pcm(ctx context.Context, r *Rec, n int) ([]byte, error) {
	select {
	case pcmSlots <- struct{}{}:
		defer func() { <-pcmSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	return tool(ctx, "ffmpeg", ffmpegArgs(l.abs(r.Path), []string{"-ss", strconv.Itoa(n * pcmSecs)}, []string{"-map", "0:a:0", "-t", strconv.Itoa(pcmSecs), "-ac", "1", "-ar", strconv.Itoa(pcmRate), "-f", "s16le", "-"})...).Output()
}

type listenJob struct {
	done chan struct{}
	err  error
}

var listenMu sync.Mutex
var listenJobs = map[string]*listenJob{}
var listenSlot = make(chan struct{}, 1)

func (l *Library) listenPath(r *Rec) string {
	h := r.ID
	if r.Hash != "" { // the same sound keeps its copy when labels change
		h = strings.TrimPrefix(r.Hash, "SHA256=")
	}
	return filepath.Join(l.data, "listen", filepath.Base(h)+".mp3")
}

// listen makes a copy the browser can play. The recording itself is never converted.
func (l *Library) listen(r *Rec) (string, *listenJob) {
	p := l.listenPath(r)
	if _, err := os.Stat(p); err == nil {
		os.Chtimes(p, time.Now(), time.Now())
		return p, nil
	}
	listenMu.Lock()
	defer listenMu.Unlock()
	if j := listenJobs[p]; j != nil {
		return p, j
	}
	j := &listenJob{done: make(chan struct{})}
	listenJobs[p] = j
	in := l.abs(r.Path)
	go func() {
		listenSlot <- struct{}{}
		defer func() { <-listenSlot }()
		ctx, stop := context.WithTimeout(context.Background(), time.Hour)
		defer stop()
		t0 := time.Now()
		var msg bytes.Buffer
		cmd := tool(ctx, "ffmpeg", ffmpegArgs(in, nil, []string{"-map", "0:a:0", "-ac", "2", "-ar", "48000", "-c:a", "libmp3lame", "-b:a", "128k", "-map_metadata", "-1", "-f", "mp3", "-y", p + ".part"})...)
		cmd.Stderr = &msg
		if j.err = cmd.Run(); j.err == nil {
			j.err = os.Rename(p+".part", p)
		} else {
			os.Remove(p + ".part")
		}
		l.log.Line("listen", r.ID+" "+plainErr(j.err), time.Since(t0))
		listenMu.Lock()
		delete(listenJobs, p)
		listenMu.Unlock()
		close(j.done)
		l.trimListen()
	}()
	return p, j
}

func (l *Library) trimListen() {
	es, _ := os.ReadDir(filepath.Join(l.data, "listen"))
	var fs []os.FileInfo
	total := int64(0)
	for _, e := range es {
		if i, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".mp3") {
			fs = append(fs, i)
			total += i.Size()
		}
	}
	slices.SortFunc(fs, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	limit := int64(l.set.get().ListenGB) << 30
	for _, f := range fs {
		if total <= limit || time.Since(f.ModTime()) < time.Hour {
			return
		}
		os.Remove(filepath.Join(l.data, "listen", f.Name()))
		total -= f.Size()
	}
}

func clock(sec float64) string {
	s := int(sec)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
