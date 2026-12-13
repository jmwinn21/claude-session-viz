package harness

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"csviz/internal/config"
	"csviz/internal/parse"
)

func TestSourcesRespectsOffAndOverrides(t *testing.T) {
	dir := t.TempDir()
	piDir := filepath.Join(dir, "pi-sessions")
	os.MkdirAll(piDir, 0o755)

	// an override path that exists is used; "off" leaves the harness out
	srcs := Sources(config.Config{Projects: filepath.Join(dir, "claude"), Pi: piDir, OpenCode: "off"})
	if len(srcs) != 1 || srcs[0].ID() != "pi" || srcs[0].Path() != piDir {
		t.Fatalf("sources = %v", srcs)
	}

	// a path that does not exist means the harness is not there
	if srcs := Sources(config.Config{Projects: "", Pi: filepath.Join(dir, "gone"), OpenCode: "off"}); len(srcs) != 0 {
		t.Fatalf("sources = %v", srcs)
	}
}

func TestResumePerHarness(t *testing.T) {
	for harnessID, want := range map[string]string{
		"claude":   " && claude --resume s1",
		"opencode": " && opencode --session s1",
		"pi":       " && pi --session s1",
	} {
		got := Resume(&parse.Session{ID: "s1", Project: "/home/u/shop", Harness: harnessID})
		if !hasSuffix(got, want) {
			t.Errorf("%s: Resume = %q, want it to end %q", harnessID, got, want)
		}
	}
	name, args := ResumeArgs(&parse.Session{ID: "s1", Harness: "pi"})
	if name != "pi" || len(args) != 2 || args[0] != "--session" || args[1] != "s1" {
		t.Errorf("ResumeArgs = %s %v", name, args)
	}
}

func hasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

func TestFileSourceFingerprintFollowsFiles(t *testing.T) {
	dir := t.TempDir()
	writePiTranscript(t, dir)
	src := Pi{Root: dir}
	e1, err := src.Scan()
	if err != nil || len(e1) != 1 {
		t.Fatalf("scan = %v %v", e1, err)
	}
	if e2, _ := src.Scan(); e2[0].Fingerprint != e1[0].Fingerprint {
		t.Fatal("fingerprint changed without the file changing")
	}
	time.Sleep(time.Millisecond) // some filesystems have coarse mtime
	f, _ := os.OpenFile(e1[0].Path, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("\n")
	f.Close()
	if e3, _ := src.Scan(); e3[0].Fingerprint == e1[0].Fingerprint {
		t.Fatal("fingerprint did not change with the file")
	}
	if r, _ := src.Recent(time.Hour); len(r) != 1 {
		t.Fatalf("recent = %d, want 1", len(r))
	}
}
