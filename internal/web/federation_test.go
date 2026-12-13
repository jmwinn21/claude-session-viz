package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"csviz/internal/config"
	"csviz/internal/model"
	"csviz/internal/store"
)

// A machine shares only when its own config opts in; a peer's sessions merge in tagged with its
// machine, and a server never re-exports what it merged (two servers peering each other).
func TestFederation(t *testing.T) {
	projects, _ := filepath.Abs("../parse/testdata")
	open := func(name, conf string) (*model.Model, string) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, "config.toml")
		os.WriteFile(cfgPath, []byte("opencode = \"off\"\npi = \"off\"\n"+conf), 0o644)
		st, err := store.Open(filepath.Join(dir, name+".db"), false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		c, _ := config.Load(cfgPath)
		m := model.New(c, st)
		m.ConfigPath = cfgPath
		if err := m.Refresh(); err != nil {
			t.Fatal(err)
		}
		return m, cfgPath
	}
	a, aCfg := open("a", "projects = \""+projects+"\"\ntoken = \"shared-token\"\n")
	srv := httptest.NewServer(Protect(Handler(a), "shared-token"))
	defer srv.Close()
	b, _ := open("b", "projects = \""+t.TempDir()+"\"\ntoken = \"shared-token\"\nshare = true\npeers = [\""+srv.URL+"\"]\n")
	if s := b.Snap(); len(s.Rows) != 0 || len(s.Warnings) == 0 {
		t.Fatalf("a peer without share = true was read: %d rows, warnings %v", len(s.Rows), s.Warnings)
	}

	config.Set(aCfg, "share", true)
	if err := b.Refresh(); err != nil {
		t.Fatal(err)
	}
	s := b.Snap()
	if len(s.Rows) == 0 || s.Rows[0].S.Machine != model.Hostname() {
		t.Fatalf("peer sessions not merged and tagged: %d rows", len(s.Rows))
	}
	w := httptest.NewRecorder()
	Handler(b).ServeHTTP(w, httptest.NewRequest("GET", "/api/export", nil))
	var ex model.Export
	if json.Unmarshal(w.Body.Bytes(), &ex); w.Code != http.StatusOK || len(ex.Sessions) != 0 {
		t.Fatalf("b re-exported merged sessions: %d %d", w.Code, len(ex.Sessions))
	}
}
