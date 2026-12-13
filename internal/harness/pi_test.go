package harness

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writePiTranscript is a made-up pi session: one prompt, one turn with a tool call and its result.
func writePiTranscript(t *testing.T, root string) string {
	t.Helper()
	lines := `{"type":"session","version":3,"id":"p1","timestamp":"2026-12-01T10:00:00.000Z","cwd":"/home/u/shop"}
{"type":"model_change","id":"e1","timestamp":"2026-12-01T10:00:00.000Z","provider":"openrouter","modelId":"kimi-k2.6"}
{"type":"message","id":"m1","timestamp":"2026-12-01T10:00:01.000Z","message":{"role":"user","content":[{"type":"text","text":"build a birdhouse"}],"timestamp":1796119201000}}
{"type":"message","id":"m2","timestamp":"2026-12-01T10:00:02.000Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"},{"type":"toolCall","id":"c1","name":"read","arguments":{"path":"/vault/Plans.md"}}],"provider":"openrouter","model":"kimi-k2.6","usage":{"input":100,"output":50,"cacheRead":1000,"cacheWrite":200,"reasoning":10,"totalTokens":1360,"cost":{"input":0.001,"output":0.002,"cacheRead":0.001,"cacheWrite":0,"total":0.042}},"stopReason":"toolUse","timestamp":1796119202000}}
{"type":"message","id":"m3","timestamp":"2026-12-01T10:00:04.000Z","message":{"role":"toolResult","toolCallId":"c1","toolName":"read","content":[{"type":"text","text":"cut list"}],"isError":false,"timestamp":1796119203500}}
`
	dir := filepath.Join(root, "--home-u-shop--")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "2026-12-01T10-00-00-000Z_p1.jsonl")
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPiTranscript(t *testing.T) {
	dir := t.TempDir()
	writePiTranscript(t, dir)
	src := Pi{Root: dir}
	entries, err := src.Scan()
	if err != nil || len(entries) != 1 {
		t.Fatalf("scan = %v, %v", entries, err)
	}
	s, err := src.Load(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "p1" || s.Harness != "pi" || s.Project != "/home/u/shop" || s.Title != "build a birdhouse" {
		t.Fatalf("session = %+v", s)
	}
	if len(s.Prompts) != 1 || s.Prompts[0].Text != "build a birdhouse" {
		t.Fatalf("prompts = %+v", s.Prompts)
	}
	if len(s.Turns) != 1 {
		t.Fatalf("turns = %+v", s.Turns)
	}
	tr := s.Turns[0]
	if tr.Model != "kimi-k2.6" || tr.Usage.Input != 100 || tr.Usage.Output != 60 || tr.Usage.CacheRead != 1000 || tr.Usage.CacheWrite5m != 200 || tr.Cost != 0.042 {
		t.Fatalf("turn = %+v", tr)
	}
	if len(s.Tools) != 1 {
		t.Fatalf("tools = %+v", s.Tools)
	}
	tc := s.Tools[0]
	if tc.Name != "Read" || tc.IsError || tc.Duration != 1500*time.Millisecond || len(tc.Paths) != 1 || tc.Paths[0] != "/vault/Plans.md" {
		t.Fatalf("tool = %+v", tc)
	}
	if s.Start.UTC().Format("2006-01-02 15:04:05") != "2026-12-01 10:00:01" {
		t.Fatalf("start = %s", s.Start)
	}
}
