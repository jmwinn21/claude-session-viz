package stats

import (
	"math"
	"sort"
	"time"

	"csviz/internal/parse"
)

// Trend is one group's last 7 days next to the 7 before them.
type Trend struct {
	Key          string  `json:"key"`
	Sessions     int     `json:"sessions"`
	PrevSessions int     `json:"prevSessions"`
	Cost         float64 `json:"cost"`
	PrevCost     float64 `json:"prevCost"`
	CacheHit     float64 `json:"cacheHit"`
	PrevCacheHit float64 `json:"prevCacheHit"`
}

// Weekly compares the 7 days ending at the end of end's day with the 7 days before, per key
// (key "" for every row together), biggest cost change first. Groups with no sessions in either
// week are left out.
func Weekly(rows []Row, end time.Time, key func(Row) string) []Trend {
	e := end.Local()
	to := time.Date(e.Year(), e.Month(), e.Day()+1, 0, 0, 0, 0, time.Local)
	mid, from := to.AddDate(0, 0, -7), to.AddDate(0, 0, -14)
	type acc struct{ now, prev []Row }
	by, keys := map[string]*acc{}, []string{}
	for _, r := range rows {
		t := r.S.Start
		if t.Before(from) || !t.Before(to) {
			continue
		}
		k := key(r)
		a := by[k]
		if a == nil {
			a = &acc{}
			by[k], keys = a, append(keys, k)
		}
		if t.Before(mid) {
			a.prev = append(a.prev, r)
		} else {
			a.now = append(a.now, r)
		}
	}
	sum := func(rs []Row) (n int, c, hit float64) {
		var u parse.Usage
		for _, r := range rs {
			c += r.Cost
			u.Add(r.Usage)
		}
		return len(rs), c, CacheHit(u)
	}
	out := make([]Trend, 0, len(keys))
	for _, k := range keys {
		t := Trend{Key: k}
		t.Sessions, t.Cost, t.CacheHit = sum(by[k].now)
		t.PrevSessions, t.PrevCost, t.PrevCacheHit = sum(by[k].prev)
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return math.Abs(out[i].Cost-out[i].PrevCost) > math.Abs(out[j].Cost-out[j].PrevCost)
	})
	return out
}
