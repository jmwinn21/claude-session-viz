// Package web serves the desktop/browser UI and its JSON API.
package web

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"

	"csviz/internal/config"
	"csviz/internal/diag"
	"csviz/internal/graph"
	"csviz/internal/harness"
	"csviz/internal/model"
	"csviz/internal/parse"
	"csviz/internal/stats"
	"csviz/internal/vault"
)

//go:embed assets
var assets embed.FS

type summary struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Project     string   `json:"project"`
	Harness     string   `json:"harness"` // "claude", "opencode" or "pi"
	Machine     string   `json:"machine"` // "" for this machine, else the peer's short host name
	Start       string   `json:"start"`
	DurationSec float64  `json:"durationSec"`
	Cost        float64  `json:"cost"`
	Tokens      int64    `json:"tokens"`
	CacheHit    float64  `json:"cacheHit"`
	Tools       int      `json:"tools"`
	Errors      int      `json:"errors"`
	Notes       int      `json:"notes"`
	Archived    bool     `json:"archived"`
	Model       string   `json:"model"`  // the model that cost the most
	Skills      []string `json:"skills"` // skills and slash commands it ran
	Task        string   `json:"task"`   // primary task type's label, "" for none
	Tasks       []string `json:"tasks"`  // task type ids a filter matches: primary, others, broader
}

type noteOut struct {
	ID    string `json:"id"` // graph node id; POST it to /api/open
	Title string `json:"title"`
	Vault string `json:"vault"`
	Rel   string `json:"rel"`
	URI   string `json:"uri"`
	Kind  string `json:"kind"`
	Score int    `json:"score"`
}

// sum works with a nil Snap (live sessions before the first import): Notes is then 0.
func sum(s *model.Snap, r *stats.Row) summary {
	notes := 0
	if s != nil {
		notes = len(s.Links[r.S.ID].All())
	}
	label, ids := s.Task(r.S.ID)
	return summary{Task: label, Tasks: ids, ID: r.S.ID, Title: r.S.Title, Project: r.S.Project, Harness: harness.Of(r.S), Machine: r.S.Machine, Start: r.S.Start.Local().Format("2006-01-02 15:04"),
		DurationSec: r.Duration.Seconds(), Cost: r.Cost, Tokens: r.Usage.Total(), CacheHit: r.CacheHit,
		Tools: r.ToolCount, Errors: r.Errors, Notes: notes, Archived: r.S.Archived,
		Model: r.MainModel(), Skills: slices.Compact(slices.Sorted(slices.Values(r.S.Skills)))}
}

func noteID(v *vault.Vault, n *vault.Note) string { return "n:" + v.Name + "/" + n.Rel }

// resume is the shell command that continues a session in its harness, from its project folder.
func resume(r *stats.Row) string { return harness.Resume(r.S) }

// NoSnap lists API paths that answer without the session snapshot, so `csviz json` can skip the import.
var NoSnap = []string{"/api/live", "/api/log"}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// ranged is the Snap cut to ?from= and ?to= (YYYY-MM-DD, inclusive, either may be left out).
// /api/sessions, /api/note, /api/search, /api/stats and /api/graph take them.
func ranged(m *model.Model, w http.ResponseWriter, r *http.Request) (*model.Snap, bool) {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	for _, d := range []string{from, to} {
		if _, err := time.Parse("2006-01-02", d); d != "" && err != nil {
			http.Error(w, "from and to are dates like 2026-01-31", http.StatusBadRequest)
			return nil, false
		}
	}
	return m.Snap().Range(from, to), true
}

func Handler(m *model.Model) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(assets, "assets")
	mux.Handle("GET /", http.FileServerFS(sub))

	mux.HandleFunc("GET /api/sessions", func(w http.ResponseWriter, r *http.Request) {
		s, ok := ranged(m, w, r)
		if !ok {
			return
		}
		out := make([]summary, len(s.Rows))
		for i := range s.Rows {
			out[i] = sum(s, &s.Rows[i])
		}
		writeJSON(w, out)
	})

	// This machine's own sessions, for another csviz server that lists it in `peers`. Off unless
	// config.toml says `share = true` and sets a token, so a machine never shares by accident.
	// Sessions merged in from peers are left out: two servers that peer each other never loop.
	mux.HandleFunc("GET /api/export", func(w http.ResponseWriter, r *http.Request) {
		c, err := config.Load(m.ConfigPath)
		if err != nil || !c.Share || c.Token == "" {
			http.Error(w, "this csviz does not share its sessions (config.toml: share = true and a token)", http.StatusForbidden)
			return
		}
		// ?since=RFC3339: only sessions active since then, plus every id, so a peer that already
		// has the rest downloads a few sessions instead of all of them.
		var since time.Time
		if v := r.URL.Query().Get("since"); v != "" {
			if since, err = time.Parse(time.RFC3339, v); err != nil {
				http.Error(w, "since: want an RFC 3339 time", http.StatusBadRequest)
				return
			}
		}
		s := m.Snap()
		out := model.Export{Machine: model.Hostname(), Sessions: []*parse.Session{}, AsOf: s.At}
		if !since.IsZero() {
			out.IDs = []string{}
		}
		for _, row := range s.Rows {
			if row.S.Machine != "" {
				continue
			}
			if !since.IsZero() {
				out.IDs = append(out.IDs, row.S.ID)
				if row.S.End.Before(since) {
					continue
				}
			}
			out.Sessions = append(out.Sessions, row.S)
		}
		writeJSON(w, out)
	})

	mux.HandleFunc("GET /api/session", func(w http.ResponseWriter, r *http.Request) {
		s := m.Snap()
		id := r.URL.Query().Get("id")
		row, ok := s.ByID[id]
		if !ok {
			http.Error(w, "no such session", http.StatusNotFound)
			return
		}
		notes := []noteOut{}
		for _, mt := range s.Links[id].All() {
			notes = append(notes, noteOut{noteID(mt.Vault, mt.Note), mt.Note.Title, mt.Vault.Name, mt.Note.Rel, mt.Vault.URI(mt.Note), mt.Kind, mt.Score})
		}
		related := []summary{}
		for _, rr := range s.RelatedSessions(id, 8) {
			related = append(related, sum(s, rr))
		}
		tr := s.Tasks[id]
		also := []string{}
		for _, a := range tr.Also {
			also = append(also, s.TaskSet.Label(a))
		}
		task := map[string]any{"primary": tr.Primary, "label": s.TaskSet.Label(tr.Primary), "why": tr.Why, "also": also,
			"byHand": tr.ByHand, "auto": s.TaskSet.Label(tr.Auto), "autoWhy": tr.AutoWhy, "types": s.TaskSet.Types}
		name, args := harness.ResumeArgs(row.S)
		writeJSON(w, map[string]any{"session": row.S, "summary": sum(s, row), "task": task, "notes": notes, "topics": s.Topics(id), "related": related, "resume": resume(row),
			"resumeArgv": append([]string{name}, args...),
			"promptCost": stats.PromptCosts(row.S, s.Prices), "turnCost": stats.TurnCosts(row.S, s.Prices)})
	})

	// One note and every session linked to it, newest first.
	mux.HandleFunc("GET /api/note", func(w http.ResponseWriter, r *http.Request) {
		s, ok := ranged(m, w, r)
		if !ok {
			return
		}
		v, n := s.Note(r.URL.Query().Get("id"))
		if n == nil {
			http.Error(w, "no such note", http.StatusNotFound)
			return
		}
		type linked struct {
			summary
			Kind  string `json:"kind"`
			Score int    `json:"score"`
		}
		out := []linked{}
		for _, id := range s.NoteSessions[n] {
			for _, mt := range s.Links[id].All() {
				if mt.Note == n {
					out = append(out, linked{sum(s, s.ByID[id]), mt.Kind, mt.Score})
					break
				}
			}
		}
		slices.SortFunc(out, func(a, b linked) int { return strings.Compare(b.Start, a.Start) })
		writeJSON(w, map[string]any{"id": noteID(v, n), "title": n.Title, "vault": v.Name, "rel": n.Rel, "uri": v.URI(n),
			"topics": n.Topics(), "aliases": n.Aliases, "sessions": out})
	})

	// Sessions whose title or prompts contain q.
	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		s, ok := ranged(m, w, r)
		if !ok {
			return
		}
		type hit struct {
			summary
			Snippets []string `json:"snippets"`
		}
		out := []hit{}
		for _, h := range s.Search(r.URL.Query().Get("q"), 500) {
			out = append(out, hit{sum(s, h.Row), h.Snippets})
		}
		writeJSON(w, out)
	})

	// Sessions written to in the last 30 minutes, read straight from the transcripts.
	mux.HandleFunc("GET /api/live", func(w http.ResponseWriter, r *http.Request) {
		rows, err := m.Live(30 * time.Minute)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		type liveOut struct {
			summary
			Active     string `json:"active"`
			IdleSec    int    `json:"idleSec"`
			Imported   bool   `json:"imported"`
			Turns      int    `json:"turns"`
			LastPrompt string `json:"lastPrompt"`
			LastTool   string `json:"lastTool"`
		}
		s, out := m.Peek(), []liveOut{}
		for _, lr := range rows {
			o := liveOut{summary: sum(s, &lr.Row), Active: lr.Active.Local().Format("15:04:05"), IdleSec: int(time.Since(lr.Active).Seconds()), Turns: len(lr.S.Turns)}
			o.Imported = s != nil && s.ByID[lr.S.ID] != nil
			if p := lr.S.Prompts; len(p) > 0 {
				o.LastPrompt = p[len(p)-1].Text
			}
			var last time.Time
			for _, t := range lr.S.AllTools() {
				if !t.Start.Before(last) {
					last, o.LastTool = t.Start, t.Name+" "+t.Summary
				}
			}
			out = append(out, o)
		}
		writeJSON(w, out)
	})

	mux.HandleFunc("GET /api/log", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"path": diag.Path(), "lines": diag.Tail(300)})
	})

	mux.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
		s, ok := ranged(m, w, r)
		if !ok {
			return
		}
		top := []summary{}
		for _, rr := range stats.TopByCost(s.Rows, 10) {
			top = append(top, sum(s, rr))
		}
		un := []summary{}
		for _, rr := range s.Unclassified[:min(20, len(s.Unclassified))] {
			un = append(un, sum(s, rr))
		}
		tasks := map[string]any{"types": s.TaskStats, "total": len(s.Rows), "unclassified": len(s.Unclassified), "unclassifiedRows": un, "file": tasksFile(m)}
		writeJSON(w, map[string]any{"tasks": tasks, "byDay": s.ByDay, "byProject": s.ByProject, "byModel": s.ByModel, "skills": s.Skills, "topPrompts": s.TopPrompts, "hours": s.Hours, "flow": s.Flow,
			"repeats": s.Repeats, "allow": s.Allow, "failures": s.Failures, "top": top, "tools": s.Tools,
			"bash": s.Bash, "files": s.Files, "unpriced": s.Unpriced, "sync": s.Sync,
			"weeks": map[string]any{"end": s.WeekEnd.Local().Format("2006-01-02"), "total": s.WeekTotal, "tasks": s.WeekTasks[:min(12, len(s.WeekTasks))], "projects": s.WeekProject[:min(12, len(s.WeekProject))]}, "warnings": s.Warnings, "took": s.Took})
	})

	mux.HandleFunc("GET /api/graph", func(w http.ResponseWriter, r *http.Request) {
		s, ok := ranged(m, w, r)
		if !ok {
			return
		}
		els := graph.Build(s.Rows, s.Links)
		if r.URL.Query().Has("layout") {
			graph.Layout(els)
		}
		writeJSON(w, els)
	})

	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		if err := m.Refresh(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, m.Snap().Sync)
	})

	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		s, err := settings(m)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, s)
	})

	// Body: any of {"theme", "palette", "projects", "vaults"}; each is checked, then written to config.toml.
	mux.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := saveSettings(m, body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s, err := settings(m)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, s)
	})

	// Opens a vault note, named by its graph id, with the viewer from Settings. Only notes in a
	// linked vault, and only JSON bodies (forces a CORS preflight from other sites).
	mux.HandleFunc("POST /api/open", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ ID string }
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		v, n := m.Snap().Note(body.ID)
		if n == nil {
			http.Error(w, "no such note", http.StatusNotFound)
			return
		}
		if err := m.OpenNote(v, n); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, true)
	})
	// Writes one session as a Markdown note into the first vault (csviz/sessions/) and says where.
	mux.HandleFunc("POST /api/session-note", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ ID string }
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		path, err := m.SaveSessionNote(body.ID, "")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{"path": path})
	})
	return logged(mux)
}

type status struct {
	http.ResponseWriter
	code int
}

func (s *status) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }

// logged writes one "api" diagnostic line per API request.
func logged(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !diag.On("api") || !strings.HasPrefix(r.URL.Path, "/api/") {
			h.ServeHTTP(w, r)
			return
		}
		t0, sw := time.Now(), &status{w, 200}
		h.ServeHTTP(sw, r)
		diag.Logf("api", "%s %s %d %s", r.Method, r.URL.RequestURI(), sw.code, time.Since(t0).Round(time.Microsecond))
	})
}

// tasksFile is where task types are read from, "" when csviz runs without a config file.
func tasksFile(m *model.Model) string {
	if m.ConfigPath == "" {
		return ""
	}
	return config.Contract(model.TasksPath(m.ConfigPath))
}
