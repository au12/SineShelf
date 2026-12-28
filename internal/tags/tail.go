// Package tags writes labels into recordings without touching the sound.
//
// WAV, RF64, BW64 and AIFF are edited at the tail: new label chunks go behind the audio (or into
// space an earlier save left free), are made durable, and only then become visible. No byte of
// audio is ever moved or rewritten, so a crash at any step leaves a file that plays as before.
// Every other format is edited in a copy, proven to hold the same audio, and swapped in.
package tags

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

type chunk struct {
	id   string
	off  int64 // of the 8-byte header
	size int64
	list string
}

func (k chunk) end() int64 { return k.off + 8 + k.size + k.size&1 }

type container struct {
	be     bool
	end    int64 // first byte after the container
	ds64   int64 // offset of the size inside ds64, RF64 only
	chunks []chunk
}

// ErrSidecar means this file can't hold labels safely.
var ErrSidecar = errors.New("this file can't hold labels")

func order(be bool) binary.ByteOrder {
	if be {
		return binary.BigEndian
	}
	return binary.LittleEndian
}

func parse(f *os.File) (c container, err error) {
	var h [12]byte
	if _, err = f.ReadAt(h[:], 0); err != nil {
		return c, fmt.Errorf("%w: it is almost empty", ErrSidecar)
	}
	switch magic, form := string(h[:4]), string(h[8:12]); {
	case (magic == "RIFF" || magic == "RF64" || magic == "BW64") && form == "WAVE":
	case magic == "FORM" && (form == "AIFF" || form == "AIFC"):
		c.be = true
	default:
		return c, fmt.Errorf("%w: not a WAV or AIFF inside", ErrSidecar)
	}
	bo := order(c.be)
	st, err := f.Stat()
	if err != nil {
		return c, err
	}
	c.end = int64(bo.Uint32(h[4:])) + 8
	dataSize := int64(-1)
	sound := false
	for off := int64(12); off+8 <= st.Size() && off < c.end; {
		var b [12]byte
		n, e := f.ReadAt(b[:], off)
		if n < 8 {
			return c, e
		}
		k := chunk{id: string(b[:4]), off: off, size: int64(bo.Uint32(b[4:]))}
		if k.id == "LIST" && n == 12 {
			k.list = string(b[8:12])
		}
		if k.id == "ds64" {
			var d [16]byte
			if _, e := f.ReadAt(d[:], off+8); e != nil {
				return c, e
			}
			c.ds64 = off + 8
			c.end = int64(binary.LittleEndian.Uint64(d[:8])) + 8
			dataSize = int64(binary.LittleEndian.Uint64(d[8:]))
		}
		if k.id == "data" && k.size == 0xFFFFFFFF && dataSize >= 0 {
			k.size = dataSize
		}
		sound = sound || k.id == "data" || k.id == "SSND"
		c.chunks = append(c.chunks, k)
		off = k.end()
	}
	c.end += c.end & 1
	if !sound || c.end != st.Size() || len(c.chunks) == 0 || c.chunks[len(c.chunks)-1].end() != c.end {
		return c, fmt.Errorf("%w: its header and its length disagree, as when a recorder loses power", ErrSidecar)
	}
	return c, nil
}

// free is the header of an unused chunk n bytes long, marked as ours.
func (c container) free(n int64) []byte {
	b := append([]byte("JUNK\x00\x00\x00\x00"), "INFO"...)
	order(c.be).PutUint32(b[4:], uint32(n-8))
	return b[:min(int64(len(b)), n)]
}

func isLabel(k chunk) bool {
	return k.id == "id3 " || k.id == "ID3 " || k.id == "LIST" && k.list == "INFO"
}

func (c container) render(id string, d []byte) []byte {
	b := append([]byte(id), 0, 0, 0, 0)
	order(c.be).PutUint32(b[4:], uint32(len(d)))
	b = append(b, d...)
	if len(d)&1 == 1 {
		b = append(b, 0)
	}
	return b
}

func body(f *os.File, k chunk) ([]byte, error) {
	if k.size > 16<<20 {
		return nil, fmt.Errorf("%w: its labels are larger than 16 MB", ErrSidecar)
	}
	b := make([]byte, k.size)
	_, err := f.ReadAt(b, k.off+8)
	return b, err
}

// stopAfter lets tests stop a save after any step, as a power cut would.
type stopAfter int

var errStopped = errors.New("stopped for a test")

func writeTail(path string, t Fields, stop stopAfter) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	c, err := parse(f)
	if err != nil {
		return err
	}
	step := stopAfter(0)
	put := func(at int64, b []byte) error {
		if _, err := f.WriteAt(b, at); err != nil {
			return err
		}
		if err := f.Sync(); err != nil {
			return err
		}
		if step++; stop > 0 && step == stop {
			return errStopped
		}
		return nil
	}

	// What other programs wrote stays: unknown ID3 frames and unknown INFO entries.
	var oldID3, oldInfo []byte
	var old []chunk
	for _, k := range c.chunks {
		if !isLabel(k) {
			continue
		}
		old = append(old, k)
		b, err := body(f, k)
		if err != nil {
			return err
		}
		if k.id == "LIST" {
			oldInfo = b
		} else {
			oldID3 = b
		}
	}
	id3, err := renderID3(oldID3, t)
	if err != nil {
		return err
	}
	var blob []byte
	if c.be {
		blob = c.render("ID3 ", id3)
	} else {
		blob = append(c.render("LIST", renderInfo(oldInfo, t)), c.render("id3 ", id3)...)
	}

	// Space freed by an earlier save, behind the audio, is used again so the file doesn't grow with every edit.
	hasOld := len(old) > 0
	hole, room := int64(-1), int64(0)
	for i := 0; i < len(c.chunks); i++ {
		if c.chunks[i].id != "JUNK" || !ours(f, c.chunks[i]) {
			continue
		}
		j := i
		for j+1 < len(c.chunks) && c.chunks[j+1].id == "JUNK" && ours(f, c.chunks[j+1]) {
			j++
		}
		n := c.chunks[j].end() - c.chunks[i].off
		if n == int64(len(blob)) || n >= int64(len(blob))+8 {
			hole, room = c.chunks[i].off, n
			break
		}
		i = j
	}
	if hole >= 0 {
		one := c.render("JUNK", nil)
		order(c.be).PutUint32(one[4:], uint32(room-8))
		if err := put(hole, one); err != nil { // join the free chunks into one
			return err
		}
		if rest := room - int64(len(blob)); rest > 0 {
			blob = append(blob, c.free(rest)...)
		}
		if err := put(hole+8, blob[8:]); err != nil {
			return err
		}
		if err := put(hole, blob[:8]); err != nil { // one small write makes them count
			return err
		}
	} else {
		if hasOld {
			blob = append(blob, append(c.free(1024), make([]byte, 1024-12)...)...) // a little slack, so the next edits fit
		}
		newEnd := c.end + int64(len(blob))
		if c.ds64 == 0 && newEnd-8 > 0xFFFFFFFF-1<<20 {
			return fmt.Errorf("%w: it is at the 4 GB limit of its format", ErrSidecar)
		}
		if err := put(c.end, blob); err != nil {
			return err
		}
		if c.ds64 > 0 {
			err = put(c.ds64, binary.LittleEndian.AppendUint64(nil, uint64(newEnd-8)))
		} else {
			b := make([]byte, 4)
			order(c.be).PutUint32(b, uint32(newEnd-8))
			err = put(4, b)
		}
		if err != nil {
			return err
		}
	}
	for _, k := range old {
		if err := put(k.off, []byte("JUNK")); err != nil {
			return err
		}
	}
	return nil
}

// ours tells free space left by a save from padding a recorder put there.
func ours(f *os.File, k chunk) bool {
	var b [4]byte
	f.ReadAt(b[:], k.off+8)
	return string(b[:3]) == "ID3" || string(b[:]) == "INFO" || k.size < 4
}

func synch(n int) []byte {
	return []byte{byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}
}

var id3Frames = map[string]string{"TITLE": "TIT2", "DATE": "TDRC", "ARTIST": "TPE1", "MEDIA": "TMED", "ORIGINALFILENAME": "TOFN"}

// eachFrame walks an ID3v2.3 or 2.4 tag.
func eachFrame(b []byte, fn func(id string, d []byte, flags byte)) error {
	if len(b) < 10 || string(b[:3]) != "ID3" {
		return nil
	}
	ver, flags := b[3], b[5]
	if ver < 3 || ver > 4 || flags != 0 {
		return fmt.Errorf("%w: it has old-style labels from another program", ErrSidecar)
	}
	size := int(b[6])<<21 | int(b[7])<<14 | int(b[8])<<7 | int(b[9])
	b = b[10:min(10+size, len(b))]
	for len(b) > 10 && b[0] != 0 {
		n := int(binary.BigEndian.Uint32(b[4:]))
		if ver == 4 {
			n = int(b[4])<<21 | int(b[5])<<14 | int(b[6])<<7 | int(b[7])
		}
		if n < 0 || n > len(b)-10 {
			return fmt.Errorf("%w: its labels are damaged", ErrSidecar)
		}
		fn(string(b[:4]), b[10:10+n], b[9])
		b = b[10+n:]
	}
	return nil
}

func renderID3(old []byte, t Fields) ([]byte, error) {
	var fr bytes.Buffer
	frame := func(id string, b []byte) {
		fr.WriteString(id)
		fr.Write(synch(len(b)))
		fr.Write([]byte{0, 0})
		fr.Write(b)
	}
	set := func(k string) bool { _, ok := t[k]; return ok }
	mine := map[string]bool{"COMM": set("COMMENT"), "TYER": set("DATE"), "TDAT": set("DATE")}
	for k, id := range id3Frames {
		mine[id] = set(k)
	}
	var bad error
	if len(old) > 10 {
		err := eachFrame(old, func(id string, d []byte, flags byte) {
			known := mine[id]
			if id == "TXXX" && len(d) > 1 {
				name, _, _ := bytes.Cut(d[1:], []byte{0})
				known = set(strings.ToUpper(string(name)))
			}
			if !known {
				if flags != 0 {
					bad = fmt.Errorf("%w: another program compressed its labels", ErrSidecar)
				}
				frame(id, d)
			}
		})
		if err != nil {
			bad = err
		}
	}
	if bad != nil {
		return nil, bad
	}
	for _, k := range Keys {
		v := t[k]
		if v == "" {
			continue
		}
		switch id := id3Frames[k]; {
		case k == "COMMENT":
			frame("COMM", append([]byte{3, 'e', 'n', 'g', 0}, v...))
		case id != "":
			frame(id, append([]byte{3}, v...))
		default:
			frame("TXXX", append([]byte{3}, k+"\x00"+v...))
		}
	}
	return append(append([]byte{'I', 'D', '3', 4, 0, 0}, synch(fr.Len())...), fr.Bytes()...), nil
}

var infoIDs = []struct{ id, key string }{{"INAM", "TITLE"}, {"IART", "ARTIST"}, {"ICRD", "DATE"}, {"IMED", "MEDIA"}, {"IKEY", "KEYWORDS"}, {"ICMT", "COMMENT"}}

func renderInfo(old []byte, t Fields) []byte {
	b := []byte("INFO")
	add := func(id string, v []byte) {
		b = append(b, id...)
		b = binary.LittleEndian.AppendUint32(b, uint32(len(v)))
		b = append(b, v...)
		if len(v)&1 == 1 {
			b = append(b, 0)
		}
	}
	if len(old) > 4 {
		for o := old[4:]; len(o) >= 8; {
			n := int(binary.LittleEndian.Uint32(o[4:]))
			if n > len(o)-8 {
				break
			}
			id := string(o[:4])
			if !slices.ContainsFunc(infoIDs, func(x struct{ id, key string }) bool { _, set := t[x.key]; return x.id == id && set }) {
				add(id, o[8:8+n])
			}
			o = o[min(len(o), 8+n+n&1):]
		}
	}
	for _, x := range infoIDs {
		// INFO names no encoding and readers disagree, so it gets plain ASCII or nothing. ID3 has the full text.
		if v := t[x.key]; v != "" && !strings.ContainsFunc(v, func(r rune) bool { return r > 126 }) {
			add(x.id, append([]byte(v), 0))
		}
	}
	return b
}
