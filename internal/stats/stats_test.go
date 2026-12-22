package stats

import (
	"testing"
	"time"

	"csviz/internal/config"
	"csviz/internal/parse"
)

// Cost per model and per skill must add up per session, with a skill run twice counted once.
func TestByModelAndSkills(t *testing.T) {
	prices := map[string]config.Price{"a": {Output: 1}, "b": {Output: 2}}
	day := time.Date(2026, 11, 3, 12, 0, 0, 0, time.Local)
	ss := []*parse.Session{
		{Start: day, Skills: []string{"x", "x"}, Turns: []parse.Turn{
			{Model: "a", Usage: parse.Usage{Output: 1e6}}, {Model: "b", Usage: parse.Usage{Output: 1e6}}}},
		{Start: day.AddDate(0, 0, 1), Skills: []string{"x"}, Turns: []parse.Turn{{Model: "a", Usage: parse.Usage{Output: 3e6}}}},
	}
	rows := Rows(ss, prices)
	if m := rows[0].MainModel(); m != "b" {
		t.Errorf("main model %q, want b", m)
	}
	bm := ByModel(rows)
	if len(bm) != 2 || bm[0].Key != "a" || bm[0].Cost != 4 || bm[0].Sessions != 2 || bm[1].Cost != 2 || bm[0].Usage.Output != 4e6 {
		t.Errorf("by model %+v", bm)
	}
	sk := Skills(rows)
	if len(sk) != 1 || sk[0].Sessions != 2 || sk[0].Cost != 6 || sk[0].Last != "2026-11-04" {
		t.Errorf("skills %+v", sk)
	}
}

// A prompt owns every turn up to the next prompt, subagent turns included.
func TestPromptCosts(t *testing.T) {
	prices := map[string]config.Price{"a": {Output: 1}}
	t0 := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	s := &parse.Session{
		Prompts:   []parse.Prompt{{Time: at(0)}, {Time: at(10)}},
		Turns:     []parse.Turn{{Model: "a", Time: at(1), Usage: parse.Usage{Output: 1e6}}, {Model: "a", Time: at(11), Usage: parse.Usage{Output: 2e6}}},
		Subagents: []*parse.Session{{Turns: []parse.Turn{{Model: "a", Time: at(5), Usage: parse.Usage{Output: 4e6}}}}},
	}
	if c := PromptCosts(s, prices); len(c) != 2 || c[0] != 5 || c[1] != 2 {
		t.Fatalf("got %v, want [5 2]", c)
	}
}

// A model missing from the price table costs what the harness reported (OpenCode, pi); with
// neither price nor reported cost it is unpriced.
func TestHarnessReportedCost(t *testing.T) {
	prices := map[string]config.Price{"a": {Output: 1}}
	ss := []*parse.Session{{Turns: []parse.Turn{
		{Model: "a", Usage: parse.Usage{Output: 1e6}},             // priced: $1
		{Model: "b", Usage: parse.Usage{Output: 1e6}, Cost: 0.25}, // unpriced, reported: $0.25
		{Model: "c", Usage: parse.Usage{Output: 1e6}},             // unpriced, nothing reported
	}}}
	rows := Rows(ss, prices)
	if rows[0].Cost != 1.25 {
		t.Errorf("cost = %v, want 1.25", rows[0].Cost)
	}
	if len(rows[0].Unpriced) != 1 || rows[0].Unpriced[0] != "c" {
		t.Errorf("unpriced = %v, want [c]", rows[0].Unpriced)
	}
	if rows[0].MainModel() != "a" {
		t.Errorf("main model = %q, want a", rows[0].MainModel())
	}
}

// Skill candidates need 3 prompts with the same opening in 2 sessions; failures group by command.
func TestRepeatsAndFailures(t *testing.T) {
	p := func(s string) parse.Prompt { return parse.Prompt{Text: s} }
	ss := []*parse.Session{
		{ID: "1", Prompts: []parse.Prompt{p("Review the diff for bugs please"), p("review the diff for bugs, file 2")},
			Tools: []parse.ToolCall{{Name: "Bash", Summary: "go test ./...", IsError: true, Error: "FAIL x"}}},
		{ID: "2", Prompts: []parse.Prompt{p("REVIEW the diff for bugs now"), p("one off thing here")},
			Tools: []parse.ToolCall{{Name: "Bash", Summary: "go test ./a", IsError: true}, {Name: "Bash", Summary: "go test ./b"}}},
	}
	rows := Rows(ss, nil)
	if r := RepeatedPrompts(rows, 10); len(r) != 1 || r[0].N != 3 || r[0].Sessions != 2 {
		t.Errorf("repeats %+v", r)
	}
	if f := Failures(ss, 10); len(f) != 1 || f[0].Key != "go test" || f[0].N != 2 || f[0].Sessions != 2 {
		t.Errorf("failures %+v", f)
	}
}

// Weekly splits at 7 days before the end day, drops older sessions and ranks by cost change.
func TestWeekly(t *testing.T) {
	end := time.Date(2026, 11, 14, 12, 0, 0, 0, time.Local)
	r := func(p string, daysAgo int, cost float64) Row {
		return Row{S: &parse.Session{Project: p, Start: end.AddDate(0, 0, -daysAgo)}, Cost: cost}
	}
	got := Weekly([]Row{r("a", 0, 1), r("a", 6, 1), r("a", 8, 5), r("b", 1, 9), r("c", 20, 100)}, end, Project)
	if len(got) != 2 || got[0].Key != "b" || got[0].Cost != 9 || got[1].Sessions != 2 || got[1].PrevCost != 5 {
		t.Fatalf("%+v", got)
	}
}
