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
// improvements from (csviz ask AREA): a view ("cost") or one section of it ("cost.prompts",
// the section's feature id from features.go).
type AskArea struct {
	ID   string
	Goal string   // what the suggestions should achieve
	Keys []string // the /api/stats fields it sends; none for session
}

// askHelp says what each /api/stats field means, for the prompt.
var askHelp = map[string]string{
	"byDay":      "byDay: sessions, cost (USD) and token usage per day (cache hits are Usage.CacheRead over all input)",
	"byProject":  "byProject: sessions, cost and token usage per project folder",
	"byModel":    "byModel: sessions, cost and token usage per model",
	"unpriced":   "unpriced: models with no price, counted as $0",
	"hours":      "hours: cost by hour of the week",
	"topPrompts": "topPrompts: the most expensive prompts (a prompt's cost runs until the next prompt, subagents included)",
	"top":        "top: the most expensive sessions",
	"weeks":      "weeks: the last 7 days against the 7 before, in total, per task type and per project",
	"tools":      "tools: calls, failures and median time (ns) per tool",
	"skills":     "skills: skills and slash commands, with how many sessions ran them, their cost and the last run",
	"flow":       "flow: how often one tool follows another (the diagonal is often a retry)",
	"bash":       "bash: the most-run shell commands",
	"files":      "files: the most-touched files",
	"failures":   "failures: failing tool calls grouped by tool and command, with the latest error",
	"allow":      "allow: read-only shell commands run often that the permission allowlist does not allow yet",
	"tasks":      "tasks: task types with sessions and cost, and the newest sessions with no type",
	"repeats":    "repeats: prompts that start the same way, typed 3+ times in 2+ sessions",
}

var AskAreas = []AskArea{
	{"cost", "lower my spend without slowing me down", []string{"byProject", "byModel", "byDay", "topPrompts", "top", "hours", "weeks", "unpriced"}},
	{"cost.day", "explain the expensive days and keep them from recurring", []string{"byDay", "top"}},
	{"cost.cache", "raise my cache hit rate (find the days it dropped and the likely cause: CLAUDE.md, plugin, hook or model changes, long pauses)", []string{"byDay"}},
	{"cost.hours", "spend less in the hours that cost the most, or move that work", []string{"hours"}},
	{"cost.project", "cut the cost of the most expensive projects", []string{"byProject", "top"}},
	{"cost.model", "pick cheaper models or effort levels where they would do", []string{"byModel", "unpriced", "top"}},
	{"cost.prompts", "make prompts like these cheaper: narrower asks, a skill, a subagent, a cheaper model", []string{"topPrompts"}},
	{"cost.top", "make sessions like these cheaper next time", []string{"top", "topPrompts"}},
	{"tools", "cut failed and repeated tool calls and permission prompts", []string{"tools", "skills", "flow", "bash", "files", "failures", "allow"}},
	{"tools.calls", "cut tool failures and slow tools", []string{"tools", "failures"}},
	{"tools.flow", "cut retries and wasted tool round trips", []string{"flow", "tools"}},
	{"tools.skills", "decide which skills and slash commands to keep, fix, merge or drop", []string{"skills"}},
	{"tools.bash", "turn the most-run commands and most-touched files into allowlist rules, scripts, skills or CLAUDE.md notes", []string{"bash", "files", "allow"}},
	{"insights", "turn repeated work into skills, allowlist rules, CLAUDE.md lines and task types", []string{"tasks", "repeats", "allow", "failures", "weeks"}},
	{"insights.trends", "explain what changed against last week and what to do about it", []string{"weeks"}},
	{"insights.tasks", "improve my task types: new types or words for the untyped sessions, types to merge", []string{"tasks"}},
	{"insights.repeats", "turn these repeated prompts into skills or slash commands (draft them)", []string{"repeats"}},
	{"insights.allow", "decide which of these commands are safe to allow, as a ready permissions.allow list", []string{"allow"}},
	{"insights.failures", "stop these tool calls failing: CLAUDE.md lines, hooks, scripts or fixes", []string{"failures"}},
	{"session", "make sessions like this one cheaper and quicker next time", nil},
}

const sessionHelp = "session: the transcript (prompts, turns with token usage, tool calls with errors, subagents); summary: cost, duration, cache hits; promptCost: what each prompt cost; notes and topics: the vault notes it touched or matched."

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
	help := sessionHelp
	if a.Keys != nil {
		var hs []string
		for _, k := range a.Keys {
			hs = append(hs, askHelp[k])
		}
		help = strings.Join(hs, "; ") + "."
	}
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
		a.ID, file, help, a.Goal)
	return []string{"claude", prompt}, dir, nil
}
