// Package stats rolls sessions up into cost, token and tool numbers.
package stats

import (
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"csviz/internal/config"
	"csviz/internal/parse"
)

// DefaultPrices in USD per million tokens (Anthropic list prices, 2026-11).
// ponytail: cache-write prices assume the standard 1.25x (5m) / 2x (1h) input
// multipliers; override per model in config.toml [pricing."model-id"].
var DefaultPrices = map[string]config.Price{
	"claude-fable-5-2":  {Input: 8, Output: 40, CacheWrite5m: 10, CacheWrite1h: 16, CacheRead: 0.20},
	"claude-opus-5-5":   {Input: 4, Output: 20, CacheWrite5m: 5, CacheWrite1h: 8, CacheRead: 0.20},
	"claude-opus-5":     {Input: 5, Output: 25, CacheWrite5m: 6.25, CacheWrite1h: 10, CacheRead: 0.50},
	"claude-opus-4-8":   {Input: 5, Output: 25, CacheWrite5m: 6.25, CacheWrite1h: 10, CacheRead: 0.50},
	"claude-sonnet-5-5": {Input: 2, Output: 10, CacheWrite5m: 2.50, CacheWrite1h: 4, CacheRead: 0.10},
	"claude-sonnet-5":   {Input: 2, Output: 10, CacheWrite5m: 2.50, CacheWrite1h: 4, CacheRead: 0.20},
	"claude-haiku-5-5":  {Input: 0.10, Output: 0.50, CacheWrite5m: 0.125, CacheWrite1h: 0.20, CacheRead: 0.01},
}

func Prices(overrides map[string]config.Price) map[string]config.Price {
	out := maps.Clone(DefaultPrices)
	maps.Copy(out, overrides)
	return out
}

func Cost(byModel map[string]parse.Usage, prices map[string]config.Price) (usd float64, unpriced []string) {
	for model, u := range byModel {
		p, ok := prices[model]
		if !ok {
			unpriced = append(unpriced, model)
			continue
		}
		usd += (float64(u.Input)*p.Input + float64(u.Output)*p.Output + float64(u.CacheWrite5m)*p.CacheWrite5m +
			float64(u.CacheWrite1h)*p.CacheWrite1h + float64(u.CacheRead)*p.CacheRead) / 1e6
	}
	sort.Strings(unpriced)
	return usd, unpriced
}

func CacheHit(u parse.Usage) float64 {
	den := u.Input + u.CacheRead + u.CacheWrite5m + u.CacheWrite1h
	if den == 0 {
		return 0
	}
	return float64(u.CacheRead) / float64(den)
}

type Row struct {
	S                 *parse.Session
	Cost              float64
	Unpriced          []string
	Usage             parse.Usage
	CacheHit          float64
	Duration          time.Duration
	ToolCount, Errors int
	ModelCost         map[string]float64 // per model, subagents included
	ModelUsage        map[string]parse.Usage
}

func Rows(ss []*parse.Session, prices map[string]config.Price) []Row {
	out := make([]Row, len(ss))
	for i, s := range ss {
		bm := s.ByModel()
		actual := s.ByModelCost()
		var total parse.Usage
		for _, u := range bm {
			total.Add(u)
		}
		// A model with no entry in the price table costs what the harness says it did
		// (OpenCode and pi report actual cost); only models with neither count as unpriced.
		var cost float64
		var unp []string
		mc := map[string]float64{}
		for m, u := range bm {
			c, _ := Cost(map[string]parse.Usage{m: u}, prices)
			if _, ok := prices[m]; !ok {
				if a := actual[m]; a > 0 {
					c = a
				} else {
					unp = append(unp, m)
				}
			}
			mc[m] = c
			cost += c
		}
		sort.Strings(unp)
		tools := s.AllTools()
		errs := 0
		for _, t := range tools {
			if t.IsError {
				errs++
			}
		}
		out[i] = Row{S: s, Cost: cost, Unpriced: unp, Usage: total, CacheHit: CacheHit(total),
			Duration: s.End.Sub(s.Start), ToolCount: len(tools), Errors: errs, ModelCost: mc, ModelUsage: bm}
	}
	return out
}

func Unpriced(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Unpriced...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TopByCost(rows []Row, n int) []*Row {
	out := make([]*Row, len(rows))
	for i := range rows {
		out[i] = &rows[i]
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Cost > out[j].Cost })
	return out[:min(n, len(out))]
}

type Agg struct {
	Key      string
	Sessions int
	Cost     float64
	Usage    parse.Usage
}

func GroupBy(rows []Row, key func(Row) string) []Agg {
	idx := map[string]int{}
	var out []Agg
	for _, r := range rows {
		k := key(r)
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, Agg{Key: k})
		}
		out[i].Sessions++
		out[i].Cost += r.Cost
		out[i].Usage.Add(r.Usage)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// MainModel is the model that cost the most in a session ("" when it made no calls).
func (r Row) MainModel() string {
	best := ""
	for m, c := range r.ModelCost {
		if best == "" || c > r.ModelCost[best] || c == r.ModelCost[best] && m < best {
			best = m
		}
	}
	return best
}

// ByModel splits cost per model, most expensive first; Sessions counts sessions that used it.
func ByModel(rows []Row) []Agg {
	idx := map[string]int{}
	var out []Agg
	for _, r := range rows {
		for m, c := range r.ModelCost {
			i, ok := idx[m]
			if !ok {
				i = len(out)
				idx[m] = i
				out = append(out, Agg{Key: m})
			}
			out[i].Sessions++
			out[i].Cost += c
			out[i].Usage.Add(r.ModelUsage[m])
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Cost > out[j].Cost })
	return out
}

type SkillStat struct {
	Name     string
	Sessions int
	Cost     float64 // whole cost of the sessions that ran it
	Last     string  // date of the latest session that ran it
}

// Skills counts the sessions that ran each skill or slash command, most-run first.
func Skills(rows []Row) []SkillStat {
	idx := map[string]int{}
	var out []SkillStat
	for _, r := range rows {
		for _, k := range slices.Compact(slices.Sorted(slices.Values(r.S.Skills))) {
			i, ok := idx[k]
			if !ok {
				i = len(out)
				idx[k] = i
				out = append(out, SkillStat{Name: k})
			}
			out[i].Sessions++
			out[i].Cost += r.Cost
			out[i].Last = max(out[i].Last, Day(r))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Sessions > out[j].Sessions || out[i].Sessions == out[j].Sessions && out[i].Name < out[j].Name
	})
	return out
}

func Day(r Row) string     { return r.S.Start.Local().Format("2006-01-02") }
func Project(r Row) string { return r.S.Project }

type ToolStat struct {
	Name          string
	Calls, Errors int
	Median        time.Duration
}

func Tools(ss []*parse.Session) []ToolStat {
	durs := map[string][]time.Duration{}
	errs := map[string]int{}
	for _, s := range ss {
		for _, t := range s.AllTools() {
			durs[t.Name] = append(durs[t.Name], t.Duration)
			if t.IsError {
				errs[t.Name]++
			}
		}
	}
	var out []ToolStat
	for name, d := range durs {
		slices.Sort(d)
		out = append(out, ToolStat{Name: name, Calls: len(d), Errors: errs[name], Median: d[len(d)/2]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Calls > out[j].Calls })
	return out
}

type Count struct {
	Key string
	N   int
}

func top(m map[string]int, n int) []Count {
	var out []Count
	for k, v := range m {
		if k != "" {
			out = append(out, Count{k, v})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N > out[j].N || out[i].N == out[j].N && out[i].Key < out[j].Key })
	return out[:min(n, len(out))]
}

// bashKey: program plus subcommand, skipping a leading `cd dir &&`.
func bashKey(cmd string) string {
	f := strings.Fields(cmd)
	if len(f) > 3 && f[0] == "cd" && f[2] == "&&" {
		f = f[3:]
	}
	if len(f) == 0 {
		return ""
	}
	k := filepath.Base(f[0])
	if len(f) > 1 && !strings.HasPrefix(f[1], "-") && len(f[1]) < 20 && !strings.ContainsAny(f[1], `/.'"$=`) {
		k += " " + f[1]
	}
	return k
}

func TopBash(ss []*parse.Session, n int) []Count {
	m := map[string]int{}
	for _, s := range ss {
		for _, t := range s.AllTools() {
			if t.Name == "Bash" {
				m[bashKey(t.Summary)]++
			}
		}
	}
	return top(m, n)
}

func TopFiles(ss []*parse.Session, n int) []Count {
	m := map[string]int{}
	for _, s := range ss {
		for _, t := range s.AllTools() {
			switch t.Name {
			case "Read", "Edit", "MultiEdit", "Write", "NotebookEdit":
				for _, p := range t.Paths {
					m[p]++
				}
			}
		}
	}
	return top(m, n)
}
