package web

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"csviz/internal/config"
	"csviz/internal/model"
	"csviz/internal/store"
)

// Ask sends only its area's fields, names the file in the prompt, and refuses unknown areas.
func TestAsk(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("HOME", dir)
	projects, _ := filepath.Abs("../parse/testdata")
	cfgPath := filepath.Join(dir, "config.toml")
	os.WriteFile(cfgPath, []byte("opencode = \"off\"\npi = \"off\"\nprojects = \""+projects+"\"\n"), 0o644)
	st, err := store.Open(filepath.Join(dir, "csviz.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c, _ := config.Load(cfgPath)
	m := model.New(c, st)
	if err := m.Refresh(); err != nil {
		t.Fatal(err)
	}
	argv, _, err := Ask(m, "cost", "")
	if err != nil || argv[0] != "claude" {
		t.Fatalf("%v %v", argv, err)
	}
	file := filepath.Join(dir, "csviz", "ask-cost.json")
	var got map[string]json.RawMessage
	b, _ := os.ReadFile(file)
	if json.Unmarshal(b, &got); got["byModel"] == nil || got["tools"] != nil || !strings.Contains(argv[1], file) {
		t.Fatalf("cost data %v, prompt %q", got, argv[1])
	}
	if _, _, err := Ask(m, "session", m.Snap().Rows[0].S.ID); err != nil {
		t.Fatal(err)
	}
	// every section's fields exist in /api/stats and have help for the prompt
	rec := httptest.NewRecorder()
	Handler(m).ServeHTTP(rec, httptest.NewRequest("GET", "/api/stats", nil))
	var all map[string]json.RawMessage
	json.Unmarshal(rec.Body.Bytes(), &all)
	for _, a := range AskAreas {
		for _, k := range a.Keys {
			if _, ok := all[k]; !ok || askHelp[k] == "" {
				t.Errorf("%s: field %s missing from /api/stats or askHelp", a.ID, k)
			}
		}
	}
	if _, _, err := Ask(m, "nope", ""); err == nil {
		t.Fatal("unknown area accepted")
	}
}
