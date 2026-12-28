package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/au12/SineShelf/internal/names"
	"github.com/au12/SineShelf/internal/tags"
	"github.com/au12/SineShelf/internal/when"
)

const asideDir = "_Set aside"
const sidecarExt = ".labels.txt"

var audioExt = map[string]bool{}

func init() {
	for _, e := range strings.Fields("wav wave bwf rf64 w64 aif aiff aifc flac mp3 mp2 m4a m4b mp4 aac alac caf ogg oga opus spx wma asf amr 3gp 3ga awb au snd ape wv tta dsf voc dss gsm webm mka qta ac3 oma aa3") {
		audioExt["."+e] = true
	}
}

// Labels are what a person writes about a recording. They live in the file.
type Labels struct {
	Title  string   `json:"title"`
	When   string   `json:"when"` // EDTF
	Who    []string `json:"who"`
	Where  string   `json:"where"`
	Source string   `json:"source"`
	Tags   []string `json:"tags"`
	Notes  string   `json:"notes"`
	Star   bool     `json:"star"`
}

// Rec is one recording as the index knows it. Everything here can be worked out again from the files.
type Rec struct {
	ID   string
	Path string // from the top of the library, with slashes
	Size int64
	Mod  int64 // Unix nanoseconds
	Labels

	Key      string // written into the file with its first label, so its history outlives the index
	OrigName string // the first name, once a label was saved
	OrigDate string // the first file time, RFC 3339
	Sidecar  bool

	Probed   bool
	Err      string
	Dur      float64
	Codec    string
	Rate     int
	Channels int
	Bits     int
	Device   string
	Made     string // date written by the recorder, 2006-01-02 or longer

	Analyzed bool
	Loud     float64 // LUFS
	Hash     string  // of the stored sound alone
	Mini     []byte
	First    float64 // where something first happens
	Spots    []float64
	Flaw     string // silent, left or right (the only side with sound)

	Lost int64 // when it went missing, in Unix seconds. It is kept a while, in case the share just wasn't there
}

func (r *Rec) dir() string {
	if d := path.Dir(r.Path); d != "." {
		return d
	}
	return ""
}
func (r *Rec) base() string { return path.Base(r.Path) }
func (r *Rec) name() string {
	if r.Title != "" {
		return r.Title
	}
	return names.Stem(r.base())
}
func (r *Rec) aside() bool   { return r.Path == asideDir || strings.HasPrefix(r.Path, asideDir+"/") }
func (r *Rec) pile() bool    { return r.dir() == "" }
func (r *Rec) unnamed() bool { return r.Title == "" && names.Machine(r.base()) }
func (r *Rec) clone() *Rec   { c := *r; return &c }

type Library struct {
	dir, data string
	root      *os.Root
	mu        sync.RWMutex
	recs      map[string]*Rec
	paths     map[string]string // path to ID
	lost      map[string]*Rec
	folders   map[string]bool
	scanned   time.Time
	scanning  bool
	dirty     bool
	write     sync.Mutex // one change to the files at a time
	moves     int        // counts changes to files, so a scan can tell it was overtaken
	soon      *time.Timer
	hist      []*Change
	wanted    []string
	wake      chan struct{}
	hub       *hub
	set       *Settings
	log       *Trace
}

func newID() string { b := make([]byte, 6); rand.Read(b); return hex.EncodeToString(b) }

func openLibrary(dir, data string, set *Settings, log *Trace) (*Library, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range []string{"peaks", "listen", "originals"} {
		if err := os.MkdirAll(filepath.Join(data, d), 0o755); err != nil {
			return nil, err
		}
	}
	l := &Library{dir: dir, data: data, root: root, recs: map[string]*Rec{}, paths: map[string]string{}, lost: map[string]*Rec{}, folders: map[string]bool{}, wake: make(chan struct{}, 1), hub: newHub(), set: set, log: log}
	if f, err := os.Open(filepath.Join(data, "index.gob")); err == nil {
		var rs []*Rec
		if gob.NewDecoder(f).Decode(&rs) == nil {
			for _, r := range rs {
				if r.Lost > 0 {
					l.lost[r.ID] = r
					continue
				}
				l.recs[r.ID], l.paths[r.Path] = r, r.ID
			}
		}
		f.Close()
	}
	l.loadHistory()
	return l, nil
}

func (l *Library) save() {
	l.mu.Lock()
	if !l.dirty {
		l.mu.Unlock()
		return
	}
	l.dirty = false
	rs := make([]*Rec, 0, len(l.recs))
	for _, r := range l.recs {
		rs = append(rs, r.clone())
	}
	for _, r := range l.lost {
		rs = append(rs, r.clone())
	}
	l.mu.Unlock()
	tmp := filepath.Join(l.data, "index.tmp")
	f, err := os.Create(tmp)
	if err != nil {
		l.log.Warn("index", "can't save: "+plainErr(err))
		return
	}
	err = gob.NewEncoder(f).Encode(rs)
	f.Close()
	if err == nil {
		os.Rename(tmp, filepath.Join(l.data, "index.gob"))
	}
}

func (l *Library) abs(p string) string { return filepath.Join(l.dir, filepath.FromSlash(p)) }

func skipDir(n string) bool {
	return strings.HasPrefix(n, ".") || n == "@eaDir" || n == "$RECYCLE.BIN" || n == "System Volume Information"
}

// scan makes the index match the folder. The folder is always right.
func (l *Library) scan() error {
	l.mu.Lock()
	if l.scanning {
		l.mu.Unlock()
		return nil
	}
	l.scanning = true
	l.mu.Unlock()
	defer func() { l.mu.Lock(); l.scanning = false; l.mu.Unlock() }()
	for range 6 {
		if done, err := l.scanOnce(); done || err != nil {
			return err
		}
	}
	return nil // files kept moving; the next scan gets it
}

func (l *Library) scanOnce() (bool, error) {
	l.mu.RLock()
	moves := l.moves
	l.mu.RUnlock()
	t0 := time.Now()
	type found struct{ size, mod int64 }
	seen, folders := map[string]found{}, map[string]bool{}
	err := fs.WalkDir(l.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == "." {
				return err
			}
			return nil // an unreadable folder doesn't hide the others
		}
		if d.IsDir() {
			if p != "." {
				if skipDir(d.Name()) {
					return fs.SkipDir
				}
				folders[p] = true
			}
			return nil
		}
		n := d.Name()
		if strings.HasPrefix(n, tags.TempPrefix) {
			if i, err := d.Info(); err == nil && time.Since(i.ModTime()) > time.Hour && l.write.TryLock() {
				l.root.Remove(p) // left by a save that was cut off; the recording itself is whole
				l.write.Unlock()
			}
			return nil
		}
		if strings.HasPrefix(n, ".") || !d.Type().IsRegular() || !audioExt[strings.ToLower(path.Ext(n))] {
			return nil
		}
		if i, err := d.Info(); err == nil {
			seen[p] = found{i.Size(), i.ModTime().UnixNano()}
		}
		return nil
	})
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		return false, err
	}
	if l.moves != moves { // something was filed or saved meanwhile, so what was seen is already old
		return false, nil
	}
	l.scanned = time.Now()
	changed := !maps.Equal(l.folders, folders)
	l.folders = folders
	gone := map[found][]*Rec{}
	for id, r := range l.recs {
		if _, ok := seen[r.Path]; !ok {
			r.Lost = time.Now().Unix()
			l.lost[id] = r
			delete(l.recs, id)
			delete(l.paths, r.Path)
			changed = true
		}
	}
	for id, r := range l.lost {
		if time.Since(time.Unix(r.Lost, 0)) > 180*24*time.Hour {
			delete(l.lost, id)
			continue
		}
		gone[found{r.Size, r.Mod}] = append(gone[found{r.Size, r.Mod}], r)
	}
	fresh := map[found]int{}
	for p, f := range seen {
		if l.paths[p] == "" {
			fresh[f]++
		}
	}
	for p, f := range seen {
		if id, ok := l.paths[p]; ok {
			if r := l.recs[id]; r.Size != f.size || r.Mod != f.mod {
				l.recs[id] = &Rec{ID: id, Path: p, Size: f.size, Mod: f.mod}
				changed = true
			}
			continue
		}
		r := &Rec{ID: newID(), Path: p, Size: f.size, Mod: f.mod}
		// Moved or renamed behind our back? Only if there is no doubt which one it was.
		g := gone[f]
		i := slices.IndexFunc(g, func(x *Rec) bool { return x.Path == p })
		if i < 0 {
			i = slices.IndexFunc(g, func(x *Rec) bool { return x.base() == path.Base(p) })
			if i >= 0 && slices.ContainsFunc(g[i+1:], func(x *Rec) bool { return x.base() == path.Base(p) }) {
				i = -1
			}
		}
		if i < 0 && len(g) == 1 && fresh[f] == 1 {
			i = 0
		}
		if i >= 0 {
			r, gone[f] = g[i], slices.Delete(slices.Clone(g), i, i+1)
			r.Path, r.Lost = p, 0
			r.Probed = false // its labels are read again from the file itself
			delete(l.lost, r.ID)
		}
		l.recs[r.ID], l.paths[p] = r, r.ID
		changed = true
	}
	l.log.Line("scan", fmt.Sprintf("%d recordings, %d folders", len(seen), len(folders)), time.Since(t0))
	if changed {
		l.dirty = true
		l.hub.tell()
		l.poke()
	}
	return true, nil
}

func (l *Library) poke() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *Library) get(id string) *Rec {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if r := l.recs[id]; r != nil {
		return r.clone()
	}
	return nil
}

// want puts a recording someone is looking at in front of the queue.
func (l *Library) want(id string) {
	l.mu.Lock()
	l.wanted = append(l.wanted, id)
	l.mu.Unlock()
	l.poke()
}

func (l *Library) update(id string, fn func(*Rec)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.recs[id]; r != nil {
		fn(r)
		l.dirty = true
	}
}

// work probes and analyzes, what is being looked at first. One at a time, so playback always has the disk.
func (l *Library) work(ctx context.Context) {
	for {
		var job *Rec
		l.mu.Lock()
		for len(l.wanted) > 0 && job == nil {
			r := l.recs[l.wanted[0]]
			l.wanted = l.wanted[1:]
			if r != nil && !(r.Probed && r.Analyzed) {
				job = r.clone()
			}
		}
		if job == nil {
			var best int
			for _, r := range l.recs {
				p := 0
				switch {
				case !r.Probed:
					p = 4
				case !r.Analyzed && r.Err == "" && l.set.get().Analyze:
					p = 2
				default:
					continue
				}
				if r.pile() {
					p++
				}
				if p > best || p == best && r.Path < job.Path {
					best, job = p, r
				}
			}
			if job != nil {
				job = job.clone()
			}
		}
		l.mu.Unlock()
		if job == nil {
			l.save()
			select {
			case <-ctx.Done():
				return
			case <-l.wake:
			case <-time.After(time.Minute):
			}
			continue
		}
		if ctx.Err() != nil {
			return
		}
		t0 := time.Now()
		if !job.Probed {
			p := l.probe(ctx, job)
			if ctx.Err() != nil {
				return
			}
			l.replace(job, p)
			l.log.Line("read", job.ID+" "+cmp.Or(p.Err, p.Codec), time.Since(t0))
			continue
		}
		a := l.analyze(ctx, job)
		if ctx.Err() != nil {
			return
		}
		l.replace(job, a)
		l.log.Line("analyze", fmt.Sprintf("%s %.0f s of sound %s", job.ID, a.Dur, a.Err), time.Since(t0))
	}
}

// replace stores a result unless the file changed while it was being worked out.
func (l *Library) replace(was, now *Rec) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.recs[was.ID]; r != nil && r.Size == was.Size && r.Mod == was.Mod {
		now.Path = r.Path
		l.recs[was.ID] = now
		l.dirty = true
		l.hub.tell()
	}
}

// ---- changes ----

// Change is one thing the app did to the files, with what is needed to take it back.
type Change struct {
	N      int       `json:"n"`
	Time   time.Time `json:"time"`
	What   string    `json:"what"`
	ID     string    `json:"id,omitempty"`
	From   string    `json:"from,omitempty"`
	To     string    `json:"to,omitempty"`
	Old    *Labels   `json:"old,omitempty"`
	New    *Labels   `json:"new,omitempty"`
	Undone bool      `json:"undone,omitempty"`
}

func (l *Library) loadHistory() {
	b, err := os.ReadFile(filepath.Join(l.data, "history.jsonl"))
	if err != nil {
		return
	}
	byN := map[int]*Change{}
	for line := range strings.Lines(string(b)) {
		c := &Change{}
		if json.Unmarshal([]byte(line), c) != nil {
			continue
		}
		if old := byN[c.N]; old != nil {
			*old = *c
			continue
		}
		byN[c.N] = c
		l.hist = append(l.hist, c)
		if c.What == folderRenamed {
			l.follow(c.From, c.To)
		}
	}
	if len(l.hist) > 2000 {
		l.hist = l.hist[len(l.hist)-2000:]
	}
}

const folderRenamed = "Renamed the folder"

// follow keeps earlier steps pointing at the right place after a folder is renamed.
func (l *Library) follow(from, to string) {
	for _, c := range l.hist {
		if c.What == folderRenamed {
			continue
		}
		for _, x := range []*string{&c.From, &c.To} {
			if rest, in := strings.CutPrefix(*x, from+"/"); in {
				*x = to + "/" + rest
			}
		}
	}
}

// record stores a step and returns a copy, since later steps may still change the original.
func (l *Library) record(c *Change) *Change {
	l.mu.Lock()
	if c.N == 0 {
		c.Time = time.Now()
		c.N = 1
		if n := len(l.hist); n > 0 {
			c.N = l.hist[n-1].N + 1
		}
		l.hist = append(l.hist, c)
	}
	b, _ := json.Marshal(c)
	done := *c
	l.mu.Unlock()
	if f, err := os.OpenFile(filepath.Join(l.data, "history.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		f.Write(append(b, '\n'))
		f.Close()
	}
	return &done
}

var errGone = errors.New("that recording isn't there any more")

// Edit is what one step in the app asks for. Nil means leave as it is.
type Edit struct {
	Labels func(*Labels) error // changes the labels as they are at that moment
	Folder *string
	Exact  bool // the folder was a real one, so its name isn't cleaned
}

func (l *Library) edit(ctx context.Context, id string, e Edit) (*Rec, *Change, error) {
	l.write.Lock()
	defer l.write.Unlock()
	r := l.get(id)
	if r == nil {
		return nil, nil, errGone
	}
	if !r.Probed { // never write labels over ones we haven't read
		l.replace(r, l.probe(ctx, r))
		if r = l.get(id); r == nil || !r.Probed {
			return nil, nil, errGone
		}
	}
	c := &Change{ID: id, From: r.Path, To: r.Path}
	file := r.base()
	if e.Labels != nil {
		n := r.Labels
		if err := e.Labels(&n); err != nil {
			return nil, nil, err
		}
		n = tidy(n)
		if !same(n, r.Labels) {
			old := r.Labels
			c.Old, c.New = &old, &n
			if n.Title != old.Title || n.When != old.When {
				file = l.fileName(r, n)
			}
		}
	}
	folder := r.dir()
	if e.Folder != nil {
		folder = *e.Folder
		if !e.Exact {
			f, err := l.cleanFolder(folder)
			if err != nil {
				return nil, nil, err
			}
			folder = f
		}
	}
	to := path.Join(folder, file)
	if c.New == nil && to == r.Path {
		return r, nil, nil
	}
	if c.New != nil {
		if err := l.setLabels(ctx, r, *c.New); err != nil {
			return nil, nil, err
		}
	}
	if to != r.Path {
		var err error
		if c.To, err = l.move(r, to); err != nil {
			return nil, nil, err
		}
	}
	switch {
	case path.Dir(c.From) != path.Dir(c.To) && strings.HasPrefix(c.To, asideDir+"/"):
		c.What = "Set aside"
	case path.Dir(c.From) != path.Dir(c.To):
		c.What = "Filed"
	case c.New != nil:
		c.What = "Labeled"
	default:
		c.What = "Renamed"
	}
	c = l.record(c)
	l.saveSoon()
	l.hub.tell()
	return l.get(id), c, nil
}

// saveSoon stores the index a moment after a change, so a sudden stop costs next to nothing.
func (l *Library) saveSoon() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.soon == nil {
		l.soon = time.AfterFunc(time.Second, func() {
			l.mu.Lock()
			l.soon = nil
			l.mu.Unlock()
			l.save()
		})
	}
}

func tidy(n Labels) Labels {
	line := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	list := func(in []string) []string {
		out := []string{}
		for _, s := range in {
			s = line(strings.ReplaceAll(s, ";", ","))
			if s != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, s) }) {
				out = append(out, s)
			}
		}
		return out
	}
	n.Title, n.Where, n.Source, n.Who, n.Tags = line(n.Title), line(n.Where), line(n.Source), list(n.Who), list(n.Tags)
	n.Notes = strings.TrimSpace(strings.ReplaceAll(n.Notes, "\r\n", "\n"))
	return n
}
func same(a, b Labels) bool {
	return a.Title == b.Title && a.When == b.When && a.Where == b.Where && a.Source == b.Source && a.Notes == b.Notes && a.Star == b.Star && slices.Equal(a.Who, b.Who) && slices.Equal(a.Tags, b.Tags)
}

// fileName gives a recording its title as a name the first time it gets one, and keeps the two in step from then on.
// A name that never came from here, on a file that already had a title, is left alone.
func (l *Library) fileName(r *Rec, n Labels) string {
	base := r.base()
	if n.Title == "" || !l.set.get().TidyNames || !(r.Title == "" || names.Machine(base) || names.Stem(base) == tidyName(r.Labels)) {
		return base
	}
	if s := tidyName(n); s != "" {
		return s + path.Ext(base)
	}
	return base
}
func tidyName(n Labels) string {
	return names.Clean(strings.TrimSpace(when.Parse(n.When).Plain + " " + names.Clean(n.Title)))
}

// cleanFolder makes a path every computer accepts. Folders that already exist keep their names, whatever is in them.
func (l *Library) cleanFolder(f string) (string, error) {
	var out []string
	f = strings.Trim(f, "/")
	l.mu.RLock()
	for have := f; have != "." && have != ""; have = path.Dir(have) {
		if l.folders[have] {
			out, f = []string{have}, strings.TrimPrefix(f[len(have):], "/")
			break
		}
	}
	l.mu.RUnlock()
	for p := range strings.SplitSeq(strings.Trim(f, "/"), "/") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		c := names.Clean(p)
		if c == "" || skipDir(c) {
			return "", fmt.Errorf("%q can't be a folder name", p)
		}
		out = append(out, c)
	}
	return path.Join(out...), nil
}

// folderAs returns the folder as it already is on disk, whatever its case, so a share never holds both "Radio" and "radio".
func (l *Library) folderAs(f string) string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if f == "" || l.folders[f] {
		return f
	}
	parent, name := path.Split(f)
	parent = l.folderAs2(strings.TrimSuffix(parent, "/"))
	for k := range l.folders {
		if path.Dir(k) == cmp.Or(parent, ".") && strings.EqualFold(path.Base(k), name) {
			return k
		}
	}
	return path.Join(parent, name)
}
func (l *Library) folderAs2(f string) string {
	for k := range l.folders {
		if strings.EqualFold(k, f) {
			return k
		}
	}
	return f
}

func (l *Library) taken(dir string) map[string]bool {
	m := map[string]bool{}
	if d, err := l.root.Open(cmp.Or(dir, ".")); err == nil {
		ns, _ := d.Readdirnames(-1)
		d.Close()
		for _, n := range ns {
			m[strings.ToLower(n)] = true
		}
	}
	return m
}

// free finds a name nothing in the folder uses, comparing as Windows and a Mac do.
func (l *Library) free(to, except string) string {
	dir, base := path.Split(to)
	taken := l.taken(strings.TrimSuffix(dir, "/"))
	if path.Dir(to) == path.Dir(except) {
		delete(taken, strings.ToLower(path.Base(except)))
		delete(taken, strings.ToLower(path.Base(except)+sidecarExt))
	}
	for i := 1; ; i++ {
		n := base
		if i > 1 {
			n = fmt.Sprintf("%s (%d)%s", names.Stem(base), i, path.Ext(base))
		}
		if !taken[strings.ToLower(n)] && !taken[strings.ToLower(n+sidecarExt)] {
			return dir + n
		}
	}
}

// move renames the recording and everything that belongs to it: a photo of the label, a transcript, its sidecar.
func (l *Library) move(r *Rec, to string) (string, error) {
	dir := l.folderAs(strings.TrimSuffix(path.Dir(to), "."))
	if dir != "" {
		if err := l.root.MkdirAll(dir, 0o777); err != nil {
			return "", err
		}
	}
	to = l.free(path.Join(dir, path.Base(to)), r.Path)
	type pair struct{ from, to string }
	mates := []pair{}
	fromDir, stem, toStem := r.dir(), names.Stem(r.base()), names.Stem(path.Base(to))
	if es, err := fs.ReadDir(l.root.FS(), cmp.Or(fromDir, ".")); err == nil {
		sharing := 0
		for _, e := range es {
			if audioExt[strings.ToLower(path.Ext(e.Name()))] && names.Stem(e.Name()) == stem {
				sharing++
			}
		}
		for _, e := range es {
			n := e.Name()
			switch {
			case n == r.base()+sidecarExt:
				mates = append(mates, pair{path.Join(fromDir, n), to + sidecarExt})
			case n == "._"+r.base():
				mates = append(mates, pair{path.Join(fromDir, n), path.Join(dir, "._"+path.Base(to))})
			case sharing == 1 && !e.IsDir() && !audioExt[strings.ToLower(path.Ext(n))] && names.Stem(n) == stem && path.Ext(n) != "":
				mates = append(mates, pair{path.Join(fromDir, n), path.Join(dir, toStem+path.Ext(n))})
			}
		}
	}
	if err := l.root.Rename(r.Path, to); err != nil {
		return "", err
	}
	for _, m := range mates {
		if _, err := l.root.Lstat(m.to); m.from != m.to && err != nil {
			l.root.Rename(m.from, m.to)
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.moves++
	delete(l.paths, r.Path)
	if x := l.recs[r.ID]; x != nil {
		x.Path = to
		l.paths[to] = r.ID
	}
	for d := dir; d != "" && d != "."; d = path.Dir(d) {
		l.folders[d] = true
	}
	l.dirty = true
	return to, nil
}

// undo takes back the newest change, or the one asked for.
func (l *Library) undo(ctx context.Context, n int) (*Change, error) {
	l.mu.RLock()
	var c *Change
	for _, h := range slices.Backward(l.hist) {
		if h.Undone || h.ID == "" || n != 0 && h.N != n {
			continue
		}
		// Asked for "the last step", pass over what can't be taken back: a file since removed, or changed elsewhere.
		if r := l.recs[h.ID]; n == 0 && (r == nil || r.Path != h.To || h.New != nil && r.Probed && !same(*h.New, r.Labels)) {
			continue
		}
		c = h
		break
	}
	l.mu.RUnlock()
	if c == nil {
		return nil, errors.New("there is nothing to undo")
	}
	l.write.Lock()
	defer l.write.Unlock()
	r := l.get(c.ID)
	if r == nil {
		return nil, errGone
	}
	if !r.Probed {
		l.replace(r, l.probe(ctx, r))
		if r = l.get(c.ID); r == nil {
			return nil, errGone
		}
	}
	if r.Path != c.To || c.New != nil && !same(*c.New, r.Labels) {
		return nil, errors.New("this recording was changed again since, so that step can't be undone on its own")
	}
	if c.Old != nil {
		if err := l.setLabels(ctx, r, *c.Old); err != nil {
			return nil, err
		}
	}
	if c.From != c.To {
		if _, err := l.move(r, c.From); err != nil {
			return nil, err
		}
	}
	l.mu.Lock()
	c.Undone = true
	l.mu.Unlock()
	c = l.record(c)
	l.saveSoon()
	l.hub.tell()
	return c, nil
}
