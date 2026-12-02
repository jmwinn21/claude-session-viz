package parse

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	s, err := Load("testdata/proj/sess1.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "sess1" || s.Title != "Plan the garden" || s.Project != "/home/u/code/garden" {
		t.Fatalf("id/title/project = %q %q %q", s.ID, s.Title, s.Project)
	}
	if len(s.Turns) != 2 {
		t.Fatalf("turns = %d, want 2 (msg_1 deduped)", len(s.Turns))
	}
	opus := s.ByModel()["claude-opus-5-5"]
	if opus != (Usage{Input: 11, Output: 7, CacheWrite1h: 100, CacheRead: 1000}) {
		t.Fatalf("opus usage = %+v", opus)
	}
	if s.ByModel()["claude-haiku-5-5"].Input != 7 {
		t.Fatal("subagent usage missing")
	}
	if len(s.Tools) != 2 || s.Tools[0].Duration != 2*time.Second || s.Tools[0].IsError || !s.Tools[1].IsError {
		t.Fatalf("tools = %+v", s.Tools)
	}
	home, _ := os.UserHomeDir()
	if !slices.Contains(s.Tools[1].Paths, filepath.Join(home, "vault/Tomato.md")) {
		t.Fatalf("bash paths = %v", s.Tools[1].Paths)
	}
	if s.Skipped != 1 || len(s.Prompts) != 1 || len(s.Subagents) != 1 || len(s.AllTools()) != 2 {
		t.Fatalf("skipped=%d prompts=%d subagents=%d", s.Skipped, len(s.Prompts), len(s.Subagents))
	}
}

func TestSkills(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	os.WriteFile(p, []byte(`{"type":"user","timestamp":"2026-11-20T10:00:00.000Z","message":{"role":"user","content":"<command-name>/daily-brief</command-name>\n<command-args></command-args>"}}
{"type":"assistant","timestamp":"2026-11-20T10:00:01.000Z","message":{"id":"m","model":"x","content":[{"type":"tool_use","id":"t","name":"Skill","input":{"skill":"tools:weather"}}]}}
`), 0o644)
	s, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Skills, []string{"daily-brief", "tools:weather"}) || !s.UsesSkill("/daily-brief") || !s.UsesSkill("weather") || s.UsesSkill("brief") {
		t.Fatalf("skills = %v", s.Skills)
	}
}
