package tags

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ff(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("ffmpeg", append([]string{"-v", "error", "-nostdin", "-y"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg %v: %v %s", args, err, out)
	}
	return string(out)
}

func soundOf(ctx context.Context, p string) (string, error) {
	out, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-i", p, "-map", "0:a:0", "-c", "copy", "-f", "hash", "-").Output()
	return string(out), err
}

func read(t *testing.T, p string) map[string]string {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-of", "json", "-show_format", "-show_streams", p).Output()
	if err != nil {
		t.Fatal(err)
	}
	var j struct {
		Format  struct{ Tags map[string]string }
		Streams []struct{ Tags map[string]string }
	}
	json.Unmarshal(out, &j)
	m := map[string]string{}
	for _, s := range j.Streams {
		for k, v := range s.Tags {
			m[strings.ToUpper(k)] = v
		}
	}
	for k, v := range j.Format.Tags {
		m[strings.ToUpper(k)] = v
	}
	return m
}

var full = Fields{"TITLE": "Zoë and the boat, año 1962", "DATE": "1994", "DATE_EDTF": "1994-22", "ARTIST": "Rosa Martínez; Adam", "LOCATION": "Lake house", "MEDIA": "Cassette, side A",
	"KEYWORDS": "boat; storm", "RATING": "100", "COMMENT": "0:40 dog barks\nThe fridge hums the whole time.", "ORIGINALFILENAME": "DR0000_0012.wav", "ORIGINALFILEDATE": "2012-07-14T15:42:00Z"}

func fieldRecorder(t *testing.T, p string) {
	ff(t, "-f", "lavfi", "-i", "anoisesrc=d=2:r=48000:c=pink", "-ac", "2", "-c:a", "pcm_s24le", "-write_bext", "1", "-metadata", "description=scene 4", "-metadata", "origination_date=2012-07-14", p)
	b, _ := os.ReadFile(p)
	add := func(id string, d []byte) {
		b = append(b, id...)
		b = binary.LittleEndian.AppendUint32(b, uint32(len(d)))
		b = append(b, d...)
		if len(d)&1 == 1 {
			b = append(b, 0)
		}
	}
	add("iXML", []byte("<BWFXML><SCENE>4</SCENE></BWFXML>!"))
	add("cue ", append([]byte{1, 0, 0, 0}, make([]byte, 24)...))
	add("zzzz", []byte("odd"))
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	os.WriteFile(p, b, 0o644)
}

func files(t *testing.T) []string {
	d := t.TempDir()
	src := []string{"-f", "lavfi", "-i", "sine=440:d=4:r=48000", "-metadata", "title=Old title", "-metadata", "composer=Somebody Else"}
	var out []string
	for name, codec := range map[string]string{"a.wav": "pcm_s16le", "f.wav": "pcm_f32le", "a.aiff": "pcm_s16be", "a.mp3": "libmp3lame", "a.flac": "flac", "a.m4a": "aac", "a.ogg": "libvorbis", "a.opus": "libopus"} {
		p := filepath.Join(d, name)
		ff(t, append(append([]string{}, src...), "-c:a", codec, p)...)
		out = append(out, p)
	}
	p := filepath.Join(d, "rf64.wav")
	ff(t, append(append([]string{}, src...), "-c:a", "pcm_s16le", "-rf64", "always", p)...)
	fieldRecorder(t, filepath.Join(d, "field.wav"))
	return append(out, p, filepath.Join(d, "field.wav"))
}

func TestRoundTripAndRestore(t *testing.T) {
	ctx := context.Background()
	for _, p := range files(t) {
		t.Run(filepath.Base(p), func(t *testing.T) {
			old := time.Date(2001, 3, 4, 5, 6, 7, 0, time.UTC)
			os.Chtimes(p, old, old)
			before, _ := os.ReadFile(p)
			sound, _ := soundOf(ctx, p)
			var kept []byte
			if err := Write(ctx, p, full, soundOf, nil, func(b []byte) error { kept = b; return nil }); err != nil {
				t.Fatal(err)
			}
			for i := range 40 {
				f := Fields{}
				for k, v := range full {
					f[k] = v
				}
				if i < 39 {
					f["TITLE"] = strings.Repeat("x", i*3)
				}
				if err := Write(ctx, p, f, soundOf, kept, func(b []byte) error { kept = b; return nil }); err != nil {
					t.Fatal(err)
				}
			}
			if s, _ := soundOf(ctx, p); s != sound {
				t.Error("the sound changed")
			}
			if out := ff(t, "-i", p, "-f", "null", "-"); out != "" {
				t.Error(out)
			}
			got := read(t, p)
			alias := map[string][]string{"MEDIA": {"TMED", "WM/MEDIA"}, "ORIGINALFILENAME": {"TOFN", "WM/ORIGINALFILENAME"}, "RATING": {"WM/RATING"}}
			for k, v := range full {
				g := got[k]
				for _, a := range alias[k] {
					if g == "" {
						g = got[a]
					}
				}
				if g != v && !(k == "DATE" && strings.HasPrefix(g, v)) {
					t.Errorf("%s: got %q, want %q (%v)", k, g, v, got)
				}
			}
			st, _ := os.Stat(p)
			if d := st.ModTime().Sub(old); d != 82*time.Second {
				t.Errorf("time moved by %v", d)
			}
			t.Logf("%d bytes keep the original; the file grew by %d after 41 saves", len(kept), st.Size()-int64(len(before)))
			if g := st.Size() - int64(len(before)); g > 9000 {
				t.Errorf("grew by %d", g)
			}
			if err := Restore(p, kept); err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(p)
			if sha256.Sum256(before) != sha256.Sum256(after) {
				t.Errorf("not the original: %d bytes, was %d", len(after), len(before))
			}
			if st, _ := os.Stat(p); !st.ModTime().Equal(old) {
				t.Error("the original time is gone")
			}
		})
	}
}

func TestForeignLabelsSurvive(t *testing.T) {
	for _, n := range []string{"a.mp3", "a.flac", "a.m4a", "a.wav"} {
		p := filepath.Join(t.TempDir(), n)
		ff(t, "-f", "lavfi", "-i", "sine=d=1", "-metadata", "title=Old", "-metadata", "genre=Polka", p)
		if err := Write(context.Background(), p, Fields{"TITLE": "New"}, soundOf, nil, nil); err != nil {
			t.Fatal(err)
		}
		if g := read(t, p); g["GENRE"] != "Polka" || g["TITLE"] != "New" {
			t.Error(n, g)
		}
	}
}

// Stops a save after every step, on a fresh file, after one save, and after two (when space is reused).
func TestStoppedAtEveryStep(t *testing.T) {
	ctx, d := context.Background(), t.TempDir()
	base := filepath.Join(d, "base.wav")
	fieldRecorder(t, base)
	sound, _ := soundOf(ctx, base)
	for saves := range 4 {
		for stop := stopAfter(1); ; stop++ {
			p := filepath.Join(d, fmt.Sprintf("%d-%d.wav", saves, stop))
			b, _ := os.ReadFile(base)
			os.WriteFile(p, b, 0o644)
			for i := range saves {
				if err := writeTail(p, Fields{"TITLE": fmt.Sprint("save ", i), "COMMENT": strings.Repeat("n", 100-i*30)}, 0); err != nil {
					t.Fatal(err)
				}
			}
			err := writeTail(p, full, stop)
			if s, e := soundOf(ctx, p); e != nil || s != sound {
				t.Fatalf("%d saves, stopped after %d: the sound changed (%v)", saves, stop, e)
			}
			got := read(t, p)["TITLE"]
			if want := fmt.Sprint("save ", saves-1); got != full["TITLE"] && got != want && !(saves == 0 && got == "") {
				t.Fatalf("%d saves, stopped after %d: title %q", saves, stop, got)
			}
			if !errors.Is(err, errStopped) {
				if err != nil {
					t.Fatal(err)
				}
				break
			}
		}
	}
}

func TestUnfinishedRecordingIsLeftAlone(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cut.wav")
	fieldRecorder(t, p)
	b, _ := os.ReadFile(p)
	os.WriteFile(p, b[:len(b)/2], 0o644)
	if err := Write(context.Background(), p, full, soundOf, nil, func([]byte) error { return nil }); !errors.Is(err, ErrSidecar) {
		t.Fatal(err)
	}
	if a, _ := os.ReadFile(p); string(a) != string(b[:len(b)/2]) {
		t.Fatal("it was touched")
	}
}
