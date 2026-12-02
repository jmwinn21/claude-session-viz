package model

import (
	"strings"
	"testing"

	"csviz/internal/parse"
	"csviz/internal/stats"
)

func TestSearchFindsPromptsIgnoringCase(t *testing.T) {
	s := &Snap{Rows: stats.Rows([]*parse.Session{
		{ID: "a", Title: "Plan the garden", Prompts: []parse.Prompt{{Text: "Where should the TOMATO beds go this spring?"}}},
		{ID: "b", Title: "Fix the shed", Prompts: []parse.Prompt{{Text: "the door sticks"}}},
	}, nil)}
	h := s.Search("tomato", 10)
	if len(h) != 1 || h[0].Row.S.ID != "a" || len(h[0].Snippets) != 1 || !strings.Contains(h[0].Snippets[0], "TOMATO beds") {
		t.Fatalf("got %+v", h)
	}
	if h := s.Search("shed", 10); len(h) != 1 || h[0].Row.S.ID != "b" || len(h[0].Snippets) != 0 {
		t.Fatalf("title match: got %+v", h)
	}
}
