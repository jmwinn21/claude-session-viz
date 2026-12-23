package web

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"csviz/internal/config"
	"csviz/internal/harness"
	"csviz/internal/model"
	"csviz/internal/store"
)

// A project set by hand survives the transcript being parsed again, resume still runs in the
// folder the session ran in, and an empty project goes back to that folder.
func TestProjectOverrideSurvivesReimport(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile("../parse/testdata/proj/sess1.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	tr := filepath.Join(dir, "projects", "proj", "sess1.jsonl")
	os.MkdirAll(filepath.Dir(tr), 0o755)
	os.WriteFile(tr, b, 0o644)
	cfgPath := filepath.Join(dir, "config.toml")
	os.WriteFile(cfgPath, []byte("opencode = \"off\"\npi = \"off\"\nprojects = \""+filepath.ToSlash(filepath.Join(dir, "projects"))+"\"\n"), 0o644)
	st, err := store.Open(filepath.Join(dir, "csviz.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c, _ := config.Load(cfgPath)
	m := model.New(c, st)
	m.ConfigPath = cfgPath
	if err := m.Refresh(); err != nil {
		t.Fatal(err)
	}
	r := m.Snap().Rows[0]
	id, ran := r.S.ID, r.S.Project
	post := func(body string) {
		req := httptest.NewRequest("POST", "/api/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		Handler(m).ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	post(`{"project_override":{"session":"` + id + `","project":"/work/right-project"}}`)
	later := time.Now().Add(time.Minute) // the transcript changed, so the import parses it again
	os.Chtimes(tr, later, later)
	if err := m.Refresh(); err != nil {
		t.Fatal(err)
	}
	s := m.Snap().ByID[id].S
	if s.Project != "/work/right-project" || s.Cwd != ran || !strings.Contains(harness.Resume(s), ran) {
		t.Fatalf("project %q, cwd %q, resume %q; ran in %q", s.Project, s.Cwd, harness.Resume(s), ran)
	}
	post(`{"project_override":{"session":"` + id + `","project":""}}`)
	if s := m.Snap().ByID[id].S; s.Project != ran || s.Cwd != "" {
		t.Fatalf("after reset: project %q, cwd %q", s.Project, s.Cwd)
	}
}
