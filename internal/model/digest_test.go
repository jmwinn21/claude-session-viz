package model

import (
	"strings"
	"testing"
	"time"

	"csviz/internal/parse"
	"csviz/internal/stats"
)

// Only sessions inside the range are listed, and titles can't inject links, tags or table cells.
func TestDigestRange(t *testing.T) {
	d := time.Date(2026, 11, 2, 10, 0, 0, 0, time.Local)
	s := &Snap{Rows: stats.Rows([]*parse.Session{
		{ID: "a", Title: "Plan the [[garden]] | #beds", Project: "/x/garden", Start: d, End: d.Add(time.Hour)},
		{ID: "b", Title: "Too late", Project: "/x/shed", Start: d.AddDate(0, 0, 8)},
		{ID: "c", Title: "Week before", Project: "/x/shed", Start: d.AddDate(0, 0, -5)},
	}, nil)}
	out := s.Digest(d.AddDate(0, 0, -1), d.AddDate(0, 0, 6))
	if !strings.Contains(out, "The 7 days before: 1 sessions") || strings.Contains(out, "**Week before**") || !strings.Contains(out, "1 sessions") || strings.Contains(out, "Too late") || !strings.Contains(out, "| garden | 1 |") {
		t.Fatalf("digest:\n%s", out)
	}
	if strings.Contains(out, "[[garden]]") || strings.Contains(out, " #beds") {
		t.Fatalf("title not escaped:\n%s", out)
	}
}

// A session note lists its prompts, escapes them, and gets a file name with no path characters.
func TestSessionNote(t *testing.T) {
	d := time.Date(2026, 11, 2, 10, 0, 0, 0, time.Local)
	rows := stats.Rows([]*parse.Session{{ID: "a", Title: "Fix a/b: [[x]]", Project: "/x/garden", Start: d, End: d.Add(time.Hour),
		Prompts: []parse.Prompt{{Time: d, Text: "move the #beds | now"}}}}, nil)
	s := &Snap{Rows: rows, ByID: map[string]*stats.Row{"a": &rows[0]}}
	name, text, ok := s.SessionNote("a")
	if !ok || name != "2026-11-02 Fix a b x.md" {
		t.Fatalf("name %q", name)
	}
	if !strings.Contains(text, `1. 10:00 ($0.00): move the \#beds \| now`) || strings.Contains(text, "[[x]]") {
		t.Fatalf("note:\n%s", text)
	}
	if _, _, ok := s.SessionNote("nope"); ok {
		t.Fatal("unknown id gave a note")
	}
}
