package main

import (
	"bytes"
	"encoding/base32"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"go.senan.xyz/taglib"
)

type box struct {
	t   *testing.T
	lib *Library
	srv *httptest.Server
	dir string
}

func start(t *testing.T, open bool) *box {
	dir, data := t.TempDir(), t.TempDir()
	set, err := loadSettings(data)
	if err != nil {
		t.Fatal(err)
	}
	set.change(func(p *Prefs) { p.Open = open })
	log := &Trace{file: filepath.Join(data, "debug.log"), start: time.Now(), debug: func() bool { return false }}
	lib, err := openLibrary(dir, data, set, log)
	if err != nil {
		t.Fatal(err)
	}
	b := &box{t, lib, httptest.NewServer((&Server{lib, set, log}).handler()), dir}
	t.Cleanup(b.srv.Close)
	return b
}
func (b *box) make(name string, args ...string) {
	b.t.Helper()
	p := filepath.Join(b.dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	a := append([]string{"-v", "error", "-y", "-f", "lavfi", "-i", "sine=d=2"}, append(args, p)...)
	if out, err := exec.Command("ffmpeg", a...).CombinedOutput(); err != nil {
		b.t.Fatalf("%s: %s", name, out)
	}
}
func (b *box) scan() {
	b.lib.scanned = time.Time{}
	if err := b.lib.scan(); err != nil {
		b.t.Fatal(err)
	}
	for id, r := range b.lib.recs {
		if !r.Probed {
			b.lib.recs[id] = b.lib.probe(b.t.Context(), r)
		}
	}
}
func (b *box) id(name string) string {
	b.t.Helper()
	id := b.lib.paths[name]
	if id == "" {
		b.t.Fatalf("%s isn't in the library: %v", name, b.lib.paths)
	}
	return id
}
func (b *box) do(method, url, body string, hs ...string) (int, string) {
	b.t.Helper()
	r, _ := http.NewRequest(method, b.srv.URL+url, strings.NewReader(body))
	r.Header.Set("X-SineShelf", "1")
	for i := 0; i < len(hs); i += 2 {
		r.Header.Set(hs[i], hs[i+1])
	}
	a, err := http.DefaultClient.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer a.Body.Close()
	x, _ := io.ReadAll(a.Body)
	return a.StatusCode, string(x)
}
func (b *box) has(name string) bool { _, err := os.Stat(filepath.Join(b.dir, name)); return err == nil }

func TestNobodyGetsInWithoutThePassword(t *testing.T) {
	b := start(t, false)
	b.make("a.wav")
	b.scan()
	id := b.id("a.wav")
	for _, u := range []string{"/api/library", "/api/list", "/api/rec/" + id, "/api/rec/" + id + "/audio", "/api/rec/" + id + "/pcm?c=0", "/api/events", "/api/report", "/api/page?folder=x", "/api/%6cibrary"} {
		if c, x := b.do("GET", u, ""); c != 401 {
			t.Errorf("%s: %d %s", u, c, x)
		}
	}
	if c, _ := b.do("POST", "/api/setup", `{"password":"correct horse"}`); c != 200 {
		t.Fatal(c)
	}
	if c, _ := b.do("POST", "/api/setup", `{"open":true}`); c != 403 {
		t.Error("it was set up twice")
	}
	for range 5 {
		b.do("POST", "/api/login", `{"password":"nope nope"}`)
	}
	if c, _ := b.do("POST", "/api/login", `{"password":"correct horse"}`); c != 429 {
		t.Error("guessing isn't slowed down:", c)
	}
	if c, _ := b.do("GET", "/api/library", "", "Cookie", "sineshelf=99999999999.forged"); c != 401 {
		t.Error("a forged cookie got in")
	}
}

func TestOpenMeansOnlyAtHome(t *testing.T) {
	b := start(t, true)
	if c, _ := b.do("GET", "/api/library", "", "X-Forwarded-For", "10.0.10.7"); c != 200 {
		t.Error("someone at home was turned away")
	}
	for _, h := range []string{"8.8.8.8", "10.0.10.7, 8.8.8.8", "2001:4860:4860::8888"} {
		if c, _ := b.do("GET", "/api/library", "", "X-Forwarded-For", h); c != 403 {
			t.Error("let in from outside:", h)
		}
	}
	if c, _ := b.do("POST", "/api/scan", "{}", "X-SineShelf", ""); c != 403 {
		t.Error("another site's form was accepted")
	}
}

func TestNothingLeavesTheFolder(t *testing.T) {
	b := start(t, true)
	b.make("DR0000_0001.wav")
	out := filepath.Join(filepath.Dir(b.dir), "out")
	os.Mkdir(out, 0o755)
	os.Symlink(out, filepath.Join(b.dir, "link"))
	b.scan()
	id := b.id("DR0000_0001.wav")
	for _, f := range []string{"../../out", "/etc", "..", "a/../../b", `..\\..\\x`} {
		b.do("PATCH", "/api/rec/"+id, `{"folder":"`+f+`","title":"../../../../x"}`)
	}
	b.do("PATCH", "/api/rec/"+id, `{"folder":"link"}`)
	if es, _ := os.ReadDir(out); len(es) > 0 {
		t.Error("something got out")
	}
	if r := b.lib.get(id); r == nil || !b.has(r.Path) {
		t.Error("the recording was lost")
	}
	for _, u := range []string{"/../go.mod", "/%2e%2e/go.mod", "/api/rec/..%2f..%2fetc%2fpasswd/audio"} {
		if c, x := b.do("GET", u, ""); c == 200 && !strings.Contains(x, "<title>SineShelf") {
			t.Errorf("%s: %s", u, x)
		}
	}
}

func TestBadRequestsAreJustRefused(t *testing.T) {
	b := start(t, true)
	b.make("a.wav")
	b.scan()
	id := b.id("a.wav")
	for _, x := range []struct{ m, u, b string }{{"PATCH", "/api/rec/" + id, "{"}, {"PATCH", "/api/rec/" + id, `{"title":5}`}, {"PATCH", "/api/rec/" + id, ""}, {"GET", "/api/rec/" + id + "/pcm?c=-1", ""}, {"GET", "/api/rec/" + id + "/pcm?c=99999999999999999", ""}, {"POST", "/api/upload", "junk"}, {"POST", "/api/folders", `{"do":"rename","path":"_Set aside","to":"x"}`}, {"POST", "/api/folders", `{"do":"color","path":"a","color":"javascript:"}`}, {"GET", "/api/rec/none", ""}, {"DELETE", "/api/rec/" + id, ""}} {
		if c, _ := b.do(x.m, x.u, x.b); c < 400 || c >= 500 {
			t.Errorf("%s %s %s: %d", x.m, x.u, x.b, c)
		}
	}
	t0 := time.Now()
	b.do("GET", "/api/preview?id="+id+"&line="+strings.Repeat("1994-", 190), "")
	b.do("GET", "/api/list?q="+strings.Repeat("a+", 3000), "")
	if d := time.Since(t0); d > time.Second {
		t.Error("slow on nasty text:", d)
	}
	if c, _ := b.do("GET", "/api/library", ""); c != 200 {
		t.Error("it stopped answering")
	}
}

func TestFilesThatCantHoldLabelsGetASidecar(t *testing.T) {
	b := start(t, true)
	b.make("msg_0001.wma")
	b.make("cut.wav")
	x, _ := os.ReadFile(filepath.Join(b.dir, "cut.wav"))
	x = x[:len(x)/2]
	os.WriteFile(filepath.Join(b.dir, "cut.wav"), x, 0o644)
	b.scan()
	for _, n := range []string{"msg_0001.wma", "cut.wav"} {
		id := b.id(n)
		if c, m := b.do("PATCH", "/api/rec/"+id, `{"title":"Zoë, at the lake","whenText":"about 1987","tags":["boat"],"notes":"0:40 dog\n\nmore","folder":"Family"}`); c != 200 {
			t.Fatal(m)
		}
		r := b.lib.get(id)
		if !r.Sidecar || !b.has(r.Path+sidecarExt) || b.has(n+sidecarExt) {
			t.Fatalf("%+v", r)
		}
		p := b.lib.probe(t.Context(), r)
		if p.Title != "Zoë, at the lake" || p.When != "1987~" || p.Notes != "0:40 dog\n\nmore" || len(p.Tags) != 1 {
			t.Errorf("%+v", p.Labels)
		}
		if c, m := b.do("POST", "/api/rec/"+id+"/original", "{}"); c != 200 {
			t.Fatal(m)
		}
		if b.has(r.Path+sidecarExt) || !b.has("Family/"+n) {
			t.Error("the original wasn't given back")
		}
	}
	if y, _ := os.ReadFile(filepath.Join(b.dir, "Family/cut.wav")); !bytes.Equal(x, y) {
		t.Error("an unfinished recording was changed")
	}
}

func TestNamesNeverCollide(t *testing.T) {
	b := start(t, true)
	b.make("DR0000_0001.wav")
	b.make("DR0000_0002.wav")
	b.make("Radio/RAIN.wav")
	os.WriteFile(filepath.Join(b.dir, "DR0000_0001.jpg"), []byte("photo of the tape"), 0o644)
	b.scan()
	for _, n := range []string{"DR0000_0001.wav", "DR0000_0002.wav"} {
		if c, m := b.do("PATCH", "/api/rec/"+b.id(n), `{"title":"Rain","folder":"radio"}`); c != 200 {
			t.Fatal(m)
		}
	}
	for _, n := range []string{"Radio/RAIN.wav", "Radio/Rain (2).wav", "Radio/Rain (3).wav", "Radio/Rain (2).jpg"} {
		if !b.has(n) {
			t.Error("missing", n)
		}
	}
	if b.has("radio") {
		t.Error("two folders differ only by case")
	}
	if c, m := b.do("POST", "/api/folders", `{"do":"rename","path":"Radio","to":"On the air"}`); c != 200 {
		t.Fatal(m)
	}
	for range 2 {
		if c, m := b.do("POST", "/api/undo", "{}"); c != 200 {
			t.Fatal(m)
		}
	}
	if !b.has("DR0000_0001.wav") || !b.has("DR0000_0001.jpg") || !b.has("DR0000_0002.wav") {
		t.Error("undo lost something after the folder was renamed")
	}
}

func TestReportHoldsNoNames(t *testing.T) {
	b := start(t, true)
	b.make("Secret garden.wav")
	b.scan()
	b.do("PATCH", "/api/rec/"+b.id("Secret garden.wav"), `{"title":"Secret garden 2","folder":"Secret garden"}`)
	os.WriteFile(filepath.Join(b.dir, "Secret garden/Secret garden 2.wav"), []byte("broken"), 0o644)
	b.do("PATCH", "/api/rec/"+b.id("Secret garden/Secret garden 2.wav"), `{"title":"x"}`)
	b.do("GET", "/api/check", "")
	b.lib.log.mu.Lock()
	defer b.lib.log.mu.Unlock()
	if x := strings.Join(b.lib.log.ring, "\n"); strings.Contains(x, "ecret") || strings.Contains(x, b.dir) {
		t.Error(x)
	}
}

// US English everywhere, as in all of the au12 apps.
func TestSpelling(t *testing.T) {
	british := regexp.MustCompile(`(?i)\b(colou?rs?\b.{0}|colour\w*|favourite\w*|centre\w*|grey\w*|organis\w*|analys(e|ed|es|ing)\b|recognis\w*|catalogue\w*|licence\w*|behaviour\w*|normalis\w*|labell(ed|ing)|cancelled|travell\w*|metre\w*)\b`)
	filepath.WalkDir(".", func(p string, d os.DirEntry, err error) error {
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if e := filepath.Ext(p); !d.IsDir() && strings.Contains(".go.js.css.html.md.yml.xml.py.sh", e) && e != "" && p != "api_test.go" {
			x, _ := os.ReadFile(p)
			for _, w := range british.FindAllString(string(x), -1) {
				if l := strings.ToLower(w); l != "color" && l != "colors" {
					t.Errorf("%s: %q", p, w)
				}
			}
		}
		return nil
	})
}

func (b *box) tags(name string) string {
	out, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "format_tags", "-of", "default=nw=1", filepath.Join(b.dir, name)).Output()
	return string(out)
}

func TestAnEditNeverLosesOtherLabels(t *testing.T) {
	b := start(t, true)
	b.make("Song.flac", "-metadata", "title=Song", "-metadata", "artist=Rosa", "-metadata", "date=2008-06-02 05:10", "-metadata", "RATING=60")
	if err := b.lib.scan(); err != nil { // found, but its labels aren't read yet
		t.Fatal(err)
	}
	id := b.id("Song.flac")
	var wg sync.WaitGroup
	for _, x := range []string{`{"where":"The lake"}`, `{"source":"Cassette"}`, `{"star":true}`, `{"tags":["one"]}`, `{"notes":"n"}`} {
		wg.Go(func() { b.do("PATCH", "/api/rec/"+id, x) })
	}
	wg.Wait()
	r := b.lib.probe(t.Context(), b.lib.get(id))
	if r.Title != "Song" || len(r.Who) != 1 || r.Where != "The lake" || r.Source != "Cassette" || !r.Star || len(r.Tags) != 1 || r.Notes != "n" || r.When != "2008-06-02" {
		t.Errorf("%+v", r.Labels)
	}
	if x := b.tags("Song.flac"); !strings.Contains(x, "2008-06-02 05:10") {
		t.Error("a date nobody touched was rewritten:", x)
	}
}

func TestListsAreReadWhole(t *testing.T) {
	b := start(t, true)
	b.make("a.mp3")
	b.make("a.flac")
	for _, n := range []string{"a.mp3", "a.flac"} {
		if err := taglib.WriteTags(filepath.Join(b.dir, n), map[string][]string{"ARTIST": {"Rosa", "Adam"}, "KEYWORDS": {"one", "two"}}, 0); err != nil {
			t.Fatal(err)
		}
	}
	b.scan()
	for _, n := range []string{"a.mp3", "a.flac"} {
		b.do("PATCH", "/api/rec/"+b.id(n), `{"star":true,"tags":["one","two","three"]}`)
		if r := b.lib.probe(t.Context(), b.lib.get(b.id(n))); strings.Join(r.Who, ",") != "Rosa,Adam" || strings.Join(r.Tags, ",") != "one,two,three" {
			t.Errorf("%s: %+v", n, r.Labels)
		}
	}
}

func TestAnEmptyShareForgetsNothing(t *testing.T) {
	b := start(t, true)
	b.make("Family/DR0000_0001.wav")
	b.scan()
	id := b.id("Family/DR0000_0001.wav")
	was, _ := os.ReadFile(filepath.Join(b.dir, "Family/DR0000_0001.wav"))
	b.do("PATCH", "/api/rec/"+id, `{"title":"Boat"}`)
	os.Rename(filepath.Join(b.dir, "Family"), b.dir+"-away")
	b.scan()
	b.lib.save()
	again, err := openLibrary(b.dir, b.lib.data, b.lib.set, b.lib.log) // and it restarts meanwhile
	if err != nil {
		t.Fatal(err)
	}
	*b.lib = Library{dir: again.dir, data: again.data, root: again.root, recs: again.recs, paths: again.paths, lost: again.lost, folders: again.folders, hist: again.hist, wake: again.wake, hub: again.hub, set: again.set, log: again.log}
	os.Rename(b.dir+"-away", filepath.Join(b.dir, "Family"))
	b.scan()
	if b.id("Family/Boat.wav") != id {
		t.Error("it came back as a stranger")
	}
	if c, m := b.do("POST", "/api/rec/"+id+"/original", "{}"); c != 200 {
		t.Fatal(m)
	}
	if now, _ := os.ReadFile(filepath.Join(b.dir, "Family/DR0000_0001.wav")); !bytes.Equal(was, now) {
		t.Error("not the original")
	}
}

func TestLookalikesDontSwap(t *testing.T) {
	b := start(t, true)
	same := time.Date(2010, 1, 2, 3, 4, 5, 0, time.UTC)
	for i, n := range []string{"a.wav", "b.wav"} {
		b.make(n, "-metadata", "title=Song "+string(rune('A'+i)))
		os.Chtimes(filepath.Join(b.dir, n), same, same)
	}
	b.scan()
	os.Rename(filepath.Join(b.dir, "a.wav"), filepath.Join(b.dir, "y.wav"))
	os.Rename(filepath.Join(b.dir, "b.wav"), filepath.Join(b.dir, "x.wav"))
	b.scan()
	b.do("PATCH", "/api/rec/"+b.id("y.wav"), `{"star":true}`)
	b.do("PATCH", "/api/rec/"+b.id("x.wav"), `{"star":true}`)
	if !strings.Contains(b.tags("y.wav"), "Song A") || !strings.Contains(b.tags("x.wav"), "Song B") {
		t.Error("they swapped labels", b.tags("y.wav"), b.tags("x.wav"))
	}
}

func TestOriginalComesBackAfterNeverTouch(t *testing.T) {
	b := start(t, true)
	b.make("a.mp3")
	was, _ := os.ReadFile(filepath.Join(b.dir, "a.mp3"))
	syscall.Setxattr(filepath.Join(b.dir, "a.mp3"), "user.color", []byte("red"), 0)
	b.scan()
	id := b.id("a.mp3")
	b.do("PATCH", "/api/rec/"+id, `{"title":"One"}`)
	v := make([]byte, 9)
	if n, err := syscall.Getxattr(filepath.Join(b.dir, "One.mp3"), "user.color", v); err == nil && string(v[:n]) != "red" || err == syscall.ENODATA {
		t.Error("an attribute was dropped", err)
	}
	b.lib.set.change(func(p *Prefs) { p.NeverTouch = true })
	b.do("PATCH", "/api/rec/"+id, `{"title":"Two"}`)
	if c, m := b.do("POST", "/api/rec/"+id+"/original", "{}"); c != 200 {
		t.Fatal(m)
	}
	if now, _ := os.ReadFile(filepath.Join(b.dir, "a.mp3")); !bytes.Equal(was, now) || b.has("Two.mp3"+sidecarExt) {
		t.Error("not the original")
	}
}

func TestOddFolderNamesAreKept(t *testing.T) {
	b := start(t, true)
	b.make("Who? Me/x.wav")
	b.make("y.wav")
	b.scan()
	b.do("PATCH", "/api/rec/"+b.id("y.wav"), `{"folder":"Who? Me"}`)
	b.do("POST", "/api/rec/"+b.id("Who? Me/x.wav")+"/aside", "{}")
	if !b.has("Who? Me/y.wav") || !b.has("_Set aside/Who? Me/x.wav") {
		t.Fatal(b.lib.paths)
	}
	b.do("POST", "/api/rec/"+b.id("_Set aside/Who? Me/x.wav")+"/aside", "{}")
	if !b.has("Who? Me/x.wav") || b.has("Who Me") {
		t.Error("it came back somewhere else")
	}
}

func TestUndoPassesOverWhatIsGone(t *testing.T) {
	b := start(t, true)
	b.make("a.wav")
	b.make("b.wav")
	b.scan()
	b.do("PATCH", "/api/rec/"+b.id("a.wav"), `{"folder":"Radio"}`)
	b.do("PATCH", "/api/rec/"+b.id("b.wav"), `{"folder":"Radio"}`)
	os.Remove(filepath.Join(b.dir, "Radio/b.wav"))
	b.scan()
	if c, m := b.do("POST", "/api/undo", "{}"); c != 200 || !b.has("a.wav") {
		t.Error(c, m)
	}
}

// Files are saved, moved and undone while the folder is scanned over and over.
func TestEverythingAtOnce(t *testing.T) {
	b := start(t, true)
	names := []string{}
	for i := range 6 {
		n := "DR0000_000" + string(rune('1'+i)) + ".wav"
		b.make(n)
		names = append(names, n)
	}
	b.scan()
	ids := []string{}
	for _, n := range names {
		ids = append(ids, b.id(n))
	}
	stop := make(chan bool)
	var scans, edits sync.WaitGroup
	scans.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				b.lib.scan()
			}
		}
	})
	for i, id := range ids {
		edits.Go(func() {
			for k := range 8 {
				b.do("PATCH", "/api/rec/"+id, `{"title":"Rec `+string(rune('A'+i))+`","folder":"F`+string(rune('0'+k%3))+`"}`)
				if k%3 == 2 {
					b.do("POST", "/api/undo", "{}")
				}
			}
		})
	}
	edits.Wait()
	close(stop)
	scans.Wait()
	b.scan()
	if len(b.lib.recs) != 6 {
		t.Errorf("%d recordings", len(b.lib.recs))
	}
	for i, id := range ids {
		r := b.lib.get(id)
		if r == nil || r.Title != "Rec "+string(rune('A'+i)) && r.Title != "" || !b.lib.hasOriginal(r) {
			t.Errorf("%d: %+v", i, r)
		}
	}
}

func TestTwoStep(t *testing.T) {
	b := start(t, false)
	b.do("POST", "/api/setup", `{"password":"long enough"}`)
	in := []string{"Cookie", cookieName + "=" + b.lib.set.token()}
	_, m := b.do("POST", "/api/twostep", "{}", in...)
	var k struct{ Key, QR string }
	if json.Unmarshal([]byte(m), &k); len(k.Key) != 32 || !strings.HasPrefix(k.QR, "data:image/png") {
		t.Fatal(m)
	}
	raw, _ := base32.StdEncoding.DecodeString(k.Key)
	now := func(d int64) string { return totp(raw, time.Now().Unix()/30+d) }
	if c, _ := b.do("POST", "/api/twostep", `{"key":"`+k.Key+`","code":"000000"}`, in...); c != 400 && now(0) != "000000" {
		t.Error("a wrong code turned it on")
	}
	if c, m := b.do("POST", "/api/twostep", `{"key":"`+k.Key+`","code":"`+now(0)+`"}`, in...); c != 200 {
		t.Fatal(m)
	}
	if _, m := b.do("POST", "/api/login", `{"password":"long enough"}`); !strings.Contains(m, "code") {
		t.Error("it let someone in on the password alone:", m)
	}
	code := now(0)
	if c, m := b.do("POST", "/api/login", `{"password":"long enough","code":"`+code+`"}`); c != 200 {
		t.Error(m)
	}
	if c, _ := b.do("POST", "/api/login", `{"password":"long enough","code":"`+code+`"}`); c != 401 {
		t.Error("a code worked twice")
	}
	for i := range 6 { // from a new address each time
		b.do("POST", "/api/login", `{"password":"long enough","code":"1"}`, "X-Forwarded-For", "203.0.113."+string(rune('1'+i)))
	}
	if c, _ := b.do("POST", "/api/login", `{"password":"long enough","code":"1"}`, "X-Forwarded-For", "203.0.113.99"); c != 429 {
		t.Error("codes can be guessed by changing addresses:", c)
	}
	if got := totp([]byte("12345678901234567890"), 59/30); got != "287082" { // RFC 6238, appendix B
		t.Error(got)
	}
}
