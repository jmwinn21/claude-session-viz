package model

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"csviz/internal/parse"
	"csviz/internal/stats"
)

// Digest is a Markdown note of the sessions that started in [from, to): totals, cost per project,
// each session, the vault notes they touched as [[wikilinks]] and the most expensive prompts.
// Written to the vault, it puts Claude Code work into Obsidian's own graph and search.
func (s *Snap) Digest(from, to time.Time) string {
	var rows []stats.Row
	for _, r := range s.Rows {
		if !r.S.Start.Before(from) && r.S.Start.Before(to) {
			rows = append(rows, r)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].S.Start.Before(rows[j].S.Start) })
	var b strings.Builder
	day := func(t time.Time) string { return t.Local().Format("2006-01-02") }
	last := to.Add(-time.Nanosecond)
	fmt.Fprintf(&b, "---\ntags: [csviz]\nfrom: %s\nto: %s\n---\n\n", day(from), day(last))
	cost, dur := 0.0, time.Duration(0)
	for _, r := range rows {
		cost, dur = cost+r.Cost, dur+r.Duration
	}
	pn, pc, before := 0, 0.0, from.Add(-to.Sub(from))
	for _, r := range s.Rows {
		if !r.S.Start.Before(before) && r.S.Start.Before(from) {
			pn, pc = pn+1, pc+r.Cost
		}
	}
	fmt.Fprintf(&b, "# Claude Code, %s to %s\n\n%d sessions, $%.2f, %dh %02dm. The %s before: %d sessions, $%.2f (%+.2f).\n", day(from), day(last), len(rows), cost, int(dur.Hours()), int(dur.Minutes())%60,
		plural(int(to.Sub(from).Hours()/24+0.5), "day"), pn, pc, cost-pc)
	if len(rows) == 0 {
		return b.String()
	}

	b.WriteString("\n## Projects\n\n| Project | Sessions | Cost |\n|---|---:|---:|\n")
	projs := stats.GroupBy(rows, stats.Project)
	sort.Slice(projs, func(i, j int) bool { return projs[i].Cost > projs[j].Cost })
	for _, p := range projs {
		fmt.Fprintf(&b, "| %s | %d | $%.2f |\n", filepath.Base(p.Key), p.Sessions, p.Cost)
	}

	b.WriteString("\n## Sessions\n\n")
	notes := map[string]int{}
	for _, r := range rows {
		fmt.Fprintf(&b, "- %s **%s** (%s, %s, $%.2f)", r.S.Start.Local().Format("Mon 01-02 15:04"), mdEscape(r.S.Title),
			filepath.Base(r.S.Project), strings.TrimPrefix(r.MainModel(), "claude-"), r.Cost)
		var touched []string
		for _, m := range s.Links[r.S.ID].Touched {
			link := "[[" + strings.TrimSuffix(m.Note.Rel, filepath.Ext(m.Note.Rel)) + "]]"
			touched = append(touched, link)
			notes[link]++
		}
		if len(touched) > 0 {
			b.WriteString(": " + strings.Join(slices.Compact(touched), ", "))
		}
		b.WriteString("\n")
	}

	if len(notes) > 0 {
		b.WriteString("\n## Notes touched\n\n")
		keys := make([]string, 0, len(notes))
		for k := range notes {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			return notes[keys[i]] > notes[keys[j]] || notes[keys[i]] == notes[keys[j]] && keys[i] < keys[j]
		})
		for _, k := range keys {
			fmt.Fprintf(&b, "- %s (%d)\n", k, notes[k])
		}
	}

	if top := stats.TopPrompts(rows, s.Prices, 5); len(top) > 0 {
		b.WriteString("\n## Most expensive prompts\n\n")
		for _, p := range top {
			fmt.Fprintf(&b, "- $%.2f, %s: %s\n", p.Cost, mdEscape(p.Title), mdEscape(parse.Truncate(strings.Join(strings.Fields(p.Text), " "), 140)))
		}
	}
	return b.String()
}

// mdEscape keeps titles and prompts from opening wikilinks, tags or tables in the note.
func mdEscape(s string) string {
	return strings.NewReplacer("[[", `\[\[`, "|", `\|`, "#", `\#`, "\n", " ").Replace(s)
}

// SessionNote is one session as a Markdown note: what it cost, its task type, each prompt with
// its cost, and the vault notes it touched or matched as [[wikilinks]]. name is a file name
// ("2026-11-02 Plan the garden.md"); ok is false for an unknown id.
func (s *Snap) SessionNote(id string) (name, text string, ok bool) {
	r, ok := s.ByID[id]
	if !ok {
		return "", "", false
	}
	x := r.S
	var b strings.Builder
	task := ""
	if s.TaskSet != nil {
		task = s.TaskSet.Label(s.Tasks[id].Primary)
	}
	fmt.Fprintf(&b, "---\ntags: [csviz, csviz/session]\nsession: %q\nproject: %q\nstart: %s\ncost: %.2f\nmodel: %q\n", x.ID, x.Project, x.Start.Local().Format("2006-01-02T15:04"), r.Cost, r.MainModel())
	if task != "" {
		fmt.Fprintf(&b, "task: %q\n", task)
	}
	fmt.Fprintf(&b, "---\n\n# %s\n\n%s, %s, %dh %02dm, $%.2f, %d prompts, %d tool calls (%d failed).\n",
		mdEscape(x.Title), filepath.Base(x.Project), x.Start.Local().Format("Mon 2006-01-02 15:04"),
		int(r.Duration.Hours()), int(r.Duration.Minutes())%60, r.Cost, len(x.Prompts), r.ToolCount, r.Errors)
	var touched, matched []string
	for _, m := range s.Links[id].All() {
		l := "[[" + strings.TrimSuffix(m.Note.Rel, filepath.Ext(m.Note.Rel)) + "]]"
		if m.Kind == "related" {
			matched = append(matched, l)
		} else {
			touched = append(touched, l)
		}
	}
	if len(touched) > 0 {
		b.WriteString("\nTouched: " + strings.Join(slices.Compact(touched), ", ") + "\n")
	}
	if len(matched) > 0 {
		b.WriteString("\nTopic matches: " + strings.Join(slices.Compact(matched), ", ") + "\n")
	}
	if len(x.Prompts) > 0 {
		b.WriteString("\n## Prompts\n\n")
		costs := stats.PromptCosts(x, s.Prices)
		for i, p := range x.Prompts {
			c := ""
			if i < len(costs) {
				c = fmt.Sprintf(" ($%.2f)", costs[i])
			}
			fmt.Fprintf(&b, "%d. %s%s: %s\n", i+1, p.Time.Local().Format("15:04"), c, mdEscape(parse.Truncate(strings.Join(strings.Fields(p.Text), " "), 500)))
		}
	}
	title := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|#^[]`, r) || r < ' ' {
			return ' '
		}
		return r
	}, x.Title)
	title = strings.Join(strings.Fields(parse.Truncate(title, 80)), " ")
	return x.Start.Local().Format("2006-01-02") + " " + cmp.Or(title, x.ID) + ".md", b.String(), true
}

// SaveSessionNote writes SessionNote to out (a file, or a folder for its own name), by default
// <first vault>/csviz/sessions/. A second save of the same session replaces the note.
func (m *Model) SaveSessionNote(id, out string) (string, error) {
	name, text, ok := m.Snap().SessionNote(id)
	if !ok {
		return "", fmt.Errorf("no such session")
	}
	m.cmu.RLock()
	vaults := m.cfg.Vaults
	m.cmu.RUnlock()
	switch {
	case out == "" && len(vaults) == 0:
		return "", fmt.Errorf("no vault linked: add one in Settings or with csviz vault add PATH")
	case out == "":
		out = filepath.Join(vaults[0], "csviz", "sessions", name)
	default:
		if fi, err := os.Stat(out); err == nil && fi.IsDir() {
			out = filepath.Join(out, name)
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	return out, os.WriteFile(out, []byte(text), 0o644)
}

func plural(n int, w string) string {
	if n == 1 {
		return w
	}
	return fmt.Sprintf("%d %ss", n, w)
}
