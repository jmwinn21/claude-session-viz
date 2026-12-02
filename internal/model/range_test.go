package model

import (
	"testing"
	"time"

	"csviz/internal/parse"
	"csviz/internal/stats"
)

func TestRangeKeepsSessionsBetweenDaysInclusive(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 3, d, 12, 0, 0, 0, time.Local) }
	s := &Snap{Rows: stats.Rows([]*parse.Session{
		{ID: "late", Start: day(20), End: day(20)},
		{ID: "mid", Start: day(10), End: day(10)},
		{ID: "early", Start: day(1), End: day(1)},
	}, nil)}
	r := s.Range("2026-03-10", "2026-03-20")
	if len(r.Rows) != 2 || r.ByID["early"] != nil || r.ByID["mid"] == nil || len(r.ByDay) != 2 {
		t.Fatalf("got %d rows, byDay %v", len(r.Rows), r.ByDay)
	}
	if r := s.Range("", "2026-03-09"); len(r.Rows) != 1 || r.Rows[0].S.ID != "early" {
		t.Fatalf("open from: got %d rows", len(r.Rows))
	}
	if r := s.Range("2026-03-20", "2026-03-10"); len(r.Rows) != 2 {
		t.Fatalf("reversed range: got %d rows, want 2", len(r.Rows))
	}
	if s.Range("", "") != s {
		t.Fatal("no range should return the Snap itself")
	}
}
