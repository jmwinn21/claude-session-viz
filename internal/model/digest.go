package model

import (
	"fmt"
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
	fmt.Fprintf(&b, "# Claude Code, %s to %s\n\n%d sessions, $%.2f, %dh %02dm.\n", day(from), day(last), len(rows), cost, int(dur.Hours()), int(dur.Minutes())%60)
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
