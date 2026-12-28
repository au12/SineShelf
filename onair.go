package main

import (
	"cmp"
	"hash/fnv"
	"slices"
	"strings"
	"time"
)

// On air: every top folder is a station that never stops broadcasting. Where it is comes from the clock,
// so two devices hear the same moment and nothing has to be stored.

type Station struct {
	Folder string  `json:"folder"`
	Color  string  `json:"color"`
	Count  int     `json:"count"`
	Hours  float64 `json:"hours"`
	Now    *Item   `json:"now"`
	At     float64 `json:"at"`
	Next   *Item   `json:"next"`
}

func (l *Library) stations(now time.Time) []Station {
	l.mu.RLock()
	by := map[string][]*Rec{}
	for _, r := range l.recs {
		if r.aside() || r.pile() || !r.Probed || r.Err != "" || r.Dur < 1 || r.Flaw == "silent" {
			continue
		}
		top, _, _ := strings.Cut(r.Path, "/")
		by[top] = append(by[top], r.clone())
	}
	l.mu.RUnlock()
	colors := l.colors()
	out := []Station{}
	for f, rs := range by {
		key := func(r *Rec) uint64 { h := fnv.New64a(); h.Write([]byte(f + r.ID)); return h.Sum64() }
		slices.SortFunc(rs, func(a, b *Rec) int { return cmp.Or(cmp.Compare(key(a), key(b)), cmp.Compare(a.ID, b.ID)) })
		total := 0.0
		for _, r := range rs {
			total += r.Dur
		}
		h := fnv.New32a()
		h.Write([]byte(f))
		t := float64(now.UnixMilli())/1000 + float64(h.Sum32()%86400)
		t -= float64(int64(t/total)) * total
		i := 0
		for ; i < len(rs)-1 && t >= rs[i].Dur; i++ {
			t -= rs[i].Dur
		}
		out = append(out, Station{Folder: f, Color: colors[f], Count: len(rs), Hours: total / 3600, Now: l.item(rs[i]), At: min(t, rs[i].Dur), Next: l.item(rs[(i+1)%len(rs)])})
	}
	slices.SortFunc(out, func(a, b Station) int { return cmp.Compare(strings.ToLower(a.Folder), strings.ToLower(b.Folder)) })
	return out
}
