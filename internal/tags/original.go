package tags

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/gob"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Because saving labels never changes the sound, a few bytes are enough to rebuild the original file
// exactly. They are taken before the first save.
type original struct {
	Size  int64
	Sum   [32]byte
	Time  time.Time
	Shift int64 // where the original's bytes are found in the labeled file
	Runs  []run // and the bytes that aren't there
}
type run struct {
	At int64
	B  []byte
}

const deltaLimit = 8 << 20

var errTooDifferent = errors.New("the original can't be kept in a few bytes")

func pack(o original) ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if err := gob.NewEncoder(z).Encode(o); err != nil {
		return nil, err
	}
	err := z.Close()
	return b.Bytes(), err
}

func sum(path string) (s [32]byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	copy(s[:], h.Sum(nil))
	return
}

// tailUndo covers WAV and AIFF, where a save only adds at the end and changes a few header bytes.
// There is no whole-file checksum here: reading 4 GB to rename a recording would be absurd.
func tailUndo(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c, err := parse(f)
	if err != nil {
		return nil, err
	}
	st, _ := f.Stat()
	o := original{Size: st.Size(), Time: st.ModTime()}
	keep := func(at, n int64) {
		b := make([]byte, n)
		f.ReadAt(b, at)
		o.Runs = append(o.Runs, run{at, b})
	}
	keep(4, 4)
	if c.ds64 > 0 {
		keep(c.ds64, 8)
	}
	for _, k := range c.chunks {
		if isLabel(k) || k.id == "JUNK" && k.size < 1<<20 && ours(f, k) {
			keep(k.off, k.end()-k.off)
		}
	}
	return pack(o)
}

// deltaOf records how to get from labeled back to the original of path.
func deltaOf(path, labeled string, kept []byte) ([]byte, error) {
	if kept == nil {
		return delta(path, labeled)
	}
	tmp, err := rebuild(path, kept)
	if err != nil {
		return kept, nil // another program changed the file since; the old record says so when it is used
	}
	defer os.Remove(tmp)
	return delta(tmp, labeled)
}

func delta(orig, labeled string) ([]byte, error) {
	a, err := os.ReadFile(orig)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(labeled)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(orig)
	if err != nil {
		return nil, err
	}
	o := original{Size: int64(len(a)), Sum: sha256.Sum256(a), Time: st.ModTime()}
	// Find how far the sound moved, using a sample that occurs only once.
	found := false
	for _, at := range []int{len(a) / 2, len(a) / 3, len(a) * 3 / 4, len(a) / 5} {
		if at+64 > len(a) {
			break
		}
		if i := bytes.Index(b, a[at:at+64]); i >= 0 && bytes.Index(b[i+1:], a[at:at+64]) < 0 {
			o.Shift, found = int64(i-at), true
			break
		}
	}
	total := 0
	if !found {
		o.Runs, total = []run{{0, a}}, len(a)
	} else {
		same := func(i int) bool { j := i + int(o.Shift); return j >= 0 && j < len(b) && b[j] == a[i] }
		for i := 0; i < len(a); {
			if same(i) {
				i++
				continue
			}
			j, calm := i, 0
			for j < len(a) && calm < 16 {
				if same(j) {
					calm++
				} else {
					calm = 0
				}
				j++
			}
			o.Runs = append(o.Runs, run{int64(i), a[i : j-calm]})
			total += j - calm - i + 16
			i = j
		}
	}
	if total > deltaLimit {
		return nil, errTooDifferent
	}
	return pack(o)
}

// Restore rebuilds the original beside the labeled file, proves it, and swaps it in.
func Restore(path string, kept []byte) error {
	tmp, err := rebuild(path, kept)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	st, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	return Swap(tmp, path, st.ModTime())
}

func rebuild(path string, kept []byte) (tmp string, err error) {
	z, err := gzip.NewReader(bytes.NewReader(kept))
	if err != nil {
		return "", err
	}
	var o original
	if err := gob.NewDecoder(z).Decode(&o); err != nil {
		return "", err
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	tmp = filepath.Join(filepath.Dir(path), TempPrefix+"original"+filepath.Ext(path))
	defer func() {
		if err != nil {
			os.Remove(tmp)
		}
	}()
	if err := copyFile(path, tmp, st); err != nil {
		return tmp, err
	}
	in, err := os.Open(path)
	if err != nil {
		return tmp, err
	}
	defer in.Close()
	out, err := os.OpenFile(tmp, os.O_RDWR, 0)
	if err != nil {
		return tmp, err
	}
	defer out.Close()
	if o.Shift != 0 {
		buf := make([]byte, 1<<20)
		for at := int64(0); at < o.Size; at += int64(len(buf)) {
			n := min(int64(len(buf)), o.Size-at)
			clear(buf)
			from, skip := at+o.Shift, int64(0)
			if from < 0 {
				skip, from = min(-from, n), 0
			}
			in.ReadAt(buf[skip:n], from)
			if _, err := out.WriteAt(buf[:n], at); err != nil {
				return tmp, err
			}
		}
	}
	for _, r := range o.Runs {
		if _, err := out.WriteAt(r.B, r.At); err != nil {
			return tmp, err
		}
	}
	if err := out.Truncate(o.Size); err != nil {
		return tmp, err
	}
	if o.Sum != ([32]byte{}) {
		if s, err := sum(tmp); err != nil || s != o.Sum {
			return tmp, errors.New("the file was changed by another program since, so the original can't be rebuilt")
		}
	} else if c, err := parse(out); err != nil || c.end != o.Size {
		return tmp, errors.New("the file was changed by another program since, so the original can't be rebuilt")
	}
	return tmp, os.Chtimes(tmp, time.Time{}, o.Time)
}
