package stats

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"csviz/internal/config"
	"csviz/internal/parse"
)

// allTurns returns the turns of a session and its subagents.
func allTurns(s *parse.Session) []parse.Turn {
	out := append([]parse.Turn(nil), s.Turns...)
	for _, sub := range s.Subagents {
		out = append(out, allTurns(sub)...)
	}
	return out
}

func turnCost(t parse.Turn, prices map[string]config.Price) float64 {
	if _, ok := prices[t.Model]; !ok && t.Cost > 0 {
		return t.Cost // unpriced model: what the harness reported (see Rows)
	}
	c, _ := Cost(map[string]parse.Usage{t.Model: t.Usage}, prices)
	return c
}

// PromptCosts gives each prompt the cost of every turn (subagents included) from it to the next prompt.
func PromptCosts(s *parse.Session, prices map[string]config.Price) []float64 {
	out := make([]float64, len(s.Prompts))
	if len(out) == 0 {
		return out
	}
	for _, t := range allTurns(s) {
		i := sort.Search(len(s.Prompts), func(i int) bool { return s.Prompts[i].Time.After(t.Time) }) - 1
		out[max(i, 0)] += turnCost(t, prices)
	}
	return out
}

// TurnCosts is the cost of each main-session turn, for a cost-so-far line.
func TurnCosts(s *parse.Session, prices map[string]config.Price) []float64 {
	out := make([]float64, len(s.Turns))
	for i, t := range s.Turns {
		out[i] = turnCost(t, prices)
	}
	return out
}

type PromptCost struct {
	Session, Title, Time, Text string
	Cost                       float64
}

// TopPrompts lists the n most expensive prompts across all sessions.
func TopPrompts(rows []Row, prices map[string]config.Price, n int) []PromptCost {
	var out []PromptCost
	for _, r := range rows {
		for i, c := range PromptCosts(r.S, prices) {
			p := r.S.Prompts[i]
			out = append(out, PromptCost{r.S.ID, r.S.Title, p.Time.Local().Format("2006-01-02 15:04"), parse.Truncate(p.Text, 300), c})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Cost > out[j].Cost })
	return out[:min(n, len(out))]
}

// Hours is cost and turns per weekday (0 = Sunday) and local hour, from each turn's time.
type Hours struct {
	Cost  [7][24]float64
	Turns [7][24]int
}

func HourOfWeek(rows []Row, prices map[string]config.Price) Hours {
	var h Hours
	for _, r := range rows {
		for _, t := range allTurns(r.S) {
			lt := t.Time.Local()
			h.Cost[lt.Weekday()][lt.Hour()] += turnCost(t, prices)
			h.Turns[lt.Weekday()][lt.Hour()]++
		}
	}
	return h
}

type Flow struct {
	From, To string
	N        int
}

// ToolFlow counts which tool follows which within a session or subagent, most common first.
func ToolFlow(ss []*parse.Session, n int) []Flow {
	m := map[[2]string]int{}
	var walk func(*parse.Session)
	walk = func(s *parse.Session) {
		ts := slices.Clone(s.Tools)
		sort.SliceStable(ts, func(i, j int) bool { return ts[i].Start.Before(ts[j].Start) })
		for i := 1; i < len(ts); i++ {
			m[[2]string{ts[i-1].Name, ts[i].Name}]++
		}
		for _, sub := range s.Subagents {
			walk(sub)
		}
	}
	for _, s := range ss {
		walk(s)
	}
	var out []Flow
	for k, v := range m {
		out = append(out, Flow{k[0], k[1], v})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].N > out[j].N || out[i].N == out[j].N && out[i].From+out[i].To < out[j].From+out[j].To
	})
	return out[:min(n, len(out))]
}

type Repeat struct {
	Key      string   // the shared opening words
	Examples []string // up to three prompts as typed
	N        int
	Sessions int
}

var wordRe = regexp.MustCompile(`[a-z][a-z']+`)

// RepeatedPrompts groups prompts that open with the same five words (ignoring case, numbers,
// paths and punctuation) and were typed at least 3 times in at least 2 sessions: skill candidates.
// ponytail: opening words only, not similarity; catches routines, misses reworded ones.
func RepeatedPrompts(rows []Row, n int) []Repeat {
	type acc struct {
		ex  []string
		n   int
		ses map[string]bool
	}
	m := map[string]*acc{}
	for _, r := range rows {
		for _, p := range r.S.Prompts {
			// Claude Code writes these itself: compaction summaries and interruptions
			if strings.HasPrefix(p.Text, "[Request interrupted") || strings.HasPrefix(p.Text, "This session is being continued") {
				continue
			}
			w := wordRe.FindAllString(strings.ToLower(p.Text), 5)
			if len(w) < 3 {
				continue
			}
			k := strings.Join(w, " ")
			a := m[k]
			if a == nil {
				a = &acc{ses: map[string]bool{}}
				m[k] = a
			}
			a.n++
			a.ses[r.S.ID] = true
			if len(a.ex) < 3 {
				a.ex = append(a.ex, parse.Truncate(p.Text, 200))
			}
		}
	}
	var out []Repeat
	for k, a := range m {
		if a.n >= 3 && len(a.ses) >= 2 {
			out = append(out, Repeat{k, a.ex, a.n, len(a.ses)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N > out[j].N || out[i].N == out[j].N && out[i].Key < out[j].Key })
	return out[:min(n, len(out))]
}

// readOnly are programs and subcommands that only read, so allowing them without a prompt is safe.
var readOnly = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "wc": true, "grep": true, "rg": true, "find": true, "fd": true,
	"tree": true, "pwd": true, "which": true, "file": true, "stat": true, "du": true, "df": true, "diff": true, "jq": true,
	"git status": true, "git log": true, "git diff": true, "git show": true, "git branch": true, "git blame": true,
	"go vet": true, "go test": true, "go build": true, "go list": true, "go doc": true, "make test": true,
	"npm test": true, "cargo test": true, "cargo check": true, "pytest": true, "gh pr": true, "gh issue": true,
}

type Allow struct {
	Rule string // a Claude Code permission rule, e.g. Bash(git status:*)
	N    int
}

// AllowSuggestions lists read-only shell commands you run often that ~/.claude/settings.json does
// not allow yet, as permission rules to paste into "permissions.allow".
func AllowSuggestions(ss []*parse.Session, n int) []Allow {
	have := map[string]bool{}
	if home, err := os.UserHomeDir(); err == nil {
		var cfg struct {
			Permissions struct{ Allow []string } `json:"permissions"`
		}
		if b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); err == nil && json.Unmarshal(b, &cfg) == nil {
			for _, a := range cfg.Permissions.Allow {
				have[a] = true
			}
		}
	}
	var out []Allow
	for _, c := range TopBash(ss, 200) {
		rule := "Bash(" + c.Key + ":*)"
		if c.N >= 3 && readOnly[c.Key] && !have[rule] {
			out = append(out, Allow{rule, c.N})
		}
	}
	return out[:min(n, len(out))]
}

type Failure struct {
	Tool, Key string // Key: the shell command (program and subcommand) or the tool name
	N         int
	Sessions  int
	Last      string // time of the latest failure
	Error     string // the latest error line
}

// Failures groups failed tool calls by tool and command, most frequent first.
func Failures(ss []*parse.Session, n int) []Failure {
	type acc struct {
		Failure
		ses  map[string]bool
		last time.Time
	}
	m := map[string]*acc{}
	for _, s := range ss {
		for _, t := range s.AllTools() {
			if !t.IsError {
				continue
			}
			key := t.Name
			if t.Name == "Bash" {
				key = bashKey(t.Summary)
			}
			a := m[t.Name+"\x00"+key]
			if a == nil {
				a = &acc{Failure: Failure{Tool: t.Name, Key: key}, ses: map[string]bool{}}
				m[t.Name+"\x00"+key] = a
			}
			a.N++
			a.ses[s.ID] = true
			if !t.Start.Before(a.last) {
				a.last, a.Error = t.Start, t.Error
			}
		}
	}
	var out []Failure
	for _, a := range m {
		a.Sessions, a.Last = len(a.ses), a.last.Local().Format("2006-01-02 15:04")
		out = append(out, a.Failure)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N > out[j].N || out[i].N == out[j].N && out[i].Key < out[j].Key })
	return out[:min(n, len(out))]
}
