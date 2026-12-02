package vault

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadReusesUnchangedNotes(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "A.md"), filepath.Join(dir, "B.md")
	os.WriteFile(a, []byte("#one"), 0o644)
	os.WriteFile(b, []byte("#two"), 0o644)
	v1, err := Load(dir, nil)
	if err != nil || len(v1.Notes) != 2 {
		t.Fatalf("first load: %v %d", err, len(v1.Notes))
	}
	os.WriteFile(b, []byte("#three"), 0o644)
	os.Chtimes(b, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	v2, _ := Load(dir, v1)
	if v2.ByPath(a) != v1.ByPath(a) {
		t.Fatal("unchanged note was parsed again")
	}
	if n := v2.ByPath(b); n == v1.ByPath(b) || n.Tags[0] != "three" {
		t.Fatalf("changed note not re-read: %+v", n)
	}
}
