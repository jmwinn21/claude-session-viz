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
	}, nil)}
	out := s.Digest(d.AddDate(0, 0, -1), d.AddDate(0, 0, 6))
	if !strings.Contains(out, "1 sessions") || strings.Contains(out, "Too late") || !strings.Contains(out, "| garden | 1 |") {
		t.Fatalf("digest:\n%s", out)
	}
	if strings.Contains(out, "[[garden]]") || strings.Contains(out, " #beds") {
		t.Fatalf("title not escaped:\n%s", out)
	}
}
