// Package model builds the immutable snapshot both front ends render.
package model

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"csviz/internal/config"
	"csviz/internal/diag"
	"csviz/internal/harness"
	"csviz/internal/link"
	"csviz/internal/osopen"
	"csviz/internal/parse"
	"csviz/internal/stats"
	"csviz/internal/store"
	"csviz/internal/task"
	"csviz/internal/vault"
)

type Snap struct {
	Vaults           []*vault.Vault
	Rows             []stats.Row // newest first
	ByID             map[string]*stats.Row
	Links            map[string]link.Links
	NoteSessions     map[*vault.Note][]string
	Tools            []stats.ToolStat
	Bash, Files      []stats.Count
	ByDay, ByProject []stats.Agg
	ByModel          []stats.Agg
	Skills           []stats.SkillStat
	TopPrompts       []stats.PromptCost
	Hours            stats.Hours
	Flow             []stats.Flow
	Repeats          []stats.Repeat
	Allow            []stats.Allow
	Failures         []stats.Failure
	TaskSet          *task.Set              // tasks.toml, or the defaults
	Tasks            map[string]task.Result // per session id; shared by every Range
	TaskStats        []task.Stat
	Unclassified     []*stats.Row // sessions with no task type, newest first
	// Week over week: the 7 days up to the newest session's day (WeekEnd) against the 7 before,
	// in total, per task type and per project.
	WeekEnd                time.Time
	WeekTotal              stats.Trend
	WeekTasks, WeekProject []stats.Trend
	Prices                 map[string]config.Price
	Hide                   []string // features Settings hides (internal/web/features.go)
	Unpriced               []string
	Sync                   store.SyncResult
	Warnings               []string
	Took                   time.Duration
	At                     time.Time // when the Refresh that built it started: every session written before is in

	searchOnce sync.Once
	lower      [][]string // per row: lower-cased title, then prompts; built on the first Search

	rmu   sync.Mutex
	rkey  string // the last Range, and its Snap
	rsnap *Snap
}

type Model struct {
	cfg config.Config
	// ConfigPath, when set, is re-read on every Refresh so vaults added with `csviz vault add`
	// show up in running apps without a restart.
	ConfigPath string
	Pinned     bool // --vault or --projects given: keep them for this run instead of re-reading the config
	store      *store.Store
	prices     map[string]config.Price
	snap       atomic.Pointer[Snap]
	ready      chan struct{}           // closed once the first Snap exists
	mu         sync.Mutex              // one Refresh at a time
	cmu        sync.RWMutex            // guards cfg, which Live reads while a Refresh runs
	vaults     map[string]*vault.Vault // last load per vault path, so unchanged notes are reused
	lmu        sync.Mutex
	live       map[string]liveEntry  // transcript path -> last parse, for Live
	peers      map[string]*peerCache // peer URL -> its sessions so far; Refresh holds mu
}

// peerCache is what one peer sent so far, so the next Refresh asks only for what changed.
type peerCache struct {
	asOf time.Time
	byID map[string]*parse.Session
}

func New(cfg config.Config, st *store.Store) *Model {
	return &Model{cfg: cfg, store: st, prices: stats.Prices(cfg.Pricing), ready: make(chan struct{})}
}

// Snap waits for the first Refresh, so a window can open while sessions import.
func (m *Model) Snap() *Snap { <-m.ready; return m.snap.Load() }

// Peek returns the current Snap without waiting; nil before the first Refresh.
func (m *Model) Peek() *Snap { return m.snap.Load() }

// Refresh imports changed transcripts, re-indexes vaults and swaps in a new Snap.
func (m *Model) Refresh() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t0 := time.Now()
	if c, err := config.Load(m.ConfigPath); err == nil && m.ConfigPath != "" {
		m.cmu.Lock()
		m.cfg.IgnoreSkills, m.cfg.Hide = c.IgnoreSkills, c.Hide
		m.cfg.OpenCode, m.cfg.Pi = c.OpenCode, c.Pi
		m.cfg.Peers, m.cfg.Token = c.Peers, c.Token
		m.cfg.ProjectOverrides = c.ProjectOverrides
		if !m.Pinned {
			m.cfg.Vaults, m.cfg.Projects = c.Vaults, c.Projects
		}
		m.cmu.Unlock()
		diag.Set(c.Debug)
	}
	m.cmu.RLock()
	srcs := harness.Sources(m.cfg)
	m.cmu.RUnlock()
	var res store.SyncResult
	active := map[string]bool{}
	for _, src := range srcs {
		active[src.ID()] = true
		r, err := m.store.Sync(src)
		if err != nil {
			harness.Close(srcs)
			return err
		}
		res.Parsed, res.Unchanged, res.Archived = res.Parsed+r.Parsed, res.Unchanged+r.Unchanged, res.Archived+r.Archived
		for _, e := range r.Errors {
			res.Errors = append(res.Errors, src.ID()+": "+e)
		}
		diag.Logf("import", "%s: %d parsed, %d unchanged, %d archived, %d errors", src.ID(), r.Parsed, r.Unchanged, r.Archived, len(r.Errors))
		for _, e := range r.Errors {
			diag.Logf("import", "error: %s", e)
		}
	}
	harness.Close(srcs)
	diag.Logf("import", "import ran in %s", time.Since(t0).Round(time.Millisecond))
	ss, err := m.store.Sessions()
	if err != nil {
		return err
	}
	n := len(ss)
	ss = slices.DeleteFunc(ss, func(x *parse.Session) bool {
		// a harness that is off or gone hides its sessions without archiving them
		if !active[harness.Of(x)] {
			return true
		}
		return slices.ContainsFunc(m.cfg.IgnoreSkills, x.UsesSkill)
	})
	diag.Logf("import", "%d sessions, %d hidden by skills or harnesses %v", n, n-len(ss), m.cfg.IgnoreSkills)
	s := &Snap{At: t0, Sync: res, ByID: map[string]*stats.Row{}, Links: map[string]link.Links{}, NoteSessions: map[*vault.Note][]string{}}
	for _, e := range res.Errors {
		s.Warnings = append(s.Warnings, "skipped "+e)
	}
	// Peers: another csviz server's sessions merge in, tagged with its machine name. They are
	// not archived: an unreachable peer drops out of views until it answers again.
	m.cmu.RLock()
	peers, token, skip := slices.Clone(m.cfg.Peers), m.cfg.Token, slices.Clone(m.cfg.IgnoreSkills)
	m.cmu.RUnlock()
	seen := map[string]bool{}
	for _, x := range ss {
		seen[x.ID] = true
	}
	for _, p := range peers {
		ex, err := m.syncPeer(p, token)
		if err != nil {
			s.Warnings = append(s.Warnings, fmt.Sprintf("peer %s: %v", p, err))
			diag.Logf("import", "peer %s: %v", p, err)
			continue
		}
		n := 0
		for _, x := range ex.Sessions {
			if seen[x.ID] || slices.ContainsFunc(skip, x.UsesSkill) {
				continue // a session both machines have (synced folders) shows once
			}
			seen[x.ID] = true
			x.Machine = cmp.Or(ex.Machine, p)
			ss = append(ss, x)
			n++
		}
		diag.Logf("import", "peer %s (%s): %d sessions", p, ex.Machine, n)
	}
	if len(peers) > 0 {
		sort.Slice(ss, func(i, j int) bool { return ss[i].Start.After(ss[j].Start) })
	}
	m.cmu.RLock()
	ss = SetProjects(ss, m.cfg.ProjectOverrides)
	m.cmu.RUnlock()
	loaded := map[string]*vault.Vault{}
	for _, p := range m.cfg.Vaults {
		tv := time.Now()
		prev := m.vaults[p]
		if prev == nil { // first load in this process: start from the notes an earlier one stored
			if prev, err = m.store.Vault(p); err != nil {
				s.Warnings = append(s.Warnings, fmt.Sprintf("vault %s: stored notes unreadable, parsing all: %v", p, err))
				prev = nil
			}
		}
		v, err := vault.Load(p, prev)
		if err != nil {
			s.Warnings = append(s.Warnings, fmt.Sprintf("vault %s skipped: %v", p, err))
			continue
		}
		if err := m.store.SaveVault(v, prev); err != nil {
			s.Warnings = append(s.Warnings, fmt.Sprintf("vault %s: notes not stored: %v", p, err))
		}
		if diag.On("vault") {
			had := map[*vault.Note]bool{}
			if prev != nil {
				for _, n := range prev.Notes {
					had[n] = true
				}
			}
			reused := 0
			for _, n := range v.Notes {
				if had[n] {
					reused++
				}
			}
			diag.Logf("vault", "%s: %d notes, %d reused, %d parsed in %s", p, len(v.Notes), reused, len(v.Notes)-reused, time.Since(tv).Round(time.Millisecond))
		}
		s.Vaults, loaded[p] = append(s.Vaults, v), v
	}
	m.vaults = loaded
	s.Rows, s.Prices, s.Hide = stats.Rows(ss, m.prices), m.prices, slices.Clone(m.cfg.Hide)
	s.TaskSet = task.Default()
	if m.ConfigPath != "" {
		if s.TaskSet, err = task.Load(TasksPath(m.ConfigPath)); err != nil {
			s.Warnings = append(s.Warnings, err.Error()+" (using the default task types)")
		}
	}
	s.classify()
	// links come from the archive's cache when neither the session nor any vault note changed
	cached, err := m.store.Links()
	if err != nil {
		s.Warnings = append(s.Warnings, "cached links unreadable, making them again: "+err.Error())
	}
	vk, fresh := vaultsKey(s.Vaults), map[string]store.CachedLinks{}
	var ix *link.Index // built only when a session needs new links
	for i := range s.Rows {
		r := &s.Rows[i]
		key := sessionKey(r.S, vk)
		l, ok := link.Links{}, false
		if c, hit := cached[r.S.ID]; hit && c.Key == key {
			l, ok = decodeLinks(c.Data, s.Vaults)
		}
		if !ok {
			if ix == nil {
				ix = link.NewIndex(s.Vaults)
			}
			l = ix.ForSession(r.S)
			fresh[r.S.ID] = store.CachedLinks{Key: key, Data: encodeLinks(l)}
		}
		s.ByID[r.S.ID], s.Links[r.S.ID] = r, l
		if diag.On("links") {
			var rel []string
			for _, mt := range l.Related {
				rel = append(rel, fmt.Sprintf("%s (%d)", mt.Note.Title, mt.Score))
			}
			diag.Logf("links", "%s %q: %d touched, related %v", r.S.ID, r.S.Title, len(l.Touched), rel)
		}
		for _, mt := range l.All() {
			s.NoteSessions[mt.Note] = append(s.NoteSessions[mt.Note], r.S.ID)
		}
	}
	if err := m.store.SaveLinks(fresh); err != nil {
		s.Warnings = append(s.Warnings, "links not cached: "+err.Error())
	}
	diag.Logf("links", "%d sessions linked, %d from the cache", len(s.Rows), len(s.Rows)-len(fresh))
	s.aggregate()
	s.Took = time.Since(t0)
	diag.Logf("import", "load finished in %s", s.Took.Round(time.Millisecond))
	if m.snap.Swap(s) == nil {
		close(m.ready)
	}
	return nil
}

// SetProjects gives each session in ov the project set there by hand. It copies the session
// rather than change it, so the archive's, a peer's or Live's parse keep the recorded folder
// (in Cwd, for resuming) and a removed override takes effect on the next Refresh.
func SetProjects(ss []*parse.Session, ov map[string]string) []*parse.Session {
	for i, x := range ss {
		if p, ok := ov[x.ID]; ok && p != "" && p != x.Project {
			c := *x
			c.Cwd, c.Project = x.Dir(), p
			ss[i] = &c
		}
	}
	return ss
}

// SetProject saves one session's project in config.toml ("" = back to the recorded folder).
// The next Refresh applies it.
func SetProject(configPath, id, project string) error {
	if configPath == "" || id == "" {
		return fmt.Errorf("no config file or session to save a project for")
	}
	c, err := config.Load(configPath)
	if err != nil {
		return err
	}
	ov := map[string]string{}
	for k, p := range c.ProjectOverrides {
		ov[k] = config.Contract(p)
	}
	if p := strings.TrimSpace(project); p == "" {
		delete(ov, id)
	} else {
		ov[id] = config.Contract(config.Expand(p))
	}
	return config.Set(configPath, "project_overrides", ov)
}

// TasksPath is tasks.toml beside config.toml.
func TasksPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "tasks.toml")
}

// Export is what /api/export serves to peers: this machine's name and its own sessions.
type Export struct {
	Machine  string           `json:"machine"`
	Sessions []*parse.Session `json:"sessions"`
	// With ?since=: every session id it has (Sessions holds only those active since then), and
	// AsOf, the time to send as since next time.
	IDs  []string  `json:"ids,omitempty"`
	AsOf time.Time `json:"as_of"`
}

// Hostname is this machine's short, lower-case name ("homelab"), the tag peers show.
func Hostname() string {
	h, _ := os.Hostname()
	return strings.ToLower(strings.SplitN(h, ".", 2)[0])
}

// syncPeer brings this process's copy of a peer's sessions up to date: after the first
// export it asks only for sessions active since the last one, and drops those the peer no
// longer lists. A peer too old for ?since= sends everything each time, as before.
func (m *Model) syncPeer(base, token string) (Export, error) {
	if m.peers == nil {
		m.peers = map[string]*peerCache{}
	}
	pc := m.peers[base]
	var since time.Time
	if pc != nil {
		since = pc.asOf.Add(-time.Minute)
	}
	ex, err := fetchPeer(base, token, since)
	if err != nil {
		return ex, err
	}
	if pc == nil || ex.IDs == nil { // first fetch, or an old peer: this is the whole set
		pc = &peerCache{byID: map[string]*parse.Session{}}
	}
	for _, x := range ex.Sessions {
		pc.byID[x.ID] = x
	}
	if ex.IDs != nil {
		keep := make(map[string]bool, len(ex.IDs))
		for _, id := range ex.IDs {
			keep[id] = true
			if pc.byID[id] == nil && !since.IsZero() { // new to us but older than since: start over
				delete(m.peers, base)
				return m.syncPeer(base, token)
			}
		}
		maps.DeleteFunc(pc.byID, func(id string, _ *parse.Session) bool { return !keep[id] })
	}
	pc.asOf = ex.AsOf
	m.peers[base] = pc
	diag.Logf("import", "peer %s: %d sessions sent, %d held", base, len(ex.Sessions), len(pc.byID))
	ex.Sessions = slices.Collect(maps.Values(pc.byID))
	return ex, nil
}

// fetchPeer reads another csviz server's sessions from its /api/export: all of them, or with
// since set only those active since then (plus every id it has, so deletions show).
func fetchPeer(base, token string, since time.Time) (Export, error) {
	var ex Export
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	u := strings.TrimSuffix(base, "/") + "/api/export"
	if !since.IsZero() {
		u += "?since=" + url.QueryEscape(since.UTC().Format(time.RFC3339))
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return ex, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ex, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ex, fmt.Errorf("%s (is share = true in its config.toml, with the same token?)", resp.Status)
	}
	return ex, json.NewDecoder(resp.Body).Decode(&ex)
}

// classify gives every session its task type. Cheap (a few phrase lookups per session), so it
// runs on every Refresh instead of being cached.
func (s *Snap) classify() {
	s.Tasks = make(map[string]task.Result, len(s.Rows))
	for _, r := range s.Rows {
		s.Tasks[r.S.ID] = s.TaskSet.Classify(r.S)
	}
}

// Task is a session's primary task label ("" for none) and every type a task filter matches.
func (s *Snap) Task(id string) (string, []string) {
	if s == nil || s.TaskSet == nil {
		return "", nil
	}
	r := s.Tasks[id]
	if r.Primary == "" {
		return "", nil
	}
	return s.TaskSet.Label(r.Primary), s.TaskSet.Ids(r)
}

// aggregate fills the rollups (cost, tools, insights) from s.Rows.
func (s *Snap) aggregate() {
	ss := make([]*parse.Session, len(s.Rows))
	for i := range s.Rows {
		ss[i] = s.Rows[i].S
	}
	s.Tools, s.Bash, s.Files = stats.Tools(ss), stats.TopBash(ss, 15), stats.TopFiles(ss, 15)
	s.ByDay, s.ByProject = stats.GroupBy(s.Rows, stats.Day), stats.GroupBy(s.Rows, stats.Project)
	s.ByModel, s.Skills = stats.ByModel(s.Rows), stats.Skills(s.Rows)
	s.TopPrompts, s.Hours, s.Flow = stats.TopPrompts(s.Rows, s.Prices, 30), stats.HourOfWeek(s.Rows, s.Prices), stats.ToolFlow(ss, 40)
	s.Repeats, s.Allow, s.Failures = stats.RepeatedPrompts(s.Rows, 20), stats.AllowSuggestions(ss, 20), stats.Failures(ss, 30)
	s.Unpriced = stats.Unpriced(s.Rows)
	if s.TaskSet != nil {
		ids, cost := make([]string, len(s.Rows)), map[string]float64{}
		s.Unclassified = nil
		for i := range s.Rows {
			r := &s.Rows[i]
			ids[i], cost[r.S.ID] = r.S.ID, r.Cost
			if s.Tasks[r.S.ID].Primary == "" {
				s.Unclassified = append(s.Unclassified, r)
			}
		}
		s.TaskStats = s.TaskSet.Stats(ids, func(id string) float64 { return cost[id] }, s.Tasks)
	}
	s.WeekEnd, s.WeekTotal, s.WeekTasks, s.WeekProject = time.Time{}, stats.Trend{}, nil, nil
	if len(s.Rows) > 0 {
		s.WeekEnd = s.Rows[0].S.Start
		if t := stats.Weekly(s.Rows, s.WeekEnd, func(stats.Row) string { return "" }); len(t) > 0 {
			s.WeekTotal = t[0]
		}
		s.WeekProject = stats.Weekly(s.Rows, s.WeekEnd, func(r stats.Row) string { return filepath.Base(r.S.Project) })
		if s.TaskSet != nil {
			s.WeekTasks = stats.Weekly(s.Rows, s.WeekEnd, func(r stats.Row) string {
				return cmp.Or(s.TaskSet.Label(s.Tasks[r.S.ID].Primary), "untyped")
			})
		}
	}
}

// Range returns the Snap cut to sessions started from `from` to `to`, both "2006-01-02" local days
// and inclusive; an empty bound is open. With both empty it returns s. The last cut is kept.
// ponytail: a one-entry cache, fine while one person switches ranges; key by range if front ends race.
func (s *Snap) Range(from, to string) *Snap {
	if from == "" && to == "" {
		return s
	}
	if from != "" && to != "" && from > to { // a reversed range means the days between them
		from, to = to, from
	}
	key := from + ".." + to
	s.rmu.Lock()
	defer s.rmu.Unlock()
	if s.rkey == key {
		return s.rsnap
	}
	r := &Snap{Vaults: s.Vaults, Prices: s.Prices, Hide: s.Hide, Sync: s.Sync, Warnings: s.Warnings, Took: s.Took, TaskSet: s.TaskSet, Tasks: s.Tasks,
		ByID: map[string]*stats.Row{}, Links: map[string]link.Links{}, NoteSessions: map[*vault.Note][]string{}}
	for _, row := range s.Rows {
		if d := stats.Day(row); (from == "" || d >= from) && (to == "" || d <= to) {
			r.Rows = append(r.Rows, row)
		}
	}
	for i := range r.Rows {
		id := r.Rows[i].S.ID
		r.ByID[id], r.Links[id] = &r.Rows[i], s.Links[id]
		for _, mt := range s.Links[id].All() {
			r.NoteSessions[mt.Note] = append(r.NoteSessions[mt.Note], id)
		}
	}
	r.aggregate()
	s.rkey, s.rsnap = key, r
	return r
}

// RelatedSessions ranks other sessions by how many linked notes they share with id.
// Shows reports whether Settings shows a feature, e.g. "cost.hours".
func (s *Snap) Shows(id string) bool { return !slices.Contains(s.Hide, id) }

func (s *Snap) RelatedSessions(id string, n int) []*stats.Row {
	count := map[string]int{}
	for _, mt := range s.Links[id].All() {
		for _, other := range s.NoteSessions[mt.Note] {
			if other != id {
				count[other]++
			}
		}
	}
	var out []*stats.Row
	for oid := range count {
		out = append(out, s.ByID[oid])
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := count[out[i].S.ID], count[out[j].S.ID]
		return a > b || a == b && out[i].S.Start.After(out[j].S.Start)
	})
	return out[:min(n, len(out))]
}

func (s *Snap) Topics(id string) []string {
	var out []string
	for _, mt := range s.Links[id].All() {
		out = append(out, mt.Note.Topics()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Hit is a session whose title or prompts contain a search.
type Hit struct {
	Row      *stats.Row
	Snippets []string // up to 3 matching prompt excerpts
}

// Search finds sessions whose title or prompts contain q, ignoring case, newest first.
// ponytail: a linear scan over every prompt; move to SQLite FTS5 if it gets slow.
func (s *Snap) Search(q string, n int) []Hit {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	s.searchOnce.Do(func() {
		s.lower = make([][]string, len(s.Rows))
		for i, r := range s.Rows {
			l := []string{strings.ToLower(r.S.Title)}
			for _, p := range r.S.Prompts {
				l = append(l, strings.ToLower(p.Text))
			}
			s.lower[i] = l
		}
	})
	var out []Hit
	for i := range s.Rows {
		h := Hit{Row: &s.Rows[i]}
		hit := strings.Contains(s.lower[i][0], q)
		for j, low := range s.lower[i][1:] {
			if k := strings.Index(low, q); k >= 0 {
				hit = true
				if len(h.Snippets) < 3 {
					h.Snippets = append(h.Snippets, snippet(s.Rows[i].S.Prompts[j].Text, low, k, len(q)))
				}
			}
		}
		if hit {
			out = append(out, h)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

// snippet cuts about 60 bytes either side of a match at k in low, the lower-cased text.
func snippet(text, low string, k, n int) string {
	if len(low) != len(text) { // lower-casing changed byte lengths: cut the lower-cased copy
		text = low
	}
	a, b := max(0, k-60), min(len(text), k+n+60)
	for a > 0 && !utf8.RuneStart(text[a]) {
		a--
	}
	for b < len(text) && !utf8.RuneStart(text[b]) {
		b++
	}
	out := strings.Join(strings.Fields(text[a:b]), " ")
	if a > 0 {
		out = "…" + out
	}
	if b < len(text) {
		out += "…"
	}
	return out
}

// Note finds a note by its graph id, "n:<vault name>/<path in vault>".
func (s *Snap) Note(id string) (*vault.Vault, *vault.Note) {
	for _, v := range s.Vaults {
		if rel, ok := strings.CutPrefix(id, "n:"+v.Name+"/"); ok {
			for _, n := range v.Notes {
				if n.Rel == rel {
					return v, n
				}
			}
		}
	}
	return nil, nil
}

// LiveRow is a session whose transcript changed recently.
type LiveRow struct {
	stats.Row
	Active time.Time // last write to the transcript or one of its subagents
}

type liveEntry struct {
	key string
	s   *parse.Session
}

// Live parses the sessions written in the last `within`, newest first, in every active harness.
// It reads the stores directly, so it works before and between imports; unchanged sessions are
// not parsed again.
func (m *Model) Live(within time.Duration) ([]LiveRow, error) {
	m.cmu.RLock()
	skip, ov := m.cfg.IgnoreSkills, m.cfg.ProjectOverrides
	srcs := harness.Sources(m.cfg)
	m.cmu.RUnlock()
	defer harness.Close(srcs)
	m.lmu.Lock()
	defer m.lmu.Unlock()
	next := map[string]liveEntry{}
	var ss []*parse.Session
	active := map[*parse.Session]time.Time{}
	for _, src := range srcs {
		entries, err := src.Recent(within)
		if err != nil {
			diag.Logf("import", "live: %s: %v", src.ID(), err)
			continue
		}
		for _, e := range entries {
			key := src.ID() + "\n" + e.Path
			le, ok := m.live[key]
			if !ok || le.key != e.Fingerprint {
				s, err := src.Load(e)
				if err != nil {
					diag.Logf("import", "live: %s: %v", e.Path, err)
					continue
				}
				le = liveEntry{e.Fingerprint, s}
			}
			next[key] = le
			if !slices.ContainsFunc(skip, le.s.UsesSkill) {
				x := SetProjects([]*parse.Session{le.s}, ov)[0]
				ss = append(ss, x)
				active[x] = e.Mod
			}
		}
	}
	m.live = next
	var out []LiveRow
	for _, r := range stats.Rows(ss, m.prices) {
		out = append(out, LiveRow{r, active[r.S]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Active.After(out[j].Active) })
	return out, nil
}

// OpenNote opens a note with the viewer chosen in Settings. The config is read again so a viewer
// changed in another front end applies at once.
func (m *Model) OpenNote(v *vault.Vault, n *vault.Note) error {
	m.cmu.RLock()
	c := m.cfg
	m.cmu.RUnlock()
	if m.ConfigPath != "" {
		if fresh, err := config.Load(m.ConfigPath); err == nil {
			c = fresh
		}
	}
	path := filepath.Join(v.Root, filepath.FromSlash(n.Rel))
	diag.Logf("api", "open %s with %s %q", path, c.Viewer, c.ViewerCmd)
	return osopen.Note(c.Viewer, c.ViewerCmd, v.URI(n), path)
}
