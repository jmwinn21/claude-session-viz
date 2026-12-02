package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"csviz/internal/config"
	"csviz/internal/model"
	"csviz/internal/store"
)

func TestSaveSettings(t *testing.T) {
	dir := t.TempDir()
	cfgPath, vault, gone := filepath.Join(dir, "config.toml"), filepath.Join(dir, "vault"), filepath.Join(dir, "gone")
	os.Mkdir(vault, 0o755)
	os.WriteFile(cfgPath, []byte(`projects = "`+dir+`"`+"\nvaults = [\""+gone+"\"]\n"), 0o644)
	st, err := store.Open(filepath.Join(dir, "csviz.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c, _ := config.Load(cfgPath)
	m := model.New(c, st)
	m.ConfigPath = cfgPath
	h := Handler(m)
	post := func(body string) int {
		r := httptest.NewRequest("POST", "/api/settings", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, bad := range []string{`{"theme":"pink"}`, `{"vaults":["` + dir + `/nope"]}`, `{"colour":"x"}`, `{"hide":["cost.nope"]}`} {
		if post(bad) != http.StatusBadRequest {
			t.Fatalf("%s accepted", bad)
		}
	}
	// a vault already listed but missing on this machine is kept; a new one must exist
	if code := post(`{"theme":"dark","palette":"omatic","font":"Inter Display","hide":["cost.hours","cost.hours"],"ignore_skills":[" /daily-brief",""],"vaults":["` + gone + `","` + vault + `"]}`); code != 200 {
		t.Fatalf("save: %d", code)
	}
	c, _ = config.Load(cfgPath)
	if c.Theme != "dark" || c.Palette != "omatic" || c.Font != "Inter Display" || len(c.IgnoreSkills) != 1 || c.IgnoreSkills[0] != "daily-brief" || len(c.Vaults) != 2 || c.Vaults[1] != vault || len(c.Hide) != 1 {
		t.Fatalf("config = %+v", c)
	}
	if post(`{"font":"x\"; } body { color: red"}`) != http.StatusBadRequest {
		t.Fatal("a font name with CSS in it was saved")
	}
	m.Pinned = true
	if post(`{"vaults":[]}`) != http.StatusBadRequest {
		t.Fatal("pinned vaults changed")
	}
}
