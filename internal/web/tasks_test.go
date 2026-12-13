package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"csviz/internal/config"
	"csviz/internal/model"
	"csviz/internal/store"
	"csviz/internal/task"
)

// Setting a session's type by hand sticks through a rename of that type, goes back to the
// rules when the type is deleted, and a broken list is refused without touching tasks.toml.
func TestTaskEditing(t *testing.T) {
	dir := t.TempDir()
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
	m.ConfigPath = cfgPath
	if err := m.Refresh(); err != nil {
		t.Fatal(err)
	}
	id := m.Snap().Rows[0].S.ID
	h := Handler(m)
	post := func(body string) int {
		r := httptest.NewRequest("POST", "/api/settings", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := post(`{"task_override":{"session":"` + id + `","type":"debug","add_words":[" Zucchini "]}}`); code != 200 {
		t.Fatalf("override: %d", code)
	}
	if r := m.Snap().Tasks[id]; r.Primary != "debug" || !r.ByHand {
		t.Fatalf("after override: %+v", r)
	}
	set, _ := task.Load(model.TasksPath(cfgPath))
	types := set.Types
	for i := range types {
		if types[i].ID == "debug" {
			if !slices.Contains(types[i].Alt, "zucchini") {
				t.Fatalf("word not added: %v", types[i].Alt)
			}
			types[i].ID = "fix"
		}
	}
	js := func(ts []task.Type) string {
		var b strings.Builder
		for i, x := range ts {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"id":"` + x.ID + `","alt":["` + strings.Join(x.Alt, `","`) + `"]}`)
		}
		return "[" + b.String() + "]"
	}
	if code := post(`{"task_types":{"types":` + js(types) + `,"renames":{"debug":"fix"}}}`); code != 200 {
		t.Fatalf("rename: %d", code)
	}
	if r := m.Snap().Tasks[id]; r.Primary != "fix" {
		t.Fatalf("override lost in rename: %+v", r)
	}
	before, _ := os.ReadFile(model.TasksPath(cfgPath))
	if post(`{"task_types":{"types":[{"id":"a"},{"id":"a"}]}}`) != http.StatusBadRequest {
		t.Fatal("duplicate ids saved")
	}
	if after, _ := os.ReadFile(model.TasksPath(cfgPath)); string(after) != string(before) {
		t.Fatal("a refused save changed tasks.toml")
	}
	types = slices.DeleteFunc(types, func(x task.Type) bool { return x.ID == "fix" })
	if code := post(`{"task_types":{"types":` + js(types) + `}}`); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if r := m.Snap().Tasks[id]; r.ByHand {
		t.Fatalf("deleted type still set by hand: %+v", r)
	}
}
