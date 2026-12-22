package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"csviz/internal/model"
)

// AskArea is a part of csviz whose data a new Claude Code session can read and suggest
// improvements from (csviz ask AREA).
type AskArea struct {
	ID   string   `json:"id"`
	Goal string   `json:"goal"` // what the suggestions should achieve
	Keys []string `json:"-"`    // the /api/stats fields it sends; none for session
	Help string   `json:"-"`    // what those fields mean
}

var AskAreas = []AskArea{
	{"cost", "lower my spend without slowing me down",
		[]string{"byProject", "byModel", "byDay", "topPrompts", "top", "hours", "weeks", "unpriced"},
		"byProject/byModel/byDay: sessions, cost (USD) and token usage per group; topPrompts: the most expensive prompts (cost runs until the next prompt); top: the most expensive sessions; hours: cost by hour of the week; weeks: the last 7 days against the 7 before."},
	{"tools", "cut failed and repeated tool calls and permission prompts",
		[]string{"tools", "skills", "flow", "bash", "files", "failures", "allow"},
		"tools: calls, failures and median time per tool; skills: skills and slash commands with sessions and cost; flow: which tool follows which (the diagonal is often a retry); bash/files: most-run commands and most-touched files; failures: failing calls grouped by command with the latest error; allow: read-only commands not yet in the permission allowlist."},
	{"insights", "turn repeated work into skills, allowlist rules, CLAUDE.md lines and task types",
		[]string{"tasks", "repeats", "allow", "failures", "weeks"},
		"tasks: task types with sessions and cost, and the newest untyped sessions; repeats: prompts typed 3+ times in 2+ sessions; allow: read-only commands not yet allowed; failures: failing tool calls; weeks: the last 7 days against the 7 before."},
	{"session", "make sessions like this one cheaper and quicker next time", nil,
		"session: the transcript (prompts, turns with token usage, tool calls with errors, subagents); summary: cost, duration, cache hits; promptCost: what each prompt cost; notes and topics: the vault notes it touched or matched."},
}

// Ask writes one area's data to a file and returns the command that starts Claude Code on it,
// with the folder to run it in. id is the session for "session", else ignored.
func Ask(m *model.Model, area, id string) (argv []string, dir string, err error) {
	i := slices.IndexFunc(AskAreas, func(a AskArea) bool { return a.ID == area })
	if i < 0 {
		ids := []string{}
		for _, a := range AskAreas {
			ids = append(ids, a.ID)
		}
		return nil, "", fmt.Errorf("ask: unknown area %q, want one of %s", area, strings.Join(ids, ", "))
	}
	a := AskAreas[i]
	path := "/api/stats"
	if a.ID == "session" {
		if id == "" {
			return nil, "", fmt.Errorf("ask session needs a session id")
		}
		path = "/api/session?id=" + url.QueryEscape(id)
		if r, ok := m.Snap().ByID[id]; ok {
			if fi, err := os.Stat(r.S.Project); err == nil && fi.IsDir() {
				dir = r.S.Project
			}
		}
	}
	rec := httptest.NewRecorder()
	Handler(m).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code != http.StatusOK {
		return nil, "", fmt.Errorf("%s: %s", path, strings.TrimSpace(rec.Body.String()))
	}
	data := rec.Body.Bytes()
	if a.Keys != nil {
		var all map[string]json.RawMessage
		if err := json.Unmarshal(data, &all); err != nil {
			return nil, "", err
		}
		pick := map[string]json.RawMessage{}
		for _, k := range a.Keys {
			pick[k] = all[k]
		}
		if data, err = json.MarshalIndent(pick, "", " "); err != nil {
			return nil, "", err
		}
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	file := filepath.Join(cache, "csviz", "ask-"+a.ID+".json")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		return nil, "", err
	}
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	prompt := fmt.Sprintf(`csviz, the viewer for my coding-agent sessions, wrote my %s data to %s (JSON). %s

Read it, then suggest the 3 to 5 changes most likely to %s. Make each one concrete (a CLAUDE.md line, a skill, a permission rule, a hook, a model or effort choice, a habit) and give the numbers from the data that support it and what it should change. Ask me before you edit any file.`,
		a.ID, file, a.Help, a.Goal)
	return []string{"claude", prompt}, dir, nil
}
