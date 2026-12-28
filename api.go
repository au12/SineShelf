package main

import (
	"cmp"
	"compress/gzip"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/au12/SineShelf/internal/names"
	"github.com/au12/SineShelf/internal/tags"
	"github.com/au12/SineShelf/internal/when"
	"rsc.io/qr"
)

type Server struct {
	lib *Library
	set *Settings
	log *Trace
}

// Item is a recording as the page sees it.
type Item struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	File    string   `json:"file"`
	Folder  string   `json:"folder"`
	Dur     float64  `json:"dur"`
	When    string   `json:"when"`
	Star    bool     `json:"star"`
	Tags    []string `json:"tags"`
	Mini    string   `json:"mini,omitempty"`
	Err     string   `json:"err,omitempty"`
	Unnamed bool     `json:"unnamed,omitempty"`
}

// some keeps an empty list from reaching the page as null.
func some[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (l *Library) item(r *Rec) *Item {
	return &Item{ID: r.ID, Name: r.name(), File: r.base(), Folder: r.dir(), Dur: r.Dur, When: when.Parse(r.When).Text, Star: r.Star, Tags: some(r.Tags), Mini: base64.StdEncoding.EncodeToString(r.Mini), Err: r.Err, Unnamed: r.unnamed()}
}

type Clue struct {
	Text string `json:"text"`
	Date string `json:"date,omitempty"` // EDTF, offered with one tap
}

type Full struct {
	Labels
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	File        string    `json:"file"`
	Dur         float64   `json:"dur"`
	Err         string    `json:"err,omitempty"`
	Unnamed     bool      `json:"unnamed"`
	WhenText    string    `json:"whenText"`
	Loud        float64   `json:"loud"`
	First       float64   `json:"first"`
	Spots       []float64 `json:"spots"`
	Format      string    `json:"format"`
	Direct      string    `json:"direct"` // the type the browser is asked about
	Was         string    `json:"was,omitempty"`
	CanGoBack   bool      `json:"canGoBack"`
	Sidecar     bool      `json:"sidecar"`
	Ready       bool      `json:"ready"` // the waveform is there
	Clues       []Clue    `json:"clues"`
	Suggest     string    `json:"suggest,omitempty"` // a date the recorder itself wrote
	SuggestText string    `json:"suggestText,omitempty"`
	Folder      string    `json:"folder"`
	Aside       bool      `json:"aside"`
}

var mime = map[string]string{"mp3": "audio/mpeg", "flac": "audio/flac", "aac": "audio/mp4; codecs=\"mp4a.40.2\"", "opus": "audio/ogg; codecs=\"opus\"", "vorbis": "audio/ogg; codecs=\"vorbis\"", "alac": "audio/mp4; codecs=\"alac\""}

func (l *Library) full(r *Rec) *Full {
	f := &Full{Labels: r.Labels, ID: r.ID, Name: r.name(), File: r.base(), Dur: r.Dur, Err: r.Err, Unnamed: r.unnamed(), WhenText: when.Parse(r.When).Text, Loud: r.Loud, First: r.First, Spots: some(r.Spots), CanGoBack: l.hasOriginal(r), Sidecar: r.Sidecar, Ready: r.Analyzed, Folder: r.dir(), Aside: r.aside(), Clues: []Clue{}}
	f.Who, f.Tags = some(f.Who), some(f.Tags)
	kind := strings.ToUpper(strings.TrimPrefix(path.Ext(r.Path), "."))
	if r.Rate > 0 {
		kind += " " + strings.TrimSuffix(strconv.FormatFloat(float64(r.Rate)/1000, 'f', 1, 64), ".0") + " kHz"
	}
	if r.Bits > 0 {
		kind += fmt.Sprintf(", %d-bit", r.Bits)
	}
	switch r.Channels {
	case 0:
	case 1:
		kind += ", mono"
	case 2:
		kind += ", stereo"
	default:
		kind += fmt.Sprintf(", %d channels", r.Channels)
	}
	f.Format = kind
	if r.OrigName != "" && r.OrigName != r.base() {
		f.Was = r.OrigName
	}
	ext := strings.ToLower(path.Ext(r.Path))
	switch {
	case (ext == ".wav" || ext == ".wave") && strings.HasPrefix(r.Codec, "pcm_") && r.Size < 4<<30:
		f.Direct = "audio/wav"
	case mime[r.Codec] != "" && slices.Contains([]string{".mp3", ".flac", ".m4a", ".mp4", ".m4b", ".ogg", ".oga", ".opus"}, ext):
		f.Direct = mime[r.Codec]
	}
	l.clues(r, f)
	return f
}

// clues are what an unlabeled recording gives away about itself, each with where it comes from.
func (l *Library) clues(r *Rec, f *Full) {
	add := func(s, d string) { f.Clues = append(f.Clues, Clue{s, d}) }
	first := cmp.Or(r.OrigName, r.base())
	mod := time.Unix(0, r.Mod)
	if t, err := time.Parse(time.RFC3339, r.OrigDate); err == nil {
		mod = t
	}
	day := ""
	if d, ok := when.InName(first); ok {
		day = d.EDTF
		add("The file name says "+d.Text+".", day)
	} else if r.Made != "" {
		day = r.Made[:10]
		at := ""
		if t, err := time.Parse("2006-01-02T15:04:05", r.Made[:min(19, len(r.Made))]); err == nil {
			at = ", " + strings.ToLower(t.Format("3:04 PM"))
		}
		add("The recorder wrote "+when.Parse(day).Text+at+".", day)
	}
	if r.When == "" {
		f.Suggest = day
		f.SuggestText = when.Parse(day).Text
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	twins, sameMinute := []*Rec{}, 0
	var near *Rec
	gap := 12 * time.Hour
	for _, o := range l.recs {
		if o.ID == r.ID {
			continue
		}
		if r.Hash != "" && o.Hash == r.Hash {
			twins = append(twins, o)
		}
		t := time.Unix(0, o.Mod)
		if x, err := time.Parse(time.RFC3339, o.OrigDate); err == nil {
			t = x
		}
		d := t.Sub(mod).Abs()
		if d < time.Minute {
			sameMinute++
		}
		if d < gap && !o.pile() && !o.aside() && o.Title != "" {
			gap, near = d, o
		}
	}
	if day == "" && r.When == "" && sameMinute < 8 && goodDate(mod.Format("2006-01-02")) {
		d := mod.Format("2006-01-02")
		add("The file is dated "+when.Parse(d).Text+". That may only be when it was copied.", d)
	}
	if near != nil && sameMinute < 8 {
		add("Dated the same day as "+near.name()+", in "+strings.ReplaceAll(near.dir(), "/", " / ")+".", "")
	}
	for _, o := range twins[:min(2, len(twins))] {
		add("Same sound as "+o.name()+", in "+cmp.Or(strings.ReplaceAll(o.dir(), "/", " / "), "the pile")+".", "")
	}
	switch r.Flaw {
	case "silent":
		add("There is no sound in it.", "")
	case "left", "right":
		add("Only the "+r.Flaw+" side has sound.", "")
	}
	if r.Device != "" {
		add("Made with "+r.Device+".", "")
	}
	if len(f.Clues) == 0 && r.Probed {
		add("No date and no title inside the file.", "")
	}
}

var palette = []string{"#F88A2F", "#F6D236", "#53BE70", "#459CDF", "#A67AD6", "#E94740", "#4FBEC4", "#EEF1F1"}

type shelfFile struct {
	Colors map[string]string `json:"colors"`
}

const shelfName = ".sineshelf.json"

// colors gives every top folder a color. Picked ones are kept in the library itself, in one hidden file.
func (l *Library) colors() map[string]string {
	var sf shelfFile
	if b, err := l.root.ReadFile(shelfName); err == nil {
		json.Unmarshal(b, &sf)
	}
	l.mu.RLock()
	tops := []string{}
	for f := range l.folders {
		if !strings.Contains(f, "/") && f != asideDir {
			tops = append(tops, f)
		}
	}
	l.mu.RUnlock()
	slices.Sort(tops)
	out, used := map[string]string{}, map[string]int{}
	for _, f := range tops {
		if c := sf.Colors[f]; slices.Contains(palette, c) {
			out[f] = c
			used[c]++
		}
	}
	for _, f := range tops {
		if out[f] != "" {
			continue
		}
		h := fnv.New32a()
		h.Write([]byte(f))
		best := ""
		for i := range palette {
			c := palette[(int(h.Sum32()%8)+i)%8]
			if best == "" || used[c] < used[best] {
				best = c
			}
		}
		out[f] = best
		used[best]++
	}
	return out
}

func (l *Library) setColor(folder, color string) error {
	l.write.Lock()
	defer l.write.Unlock()
	var sf shelfFile
	if b, err := l.root.ReadFile(shelfName); err == nil {
		json.Unmarshal(b, &sf)
	}
	if sf.Colors == nil {
		sf.Colors = map[string]string{}
	}
	sf.Colors[folder] = color
	b, _ := json.MarshalIndent(sf, "", "  ")
	return l.root.WriteFile(shelfName, b, 0o666)
}

type hub struct {
	mu   sync.Mutex
	subs map[chan struct{}]bool
}

func newHub() *hub { return &hub{subs: map[chan struct{}]bool{}} }
func (h *hub) tell() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// ---- http ----

type httpErr struct {
	code int
	msg  string
}

func (e httpErr) Error() string { return e.msg }
func bad(s string) error        { return httpErr{400, s} }

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	// api answers with JSON. Everything but the sign-in calls needs a signed-in visitor.
	api := func(pat string, open bool, fn func(w http.ResponseWriter, r *http.Request) (any, error)) {
		mux.HandleFunc(pat, func(w http.ResponseWriter, r *http.Request) {
			if !open && !s.set.signedIn(r) {
				reply(w, r, 401, map[string]string{"error": "Sign in first"})
				return
			}
			if r.Method != "GET" && r.Header.Get("X-SineShelf") == "" { // another site's form can't send this
				reply(w, r, 403, map[string]string{"error": "That request didn't come from SineShelf"})
				return
			}
			v, err := fn(w, r)
			if err != nil {
				code := 409
				var he httpErr
				if errors.As(err, &he) {
					code = he.code
				} else if errors.Is(err, errGone) {
					code = 404
				}
				if r.Context().Err() == nil && code != 404 {
					s.log.Warn("request", r.Pattern+" "+plainErr(err))
				}
				reply(w, r, code, map[string]string{"error": sentence(plainErr(err))})
				return
			}
			if v != nil {
				reply(w, r, 200, v)
			}
		})
	}
	ok := map[string]bool{"ok": true}
	rec := func(r *http.Request) (*Rec, error) {
		if x := s.lib.get(r.PathValue("id")); x != nil {
			return x, nil
		}
		return nil, errGone
	}

	api("GET /api/state", true, func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"version": version, "new": s.set.isNew(), "in": s.set.signedIn(r), "open": s.set.get().Open}, nil
	})
	api("POST /api/setup", true, func(w http.ResponseWriter, r *http.Request) (any, error) {
		if !s.set.isNew() {
			return nil, httpErr{403, "It is already set up"}
		}
		var in struct {
			Password string
			Open     bool
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		if in.Open {
			return ok, s.set.change(func(p *Prefs) { p.Open = true })
		}
		return ok, s.password(w, r, in.Password)
	})
	api("POST /api/login", true, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Password, Code string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		good, need, wait := s.set.try(in.Password, in.Code, visitor(r))
		if wait > 0 {
			return nil, httpErr{429, fmt.Sprintf("Too many tries. Wait %d seconds", int(wait.Seconds())+1)}
		}
		if need && in.Code == "" {
			return map[string]bool{"code": true}, nil
		}
		if need {
			return nil, httpErr{401, "That code isn't right. Codes change every 30 seconds"}
		}
		if !good {
			return nil, httpErr{401, "That isn't the password"}
		}
		s.cookie(w, r)
		return ok, nil
	})
	api("POST /api/logout", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1})
		return ok, nil
	})
	api("GET /api/settings", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		p := s.set.get()
		return map[string]any{"prefs": p, "open": p.Open, "twoStep": p.TOTP != nil, "debug": time.Now().Before(p.Debug), "canWrite": s.lib.canWrite()}, nil
	})
	api("POST /api/settings", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		p := s.set.get()
		in := struct {
			*Prefs
			Debug    *bool   `json:"debug"`
			Password *string `json:"password"`
			Current  string  `json:"current"`
			Code     string  `json:"code"`
			Open     *bool   `json:"open"`
		}{Prefs: &p}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		if in.Password != nil || in.Open != nil {
			if !s.set.get().Open {
				if good, need, wait := s.set.try(in.Current, in.Code, visitor(r)); wait > 0 {
					return nil, httpErr{429, fmt.Sprintf("Too many tries. Wait %d seconds", int(wait.Seconds())+1)}
				} else if need {
					return nil, httpErr{403, "That code isn't right. Codes change every 30 seconds"}
				} else if !good {
					return nil, httpErr{403, "That isn't the current password"}
				}
			}
			if in.Password != nil {
				return ok, s.password(w, r, *in.Password)
			}
			return ok, s.set.change(func(x *Prefs) { x.Open, x.Pass, x.Salt, x.TOTP = true, nil, nil, nil })
		}
		return ok, s.set.change(func(x *Prefs) {
			x.TidyNames, x.NeverTouch, x.Analyze, x.ListenGB = p.TidyNames, p.NeverTouch, p.Analyze, max(1, min(500, p.ListenGB))
			if in.Debug != nil {
				x.Debug = time.Time{}
				if *in.Debug {
					x.Debug = time.Now().Add(7 * 24 * time.Hour)
				}
			}
			s.lib.poke()
		})
	})

	// Two-step sign-in: ask for a key, then prove the phone has it. Turning it off takes the password and a code.
	api("POST /api/twostep", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Key, Code, Current string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		p := s.set.get()
		if p.Open {
			return nil, httpErr{400, "Set a password first"}
		}
		b32 := base32.StdEncoding.WithPadding(base32.NoPadding)
		switch {
		case p.TOTP != nil:
			good, _, wait := s.set.try(in.Current, in.Code, visitor(r))
			if wait > 0 {
				return nil, httpErr{429, fmt.Sprintf("Too many tries. Wait %d seconds", int(wait.Seconds())+1)}
			}
			if !good {
				return nil, httpErr{403, "The password or the code isn't right"}
			}
			return ok, s.set.change(func(p *Prefs) { p.TOTP = nil })
		case in.Key == "":
			key := make([]byte, 20)
			rand.Read(key)
			k := b32.EncodeToString(key)
			link := "otpauth://totp/SineShelf?issuer=SineShelf&secret=" + k
			c, err := qr.Encode(link, qr.M)
			if err != nil {
				return nil, err
			}
			return map[string]string{"key": k, "link": link, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(c.PNG())}, nil
		}
		key, err := b32.DecodeString(in.Key)
		if err != nil || len(key) != 20 || matches(key, in.Code, time.Now()) == 0 {
			return nil, httpErr{400, "That code isn't right. Codes change every 30 seconds"}
		}
		return ok, s.set.change(func(p *Prefs) { p.TOTP = key })
	})

	api("GET /api/library", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return s.lib.overview(), nil })
	api("GET /api/list", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return s.lib.list(r.URL.Query()), nil })
	api("GET /api/words", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return s.lib.words(), nil })
	api("GET /api/onair", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return s.lib.stations(time.Now()), nil })
	api("POST /api/scan", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.lib.mu.RLock()
		old := time.Since(s.lib.scanned)
		s.lib.mu.RUnlock()
		if old < 5*time.Second {
			return ok, nil
		}
		return ok, s.lib.scan()
	})
	api("GET /api/rec/{id}", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		x, err := rec(r)
		if err != nil {
			return nil, err
		}
		if !x.Probed || !x.Analyzed {
			s.lib.want(x.ID)
		}
		return s.lib.full(x), nil
	})
	api("PATCH /api/rec/{id}", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		x, err := rec(r)
		if err != nil {
			return nil, err
		}
		in := struct {
			Title, Where, Source, Notes, Folder, WhenText, When *string
			Who, Tags                                           *[]string
			Star                                                *bool
		}{}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		change := func(n *Labels) error {
			set := func(d *string, v *string) {
				if v != nil {
					*d = *v
				}
			}
			set(&n.Title, in.Title)
			set(&n.Where, in.Where)
			set(&n.Source, in.Source)
			set(&n.Notes, in.Notes)
			if in.Who != nil {
				n.Who = *in.Who
			}
			if in.Tags != nil {
				n.Tags = *in.Tags
			}
			if in.Star != nil {
				n.Star = *in.Star
			}
			if in.When != nil {
				d := when.Parse(*in.When)
				if x, ok := when.Say(*in.When); ok || *in.When == "" {
					d = x
				}
				n.When = d.EDTF
			}
			if in.WhenText != nil {
				d, ok := when.Say(*in.WhenText)
				if !ok {
					return bad(fmt.Sprintf("%q can't be read as a date. Try summer 1994, about 1987, or July 14, 2001", *in.WhenText))
				}
				n.When = d.EDTF
			}
			if len(n.Notes) > 100_000 || len(n.Title) > 1000 {
				return bad("That is too long")
			}
			return nil
		}
		y, c, err := s.lib.edit(r.Context(), x.ID, Edit{Labels: change, Folder: in.Folder})
		if err != nil {
			return nil, err
		}
		return map[string]any{"rec": s.lib.full(y), "change": c}, nil
	})
	api("GET /api/preview", false, func(w http.ResponseWriter, r *http.Request) (any, error) { // what one typed line would mean
		q := r.URL.Query()
		x := s.lib.get(q.Get("id"))
		if x == nil {
			return nil, errGone
		}
		line := q.Get("line")
		if len(line) > 1000 {
			return nil, bad("That is too long")
		}
		d, title := when.Find(line)
		if q.Has("plain") { // those words weren't a date after all
			d, title = when.Date{}, line
		}
		if title == "" { // the whole line is a date: then that is its name too
			title = line
		}
		n := x.Labels
		n.Title = strings.TrimSpace(title)
		if d.EDTF != "" {
			n.When = d.EDTF
		} else if n.When == "" {
			n.When = q.Get("when")
		}
		return map[string]any{"title": n.Title, "when": n.When, "whenText": when.Parse(n.When).Text, "file": s.lib.fileName(x, tidy(n)), "found": d.EDTF != ""}, nil
	})
	api("POST /api/rec/{id}/aside", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		x, err := rec(r)
		if err != nil {
			return nil, err
		}
		to := path.Join(asideDir, x.dir())
		if x.aside() {
			to = strings.TrimPrefix(strings.TrimPrefix(x.dir(), asideDir), "/")
		}
		y, c, err := s.lib.edit(r.Context(), x.ID, Edit{Folder: &to, Exact: true})
		if err != nil {
			return nil, err
		}
		return map[string]any{"rec": s.lib.full(y), "change": c}, nil
	})
	api("POST /api/rec/{id}/original", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		y, err := s.lib.restore(r.Context(), r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"rec": s.lib.full(y)}, nil
	})
	api("POST /api/undo", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ N int }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		c, err := s.lib.undo(r.Context(), in.N)
		return map[string]any{"change": c}, err
	})
	api("GET /api/history", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.lib.mu.RLock()
		defer s.lib.mu.RUnlock()
		h := s.lib.hist
		out := []Change{}
		for _, c := range slices.Backward(h[max(0, len(h)-200):]) {
			out = append(out, *c)
		}
		return out, nil
	})
	api("POST /api/folders", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct{ Path, To, Color, Do string }
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return s.lib.folder(in.Do, in.Path, in.To, in.Color)
	})
	api("POST /api/upload", false, s.upload)

	api("GET /api/rec/{id}/peaks", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		x, err := rec(r)
		if err != nil {
			return nil, err
		}
		b, err := os.ReadFile(filepath.Join(s.lib.data, "peaks", x.ID))
		if err != nil {
			s.lib.update(x.ID, func(r *Rec) { r.Analyzed = r.Err != "" })
			s.lib.want(x.ID)
			return nil, httpErr{404, "The waveform isn't drawn yet"}
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		packed(w, r, b)
		return nil, nil
	})
	api("GET /api/rec/{id}/pcm", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		x, err := rec(r)
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(r.URL.Query().Get("c"))
		if err != nil || n < 0 || float64(n*pcmSecs) > x.Dur+1 {
			return nil, bad("No sound there")
		}
		b, err := s.lib.pcm(r.Context(), x, n)
		if err != nil {
			return nil, errors.New("this stretch can't be read")
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.Write(b)
		return nil, nil
	})
	api("GET /api/rec/{id}/audio", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		x, err := rec(r)
		if err != nil {
			return nil, err
		}
		f, err := s.lib.root.Open(x.Path)
		if err != nil {
			return nil, errGone
		}
		defer f.Close()
		h := w.Header()
		h.Set("Content-Type", "application/octet-stream")
		if fu := s.lib.full(x); fu.Direct != "" {
			t, _, _ := strings.Cut(fu.Direct, ";")
			h.Set("Content-Type", t)
		}
		if r.URL.Query().Has("save") {
			h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(x.base()))
		}
		http.ServeContent(w, r, "", time.Unix(0, x.Mod), f)
		return nil, nil
	})
	api("GET /api/rec/{id}/listen", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		x, err := rec(r)
		if err != nil {
			return nil, err
		}
		p, job := s.lib.listen(x)
		if job != nil {
			select {
			case <-job.done:
				if job.err != nil {
					return nil, errors.New("this recording can't be made playable")
				}
			case <-time.After(5 * time.Second): // a proxy gives up on a silent answer, so say it isn't ready and be asked again
				reply(w, r, 202, map[string]bool{"wait": true})
				return nil, nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		http.ServeFile(w, r, p)
		return nil, nil
	})
	api("GET /api/page", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.lib.page(w, r.URL.Query().Get("folder"))
	})
	api("GET /api/check", false, func(w http.ResponseWriter, r *http.Request) (any, error) { return s.lib.checkAll(r.Context()), nil })
	api("GET /api/report", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment; filename=sineshelf-report-"+time.Now().Format("2006-01-02")+".zip")
		return nil, s.lib.report(r.Context(), w)
	})
	api("POST /api/mark", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.log.Warn("mark", "someone marked this moment")
		return ok, nil
	})
	api("GET /api/events", false, s.events)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, 404, map[string]string{"error": "No such thing"})
	})
	mux.HandleFunc("/", s.static)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if e := recover(); e != nil && e != http.ErrAbortHandler {
				s.log.Warn("crash", fmt.Sprintf("%s: %v %s", r.Pattern, e, debug.Stack()))
				http.Error(w, "Something went wrong", 500)
			}
		}()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self' blob:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'self'")
		if (s.set.get().Open || s.set.isNew()) && fromOutside(r) {
			http.Error(w, "SineShelf has no password yet, so it only answers at home. Open it from your own network and set one under Settings, Access.", 403)
			return
		}
		t0 := time.Now()
		mux.ServeHTTP(w, r)
		if s.log.debug() {
			s.log.Line("request", r.Method+" "+r.Pattern, time.Since(t0))
		}
	})
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func body(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := d.Decode(v); err != nil {
		return bad("That request can't be read")
	}
	return nil
}

func packed(w http.ResponseWriter, r *http.Request, b []byte) {
	w.Header().Set("Vary", "Accept-Encoding")
	if len(b) > 1400 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		z, _ := gzip.NewWriterLevel(w, 5)
		z.Write(b)
		z.Close()
		return
	}
	w.Write(b)
}

func reply(w http.ResponseWriter, r *http.Request, code int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		code, b = 500, []byte(`{"error":"Something went wrong"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if code != 200 {
		w.WriteHeader(code)
		w.Write(b)
		return
	}
	packed(w, r, b)
}

func (s *Server) cookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.set.token(), Path: "/", MaxAge: 180 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
}

func (s *Server) password(w http.ResponseWriter, r *http.Request, p string) error {
	if len([]rune(p)) < 8 {
		return bad("Use at least 8 characters")
	}
	if len(p) > 1000 {
		return bad("That is too long")
	}
	if err := s.set.setPassword(p); err != nil {
		return err
	}
	s.cookie(w, r)
	return nil
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if p == "" {
		p = "index.html"
	}
	b, err := fs.ReadFile(webFS, "web/"+p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	t := map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2", ".webmanifest": "application/manifest+json"}[path.Ext(p)]
	w.Header().Set("Content-Type", cmp.Or(t, "application/octet-stream"))
	h := fnv.New64a()
	h.Write(b)
	tag := fmt.Sprintf(`"%x"`, h.Sum64())
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(304)
		return
	}
	packed(w, r, b)
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) (any, error) {
	fl, can := w.(http.Flusher)
	if !can {
		return nil, bad("No live updates here")
	}
	c := make(chan struct{}, 1)
	h := s.lib.hub
	h.mu.Lock()
	h.subs[c] = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.subs, c); h.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, "retry: 3000\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return nil, nil
		case <-c:
			fmt.Fprint(w, "data: changed\n\n")
			fl.Flush()
			time.Sleep(700 * time.Millisecond) // many files changing at once are one piece of news
		case <-time.After(25 * time.Second):
			fmt.Fprint(w, ": still here\n\n")
			fl.Flush()
		}
	}
}

// upload saves files as they arrive under a temporary name, then gives each one a free name.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) (any, error) {
	l := s.lib
	folder, err := l.cleanFolder(r.URL.Query().Get("folder"))
	if err != nil {
		return nil, err
	}
	folder = l.folderAs(folder)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, bad("No files arrived")
	}
	var saved, refused []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, bad("The upload stopped early")
		}
		name := path.Base(strings.ReplaceAll(p.FileName(), "\\", "/"))
		ext := path.Ext(name)
		if !audioExt[strings.ToLower(ext)] {
			refused = append(refused, name)
			continue
		}
		name = cmp.Or(names.Clean(names.Stem(name)), "Recording") + ext
		if folder != "" {
			if err := l.root.MkdirAll(folder, 0o777); err != nil {
				return nil, err
			}
		}
		tmp := path.Join(folder, tags.TempPrefix+"upload-"+newID())
		f, err := l.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(f, p)
		if err == nil {
			err = f.Sync()
		}
		f.Close()
		if err != nil {
			l.root.Remove(tmp)
			return nil, bad("The upload stopped early")
		}
		if ms, err := strconv.ParseInt(r.URL.Query().Get("modified"), 10, 64); err == nil && ms > 0 {
			t := time.UnixMilli(ms)
			l.root.Chtimes(tmp, t, t)
		}
		l.write.Lock()
		to := l.free(path.Join(folder, name), "")
		err = l.root.Rename(tmp, to)
		l.write.Unlock()
		if err != nil {
			l.root.Remove(tmp)
			return nil, err
		}
		saved = append(saved, to)
	}
	if err := l.scan(); err != nil {
		return nil, err
	}
	return map[string]any{"saved": len(saved), "refused": refused}, nil
}

func (l *Library) canWrite() bool {
	const p = ".sineshelf-write"
	if err := l.root.WriteFile(p, nil, 0o666); err != nil {
		return false
	}
	l.root.Remove(p)
	return true
}

type FolderInfo struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
	Color string `json:"color"`
}

func (l *Library) overview() any {
	colors := l.colors()
	l.mu.RLock()
	defer l.mu.RUnlock()
	count := map[string]int{}
	pile, unnamed, aside, star, total, busy, hours := 0, 0, 0, 0, 0, 0, 0.0
	for _, r := range l.recs {
		if r.aside() {
			aside++
			continue
		}
		total++
		hours += r.Dur / 3600
		if r.pile() {
			pile++
		} else if r.unnamed() {
			unnamed++
		}
		if r.Star {
			star++
		}
		if !r.Probed {
			busy++
		}
		for d := r.dir(); d != "" && d != "."; d = path.Dir(d) {
			count[d]++
		}
	}
	fs := []FolderInfo{}
	for f := range l.folders {
		if f == asideDir || strings.HasPrefix(f, asideDir+"/") {
			continue
		}
		top, _, _ := strings.Cut(f, "/")
		fs = append(fs, FolderInfo{f, count[f], colors[top]})
	}
	slices.SortFunc(fs, func(a, b FolderInfo) int {
		return slices.CompareFunc(strings.Split(a.Path, "/"), strings.Split(b.Path, "/"), func(x, y string) int {
			return cmp.Or(cmp.Compare(strings.ToLower(x), strings.ToLower(y)), cmp.Compare(x, y))
		})
	})
	// The pads: where recordings were filed lately, then the folders that hold the most.
	score := map[string]float64{}
	for i, c := range l.hist {
		if d := path.Dir(c.To); c.What == "Filed" && !c.Undone && d != "." && l.folders[d] {
			score[d] += 1000 + float64(i)/10
		}
	}
	for _, r := range l.recs {
		if !r.pile() && !r.aside() {
			score[r.dir()]++
		}
	}
	for f := range l.folders {
		if !strings.HasPrefix(f, asideDir) {
			score[f] += .1
		}
	}
	pads := []string{}
	for f := range score {
		if l.folders[f] {
			pads = append(pads, f)
		}
	}
	slices.SortFunc(pads, func(a, b string) int { return cmp.Or(cmp.Compare(score[b], score[a]), cmp.Compare(a, b)) })
	return map[string]any{"folders": fs, "pile": pile, "unnamed": unnamed, "aside": aside, "star": star, "total": total, "hours": hours, "reading": busy, "pads": pads[:min(9, len(pads))], "scanned": !l.scanned.IsZero()}
}

func (l *Library) list(q url.Values) any {
	folder, view, find, sort := q.Get("folder"), q.Get("view"), strings.Fields(strings.ToLower(q.Get("q"))), q.Get("sort")
	from, _ := strconv.Atoi(q.Get("from"))
	l.mu.RLock()
	var rs []*Rec
	for _, r := range l.recs {
		switch {
		case view == "aside":
			if !r.aside() {
				continue
			}
		case r.aside(),
			view == "pile" && !r.pile(),
			view == "unnamed" && (r.pile() || !r.unnamed()),
			view == "star" && !r.Star,
			folder != "" && !strings.HasPrefix(r.Path, folder+"/"):
			continue
		}
		if len(find) > 0 {
			// Folder names count as words, so nobody has to repeat them as tags.
			hay := strings.ToLower(strings.Join([]string{r.Path, r.Title, strings.Join(r.Who, " "), r.Where, r.Source, strings.Join(r.Tags, " "), r.Notes, r.OrigName, when.Parse(r.When).Text, r.When}, "\n"))
			if slices.ContainsFunc(find, func(w string) bool { return !strings.Contains(hay, w) }) {
				continue
			}
		}
		rs = append(rs, r.clone())
	}
	l.mu.RUnlock()
	byName := func(a, b *Rec) int {
		return cmp.Or(natural(strings.ToLower(a.name()), strings.ToLower(b.name())), cmp.Compare(a.Path, b.Path))
	}
	slices.SortFunc(rs, func(a, b *Rec) int {
		switch {
		case view == "pile":
			return cmp.Or(natural(strings.ToLower(a.base()), strings.ToLower(b.base())), cmp.Compare(a.ID, b.ID))
		case sort == "when":
			return cmp.Or(cmp.Compare(b.When, a.When), byName(a, b))
		case sort == "length":
			return cmp.Or(cmp.Compare(b.Dur, a.Dur), byName(a, b))
		}
		return byName(a, b)
	})
	out := []*Item{}
	const page = 200
	for _, r := range rs[min(max(from, 0), len(rs)):min(max(from, 0)+page, len(rs))] {
		out = append(out, l.item(r))
	}
	return map[string]any{"total": len(rs), "items": out}
}

// natural sorts "Take 2" before "Take 10".
func natural(a, b string) int {
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	for a != "" && b != "" {
		if digit(a[0]) && digit(b[0]) {
			i, j := 0, 0
			for i < len(a) && digit(a[i]) {
				i++
			}
			for j < len(b) && digit(b[j]) {
				j++
			}
			x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if c := cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(x, y)); c != 0 {
				return c
			}
			a, b = a[i:], b[j:]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

func (l *Library) words() any {
	l.mu.RLock()
	defer l.mu.RUnlock()
	m := map[string]map[string]int{"tags": {}, "who": {}, "where": {}, "source": {}}
	for _, r := range l.recs {
		for _, t := range r.Tags {
			m["tags"][t]++
		}
		for _, t := range r.Who {
			m["who"][t]++
		}
		if r.Where != "" {
			m["where"][r.Where]++
		}
		if r.Source != "" {
			m["source"][r.Source]++
		}
	}
	out := map[string][]string{}
	for k, v := range m {
		ks := []string{}
		for w := range v {
			ks = append(ks, w)
		}
		slices.SortFunc(ks, func(a, b string) int { return cmp.Or(cmp.Compare(v[b], v[a]), cmp.Compare(a, b)) })
		out[k] = ks[:min(400, len(ks))]
	}
	return out
}

func (l *Library) folder(do, p, to, color string) (any, error) {
	ok := map[string]bool{"ok": true}
	p, err := l.cleanFolder(p)
	if err != nil {
		return nil, bad(sentence(err.Error()))
	}
	if p == "" || p == asideDir || strings.HasPrefix(p, asideDir+"/") {
		return nil, bad("That folder can't be changed")
	}
	l.mu.RLock()
	there := l.folders[p]
	l.mu.RUnlock()
	if do != "new" && !there {
		return nil, httpErr{404, "That folder isn't there any more"}
	}
	switch do {
	case "new":
		p = l.folderAs(p)
		if err := l.root.MkdirAll(p, 0o777); err != nil {
			return nil, err
		}
		return map[string]string{"path": p}, l.scan()
	case "color":
		if !slices.Contains(palette, color) {
			return nil, bad("That isn't one of the colors")
		}
		return ok, l.setColor(p, color)
	case "delete":
		if err := l.root.Remove(p); err != nil {
			return nil, errors.New("only an empty folder can be removed")
		}
		return ok, l.scan()
	case "rename":
		to, err := l.cleanFolder(to)
		if err != nil {
			return nil, bad(sentence(err.Error()))
		}
		if to == "" || to == p || strings.HasPrefix(to+"/", p+"/") || strings.HasPrefix(to+"/", asideDir+"/") {
			return nil, bad("Give it another name")
		}
		l.write.Lock()
		defer l.write.Unlock()
		if !strings.EqualFold(to, p) && l.taken(strings.TrimSuffix(path.Dir(to), "."))[strings.ToLower(path.Base(to))] {
			return nil, bad("There is already something with that name")
		}
		if d := path.Dir(to); d != "." {
			if err := l.root.MkdirAll(d, 0o777); err != nil {
				return nil, err
			}
		}
		colors := l.colors()
		if err := l.root.Rename(p, to); err != nil {
			return nil, err
		}
		l.mu.Lock()
		for _, r := range l.recs {
			if rest, in := strings.CutPrefix(r.Path, p+"/"); in {
				delete(l.paths, r.Path)
				r.Path = to + "/" + rest
				l.paths[r.Path] = r.ID
			}
		}
		l.follow(p, to)
		l.dirty = true
		l.moves++
		l.mu.Unlock()
		l.saveSoon()
		if !strings.Contains(p, "/") && !strings.Contains(to, "/") {
			go l.setColor(to, colors[p])
		}
		l.record(&Change{What: folderRenamed, From: p, To: to})
		return map[string]string{"path": to}, l.scan()
	}
	return nil, bad("No such thing to do")
}
