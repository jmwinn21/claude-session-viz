package tui

import (
	"os"
	"path/filepath"
	"testing"
)

// A tasks.toml edit that no longer loads is undone and kept aside; a good one keeps a .bak.
func TestCheckEdit(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tasks.toml")
	prev := []byte("[[type]]\nid = \"a\"\n")
	os.WriteFile(p, []byte("[[type]]\nid = \"a\"\n[[type]]\nid = \"a\"\n"), 0o644) // a duplicate id
	checkEdit(p, prev)
	if b, _ := os.ReadFile(p); string(b) != string(prev) {
		t.Fatal("a broken edit was kept")
	}
	if _, err := os.Stat(p + ".rejected"); err != nil {
		t.Fatal("the broken edit was not kept aside")
	}
	os.WriteFile(p, []byte("[[type]]\nid = \"b\"\n"), 0o644)
	if msg := checkEdit(p, prev); msg != "task types saved" {
		t.Fatal(msg)
	}
	if b, _ := os.ReadFile(p + ".bak"); string(b) != string(prev) {
		t.Fatal("no backup of the previous file")
	}
}
