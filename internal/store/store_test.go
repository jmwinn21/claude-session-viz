package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"csviz/internal/harness"
)

func copyFixture(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile("../parse/testdata/proj/sess1.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(root, "proj", "sess1.jsonl")
	os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestSyncArchivesDeletedTranscripts(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "projects")
	f := copyFixture(t, root)
	st, err := Open(filepath.Join(dir, "csviz.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if r, _ := st.Sync(harness.Claude{Root: root}); r.Parsed != 1 {
		t.Fatalf("first sync parsed %d", r.Parsed)
	}
	if r, _ := st.Sync(harness.Claude{Root: root}); r.Unchanged != 1 || r.Parsed != 0 {
		t.Fatalf("second sync = %+v", r)
	}
	os.Remove(f)
	if r, _ := st.Sync(harness.Claude{Root: root}); r.Archived != 1 {
		t.Fatalf("after delete = %+v", r)
	}
	ss, _ := st.Sessions()
	if len(ss) != 1 || !ss[0].Archived || ss[0].Title != "Plan the garden" {
		t.Fatalf("sessions after delete = %+v", ss)
	}
	copyFixture(t, root)
	os.Chtimes(f, time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	if r, _ := st.Sync(harness.Claude{Root: root}); r.Parsed != 1 {
		t.Fatalf("after restore = %+v", r)
	}
	if ss, _ = st.Sessions(); ss[0].Archived {
		t.Fatal("restored session still archived")
	}
}

func TestOpenRefusesOtherSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "csviz.db")
	st, _ := Open(path, false)
	st.db.Exec("PRAGMA user_version = 99")
	st.Close()
	if _, err := Open(path, false); err == nil {
		t.Fatal("expected schema error without --reset-store")
	}
	st, err := Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
}

// The desktop app, the TUI and the herdr mod are separate processes sharing one archive.
func TestConcurrentSyncsShareOneArchive(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "projects")
	copyFixture(t, root)
	db := filepath.Join(dir, "csviz.db")
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() {
			st, err := Open(db, false)
			if err == nil {
				_, err = st.Sync(harness.Claude{Root: root})
				st.Close()
			}
			errs <- err
		}()
	}
	for i := 0; i < 4; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}
