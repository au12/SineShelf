package tags

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"go.senan.xyz/taglib"
)

// Fields are the labels to store, by name. An empty value removes a label; one that isn't mentioned stays as it is.
type Fields map[string]string

// Keys are all the labels SineShelf writes. Everything else in a file belongs to other programs.
var Keys = []string{"TITLE", "DATE", "DATE_EDTF", "ARTIST", "LOCATION", "MEDIA", "KEYWORDS", "RATING", "COMMENT", "ORIGINALFILENAME", "ORIGINALFILEDATE", "SINESHELF_ID"}

var viaCopy = map[string]bool{".mp3": true, ".flac": true, ".m4a": true, ".mp4": true, ".ogg": true, ".oga": true, ".opus": true}

// TempPrefix marks a file being written. The scanner ignores and tidies them.
const TempPrefix = ".sineshelf-"

// AudioHash returns a checksum of the stored sound alone.
type AudioHash func(ctx context.Context, path string) (string, error)

// Write puts the labels into the file, or returns ErrSidecar if that can't be done safely.
// The file's time moves on by two seconds: a person sees the same date, a backup sees a change.
// Before anything is changed, a small record that can rebuild the original goes to keep. On later saves, pass
// the record from the last one as kept.
func Write(ctx context.Context, path string, t Fields, hash AudioHash, kept []byte, keep func([]byte) error) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	when := st.ModTime().Add(2 * time.Second)
	switch ext := strings.ToLower(filepath.Ext(path)); {
	case ext == ".wav" || ext == ".wave" || ext == ".bwf" || ext == ".rf64" || ext == ".aif" || ext == ".aiff" || ext == ".aifc":
		if keep != nil && kept == nil {
			u, err := tailUndo(path)
			if err != nil {
				return err
			}
			if err := keep(u); err != nil {
				return err
			}
		}
		if err := writeTail(path, t, 0); err != nil {
			return err
		}
		return os.Chtimes(path, time.Time{}, when)
	case viaCopy[ext]:
		if st.Size() >= 2<<30 {
			return fmt.Errorf("%w: it is over 2 GB", ErrSidecar)
		}
		return writeCopy(ctx, path, st, when, t, hash, kept, keep)
	}
	return fmt.Errorf("%w: its format has no room for them", ErrSidecar)
}

func writeCopy(ctx context.Context, path string, st os.FileInfo, when time.Time, t Fields, hash AudioHash, kept []byte, keep func([]byte) error) (err error) {
	before, err := hash(ctx, path)
	if err != nil {
		return fmt.Errorf("%w: its sound can't be checked", ErrSidecar)
	}
	tmp := filepath.Join(filepath.Dir(path), TempPrefix+filepath.Base(path))
	if len(filepath.Base(tmp)) > 250 {
		tmp = filepath.Join(filepath.Dir(path), TempPrefix+"tmp"+filepath.Ext(path))
	}
	defer os.Remove(tmp)
	if err = copyFile(path, tmp, st); err != nil {
		return err
	}
	m := map[string][]string{}
	for _, k := range Keys {
		if v, set := t[k]; set {
			m[k] = nil
			if v != "" {
				m[k] = []string{v}
			}
		}
	}
	if err = taglib.WriteTags(tmp, m, 0); err != nil {
		return fmt.Errorf("%w: %v", ErrSidecar, err)
	}
	// A success code proves nothing. Read the title back and compare the sound itself.
	got, err := taglib.ReadTags(tmp)
	if err != nil {
		return err
	}
	if t["TITLE"] != "" && (len(got["TITLE"]) == 0 || got["TITLE"][0] != t["TITLE"]) {
		return fmt.Errorf("%w: the labels didn't stick", ErrSidecar)
	}
	after, err := hash(ctx, tmp)
	if err != nil {
		return err
	}
	if before != after {
		return errors.New("the sound would have changed, so nothing was saved")
	}
	if keep != nil {
		d, err := deltaOf(path, tmp, kept)
		if err == nil {
			if err := keep(d); err != nil {
				return err
			}
			if err := Swap(tmp, path, when); err != nil {
				keep(kept)
				return err
			}
			return nil
		}
		if !errors.Is(err, errTooDifferent) {
			return err
		}
	}
	return Swap(tmp, path, when)
}

// Swap makes tmp durable and puts it in the place of path.
func Swap(tmp, path string, when time.Time) error {
	if err := os.Chtimes(tmp, time.Time{}, when); err != nil {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	f.Close()
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func copyFile(from, to string, st os.FileInfo) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, st.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		os.Chown(to, int(s.Uid), int(s.Gid)) // best effort: only root may give files away
	}
	os.Chmod(to, st.Mode().Perm())
	names := make([]byte, 64<<10) // what a Mac or Windows keeps beside the file: colors, creation dates
	if n, err := syscall.Listxattr(from, names); err == nil {
		for name := range strings.SplitSeq(strings.TrimSuffix(string(names[:n]), "\x00"), "\x00") {
			v := make([]byte, 64<<10)
			if n, err := syscall.Getxattr(from, name, v); err == nil {
				syscall.Setxattr(to, name, v[:n], 0)
			}
		}
	}
	return out.Close()
}

// Lists reads the labels that may hold several values. Most readers show only the first.
func Lists(path string) map[string][]string {
	out := map[string][]string{}
	if viaCopy[strings.ToLower(filepath.Ext(path))] {
		if st, err := os.Stat(path); err == nil && st.Size() < 2<<30 {
			if m, err := taglib.ReadTags(path); err == nil {
				for _, k := range []string{"ARTIST", "KEYWORDS"} {
					if len(m[k]) > 0 {
						out[k] = m[k]
					}
				}
			}
		}
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	c, err := parse(f)
	if err != nil {
		return out
	}
	for _, k := range c.chunks {
		if k.id != "id3 " && k.id != "ID3 " {
			continue
		}
		b, err := body(f, k)
		if err != nil {
			continue
		}
		eachFrame(b, func(id string, d []byte, _ byte) {
			if len(d) < 2 || d[0] != 3 && d[0] != 0 { // UTF-16 lists are left to the other reader
				return
			}
			vs := strings.Split(strings.TrimRight(string(d[1:]), "\x00"), "\x00")
			switch {
			case id == "TPE1":
				out["ARTIST"] = vs
			case id == "TXXX" && len(vs) > 1 && strings.EqualFold(vs[0], "KEYWORDS"):
				out["KEYWORDS"] = vs[1:]
			}
		})
	}
	return out
}
