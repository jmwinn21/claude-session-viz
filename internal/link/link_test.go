package link

import (
	"path/filepath"
	"slices"
	"testing"

	"csviz/internal/parse"
	"csviz/internal/vault"
)

func TestTouchedAndRelated(t *testing.T) {
	root, _ := filepath.Abs("testdata/vault")
	v, err := vault.Load(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := v.ByPath(filepath.Join(root, "Garden.md"))
	if p == nil || !slices.Equal(p.Links, []string{"Tomato", "Missing note"}) ||
		!slices.Contains(p.Tags, "outdoors") || !slices.Contains(p.Tags, "gardening") ||
		!slices.Equal(p.Aliases, []string{"Vegetable patch"}) {
		t.Fatalf("Garden note = %+v", p)
	}
	if v.Resolve("tomato") == nil || v.Resolve("Missing note") != nil {
		t.Fatal("wikilink resolution wrong")
	}
	if got := v.ByPath(filepath.Join(root, "Lists/Shopping.md")); got == nil || got.Folder != "Lists" || !slices.Equal(got.Tags, []string{"shopping"}) {
		t.Fatalf("Shopping note = %+v", got)
	}

	s := &parse.Session{
		Title:   "Plan the vegetable patch: Tomato and Basil",
		Prompts: []parse.Prompt{{Text: "watering the tomato"}},
		Tools:   []parse.ToolCall{{Name: "Read", Paths: []string{filepath.Join(root, "Garden.md")}}},
	}
	l := NewIndex([]*vault.Vault{v}).ForSession(s)
	if len(l.Touched) != 1 || l.Touched[0].Note != p || l.Touched[0].Kind != "read" {
		t.Fatalf("touched = %+v", l.Touched)
	}
	var rel []string
	for _, m := range l.Related {
		rel = append(rel, m.Note.Title)
	}
	slices.Sort(rel)
	if !slices.Equal(rel, []string{"Basil", "Tomato"}) { // Garden excluded: already touched
		t.Fatalf("related = %v", rel)
	}
}
