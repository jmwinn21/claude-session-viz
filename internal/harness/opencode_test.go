package harness

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// fixture times: 2026-12-01T10:00:00Z + seconds, as milliseconds
const t0 = int64(1796119200000)

// writeOpenCodeDB is a made-up OpenCode store: one session with a prompt, a turn, a failed tool
// call, and one subagent session.
func writeOpenCodeDB(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, project_id TEXT, parent_id TEXT, directory TEXT, title TEXT, time_created INTEGER, time_updated INTEGER);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, data TEXT);
		CREATE TABLE session_part (message_id TEXT, session_id TEXT, ordinal INTEGER, type TEXT, call_id TEXT, time_created INTEGER, time_updated INTEGER, data TEXT)`); err != nil {
		t.Fatal(err)
	}
	q := func(f string, a ...int64) string {
		anyA := make([]any, len(a))
		for i, v := range a {
			anyA[i] = t0 + v
		}
		return fmt.Sprintf(f, anyA...)
	}
	stmts := []string{
		q(`INSERT INTO session_v2 VALUES ('s1', 'p1', NULL, '/home/u/shop', 'Birdhouse plans', %d, %d)`, 1000, 9000),
		q(`INSERT INTO session_v2 VALUES ('s2', 'p1', 's1', '/home/u/shop', 'Birdhouse research', %d, %d)`, 2000, 5000),
		q(`INSERT INTO session_message VALUES ('m1', 's1', 'user', 1, %d, '{"text":"build a birdhouse","time":{"created":%d}}')`, 1001, 1001),
		q(`INSERT INTO session_message VALUES ('m2', 's1', 'assistant', 2, %d, '{"model":{"providerID":"openrouter","id":"deepseek/deepseek-v4"},"tokens":{"input":100,"output":50,"reasoning":10,"cache":{"read":1000,"write":200}},"cost":0.031,"time":{"created":%d,"completed":%d}}')`, 1002, 1002, 1003),
		q(`INSERT INTO session_message VALUES ('m3', 's1', 'system', 3, %d, '{"text":"tools renamed"}')`, 1004),
		q(`INSERT INTO session_part VALUES ('m2', 's1', 0, 'tool', 'c9', %d, %d, '{"type":"tool","name":"shell","state":{"status":"error","input":{"command":"ls /vault"},"content":[{"type":"text","text":"boom"}]},"time":{"created":%d,"ran":%d,"completed":%d}}')`, 1002, 1005, 1002, 1003, 1703),
		q(`INSERT INTO session_message VALUES ('m4', 's2', 'assistant', 1, %d, '{"model":{"providerID":"openrouter","id":"deepseek/deepseek-v4"},"tokens":{"input":5,"output":2,"reasoning":0,"cache":{"read":0,"write":0}},"cost":0.001,"time":{"created":%d,"completed":%d}}')`, 2001, 2001, 2002),
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	return path
}

func TestOpenCodeStore(t *testing.T) {
	dir := t.TempDir()
	src := &OpenCode{DB: writeOpenCodeDB(t, dir)}
	defer src.Close()

	entries, err := src.Scan()
	if err != nil || len(entries) != 2 {
		t.Fatalf("scan = %v, %v", entries, err)
	}
	again, _ := src.Scan()
	fp := map[string]string{}
	for _, e := range again {
		fp[e.Path] = e.Fingerprint
	}
	var main Entry
	for _, e := range entries {
		if fp[e.Path] != e.Fingerprint {
			t.Fatal("fingerprint changed between scans")
		}
		if e.Path == "opencode://s1" {
			main = e
		}
	}
	if main.Path == "" {
		t.Fatal("s1 not scanned")
	}
	if main.Mod.UnixMilli() != t0+9000 {
		t.Fatalf("mod = %d", main.Mod.UnixMilli())
	}

	s, err := src.Load(main)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "s1" || s.Harness != "opencode" || s.Project != "/home/u/shop" || s.Title != "Birdhouse plans" {
		t.Fatalf("session = %+v", s)
	}
	if len(s.Prompts) != 1 || s.Prompts[0].Text != "build a birdhouse" {
		t.Fatalf("prompts = %+v", s.Prompts)
	}
	if len(s.Turns) != 1 {
		t.Fatalf("turns = %+v", s.Turns)
	}
	tr := s.Turns[0]
	if tr.Model != "deepseek/deepseek-v4" || tr.Usage.Input != 100 || tr.Usage.Output != 60 || tr.Usage.CacheRead != 1000 || tr.Usage.CacheWrite5m != 200 || tr.Cost != 0.031 {
		t.Fatalf("turn = %+v", tr)
	}
	if len(s.Tools) != 1 {
		t.Fatalf("tools = %+v", s.Tools)
	}
	tc := s.Tools[0]
	if tc.Name != "Bash" || !tc.IsError || tc.Error != "boom" || tc.Duration != 700*time.Millisecond {
		t.Fatalf("tool = %+v", tc)
	}
	if len(s.Subagents) != 1 || s.Subagents[0].ID != "s2" || s.Subagents[0].Harness != "opencode" || len(s.Subagents[0].Turns) != 1 {
		t.Fatalf("subagents = %+v", s.Subagents)
	}

	if r, _ := src.Recent(time.Hour); len(r) != 0 { // fixture times are in 2026-12-01 UTC; cut off far past
		t.Fatalf("recent(hour) = %d", len(r))
	}
	if r, _ := src.Recent(365 * 24 * time.Hour); len(r) != 2 {
		t.Fatalf("recent(year) = %d, want 2", len(r))
	}
}
