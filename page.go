package main

import (
	"archive/zip"
	"cmp"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/au12/SineShelf/internal/when"
)

var pageT = template.Must(template.New("").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Name}}</title>
<style>:root{color-scheme:light dark}body{max-width:44rem;margin:0 auto;padding:2.5rem 1.2rem;font:16px/1.5 system-ui,sans-serif;background:light-dark(#C4CCCF,#424F57);color:light-dark(#161B1F,#F2F5F5)}h1{font-size:1.9rem;margin:0}h1+p{margin:.2rem 0 2rem}article{padding:1.1rem 0;border-top:1px solid #0004}h2{font-size:1.1rem;margin:0}p{margin:.2rem 0;white-space:pre-line}audio{width:100%;margin-top:.6rem}small{opacity:.8}</style>
<h1>{{.Name}}</h1><p>{{len .Items}} recordings. Open this page in any browser to listen; it needs nothing else.</p>
{{range .Items}}<article><h2>{{.Title}}</h2><p>{{.About}}</p>{{if .Tags}}<p>{{.Tags}}</p>{{end}}{{if .Notes}}<p>{{.Notes}}</p>{{end}}<audio controls preload="none" src="{{.Src}}"></audio><small>{{.File}}</small></article>{{end}}</html>`))

// page packs a folder with a web page that lists and plays it, for a stick or a drawer. It changes nothing in the library.
func (l *Library) page(w http.ResponseWriter, folder string) error {
	folder, err := l.cleanFolder(folder)
	if err != nil || folder == "" {
		return bad("Pick a folder")
	}
	l.mu.RLock()
	var rs []*Rec
	for _, r := range l.recs {
		if strings.HasPrefix(r.Path, folder+"/") && !r.aside() {
			rs = append(rs, r.clone())
		}
	}
	l.mu.RUnlock()
	if len(rs) == 0 {
		return bad("There are no recordings in that folder")
	}
	slices.SortFunc(rs, func(a, b *Rec) int {
		return cmp.Or(natural(strings.ToLower(a.Path), strings.ToLower(b.Path)), cmp.Compare(a.ID, b.ID))
	})
	type row struct{ Title, About, Tags, Notes, Src, File string }
	var items []row
	for _, r := range rs {
		in := strings.TrimPrefix(r.Path, folder+"/")
		var esc []string
		for p := range strings.SplitSeq(in, "/") {
			esc = append(esc, url.PathEscape(p))
		}
		var about []string
		for _, s := range []string{when.Parse(r.When).Text, clock(r.Dur), strings.Join(r.Who, ", "), r.Where, r.Source} {
			if s != "" {
				about = append(about, s)
			}
		}
		items = append(items, row{r.name(), strings.Join(about, " · "), strings.Join(r.Tags, ", "), r.Notes, "./" + strings.Join(esc, "/"), in})
	}
	name := path.Base(folder)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name)+".zip")
	z := zip.NewWriter(w)
	f, err := z.Create(name + "/Open me to listen.html")
	if err != nil {
		return nil
	}
	pageT.Execute(f, map[string]any{"Name": name, "Items": items})
	for i, r := range rs {
		in, err := l.root.Open(r.Path)
		if err != nil {
			continue
		}
		h := &zip.FileHeader{Name: name + "/" + items[i].File, Method: zip.Store}
		if st, err := in.Stat(); err == nil {
			h.Modified = st.ModTime()
		}
		if out, err := z.CreateHeader(h); err == nil {
			io.Copy(out, in)
		}
		in.Close()
	}
	z.Close()
	return nil
}
