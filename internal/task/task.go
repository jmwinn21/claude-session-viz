// Package task sorts sessions into task types: a small ontology in tasks.toml (next to
// config.toml) that names each type, its synonyms, its broader type and the skills and projects
// that mark it. Every result says which evidence decided it.
package task

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"csviz/internal/link"
	"csviz/internal/parse"
)

// Type is one kind of task. Label falls back to ID. Alt are synonyms matched as whole words in
// the title and first prompts. Certified marks a type you reviewed; csviz's defaults are drafts.
type Type struct {
	ID        string   `toml:"id" json:"id"`
	Label     string   `toml:"label,omitempty" json:"label"`
	Alt       []string `toml:"alt,omitempty" json:"alt"`
	Broader   string   `toml:"broader,omitempty" json:"broader"`
	Skills    []string `toml:"skills,omitempty" json:"skills"`
	Projects  []string `toml:"projects,omitempty" json:"projects"`
	Certified bool     `toml:"certified,omitempty" json:"certified"`
}

// Set is the ontology plus Overrides: a session id mapped to the type someone picked by hand,
// which wins over Classify.
type Set struct {
	Types     []Type            `toml:"type"`
	Overrides map[string]string `toml:"overrides,omitempty"`
	at        map[string]int
}

// validID keeps ids usable in a task:<id> filter.
var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Evidence weights. A type needs minScore, so one word deep in a prompt is not enough.
const (
	skillScore, projectScore, titleScore, promptScore = 3, 2, 2, 1
	minScore                                          = 2
	prompts                                           = 3 // later prompts are often pasted text
)

// Default is a generic draft set, used until tasks.toml exists.
func Default() *Set {
	s, _ := build([]Type{
		{ID: "review", Label: "Review", Alt: []string{"review", "code review", "audit"}, Skills: []string{"code-review", "security-review", "review"}},
		{ID: "debug", Label: "Debug", Alt: []string{"bug", "fix", "error", "failing", "broken", "debug", "crash"}},
		{ID: "build", Label: "Build", Alt: []string{"build", "implement", "add", "feature", "create"}},
		{ID: "refactor", Label: "Refactor", Alt: []string{"refactor", "clean up", "cleanup", "simplify", "rename"}, Skills: []string{"simplify"}},
		{ID: "research", Label: "Research", Alt: []string{"research", "compare", "investigate", "evaluate", "explain", "why"}, Skills: []string{"deep-research"}},
		{ID: "docs", Label: "Docs", Alt: []string{"docs", "readme", "documentation", "write up", "changelog"}},
		{ID: "release", Label: "Release", Alt: []string{"release", "deploy", "ship", "publish"}},
		{ID: "setup", Label: "Claude setup", Alt: []string{"skill", "hook", "plugin", "mcp", "claude md", "settings", "statusline"},
			Skills: []string{"update-config", "skill-creator", "plugin-authoring", "init", "fewer-permission-prompts", "keybindings-help"}},
	})
	return s
}

// Load reads a tasks.toml. A missing file means Default; a bad one returns Default and the error.
func Load(path string) (*Set, error) {
	var f Set
	if _, err := toml.DecodeFile(path, &f); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Default(), nil
		}
		return Default(), fmt.Errorf("tasks %s: %w", path, err)
	}
	s, err := build(f.Types)
	if err != nil {
		return Default(), fmt.Errorf("tasks %s: %w", path, err)
	}
	for id, t := range f.Overrides { // a hand-picked type that was deleted since is dropped
		if _, ok := s.at[t]; ok {
			s.Override(id, t)
		}
	}
	return s, nil
}

// Save checks the types and writes them, with the overrides, to path; the previous file is kept
// as path.bak. Nothing is written when a check fails.
func Save(path string, ts []Type, overrides map[string]string) error {
	s, err := build(ts)
	if err != nil {
		return err
	}
	for i, t := range ts {
		if !validID.MatchString(t.ID) {
			return fmt.Errorf("type %d: id %q must be lower-case letters, digits, - or _", i+1, t.ID)
		}
	}
	for id, t := range overrides {
		if _, ok := s.at[t]; !ok {
			return fmt.Errorf("session %s is set to type %q, which is not listed", id, t)
		}
	}
	s.Overrides = overrides
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real // a linked tasks.toml (shared through a synced folder) stays a link
	}
	if old, err := os.ReadFile(path); err == nil {
		if err := os.WriteFile(path+".bak", old, 0o644); err != nil {
			return err
		}
	}
	var b bytes.Buffer
	b.WriteString("# csviz task types (README: Task types). Saved by csviz; the previous version is tasks.toml.bak.\n\n")
	if err := toml.NewEncoder(&b).Encode(s); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Has says whether the type id is listed.
func (s *Set) Has(id string) bool { _, ok := s.at[id]; return ok }

// SetOverride sets one session's type by hand in the tasks.toml at path ("" = back to the rules)
// and adds words to that type's alt, so the rules find similar sessions.
func SetOverride(path, session, typ string, words []string) error {
	s, err := Load(path)
	if err != nil {
		return fmt.Errorf("fix %s first: %v", path, err)
	}
	if typ != "" && !s.Has(typ) {
		return fmt.Errorf("no task type %q", typ)
	}
	s.Override(session, typ)
	for i := range s.Types {
		if s.Types[i].ID == typ {
			s.Types[i].Alt = Words(append(s.Types[i].Alt, words...))
		}
	}
	return Save(path, s.Types, s.Overrides)
}

// Words trims, lower-cases and de-duplicates a word list, dropping blanks.
func Words(in []string) []string {
	out := []string{}
	for _, w := range in {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// Override sets session id's type by hand; "" goes back to Classify.
func (s *Set) Override(id, typ string) {
	if typ == "" {
		delete(s.Overrides, id)
		return
	}
	if s.Overrides == nil {
		s.Overrides = map[string]string{}
	}
	s.Overrides[id] = typ
}

func build(ts []Type) (*Set, error) {
	s := &Set{Types: ts, at: map[string]int{}}
	for i, t := range ts {
		if t.ID == "" {
			return nil, fmt.Errorf("type %d has no id", i+1)
		}
		if _, dup := s.at[t.ID]; dup {
			return nil, fmt.Errorf("type %q is listed twice", t.ID)
		}
		s.at[t.ID] = i
	}
	for _, t := range ts {
		seen := map[string]bool{t.ID: true}
		for p := t.Broader; p != ""; p = ts[s.at[p]].Broader {
			if _, ok := s.at[p]; !ok {
				return nil, fmt.Errorf("type %q: broader type %q is not listed", t.ID, p)
			}
			if seen[p] {
				return nil, fmt.Errorf("type %q: broader types loop through %q", t.ID, p)
			}
			seen[p] = true
		}
	}
	return s, nil
}

// Result is a session's type. Primary is "" when nothing scored minScore. Also holds the other
// types that scored it, strongest first. Why is the evidence for Primary.
type Result struct {
	Primary string   `json:"primary"`
	Also    []string `json:"also"`
	Why     []string `json:"why"`
	// Auto is what Classify found when Primary was picked by hand (Overrides); "" otherwise.
	Auto    string   `json:"auto,omitempty"`
	AutoWhy []string `json:"autoWhy,omitempty"`
	ByHand  bool     `json:"byHand,omitempty"`
}

// Classify gives the session's type: the hand-picked one when there is one, else the best score.
func (s *Set) Classify(sess *parse.Session) Result {
	r := s.score(sess)
	if t, ok := s.Overrides[sess.ID]; ok {
		return Result{Primary: t, Why: []string{"set by hand"}, Auto: r.Primary, AutoWhy: r.Why, ByHand: true}
	}
	return r
}

func (s *Set) score(sess *parse.Session) Result {
	title := link.Phrases(sess.Title)
	var sb strings.Builder
	for _, p := range sess.Prompts[:min(prompts, len(sess.Prompts))] {
		sb.WriteString(p.Text + " ")
	}
	body := link.Phrases(sb.String())
	proj := strings.ToLower(filepath.Base(filepath.FromSlash(sess.Project)))

	type scored struct {
		id    string
		score int
		why   []string
	}
	var hits []scored
	for _, t := range s.Types {
		h := scored{id: t.ID}
		for _, k := range t.Skills {
			if sess.UsesSkill(k) {
				h.score += skillScore
				h.why = append(h.why, "skill /"+strings.TrimPrefix(k, "/"))
			}
		}
		for _, p := range t.Projects {
			if strings.EqualFold(p, proj) || strings.EqualFold(p, sess.Project) {
				h.score += projectScore
				h.why = append(h.why, "project "+p)
			}
		}
		for _, a := range t.Alt {
			a = link.Normalize(a)
			switch {
			case a == "":
			case title[a]:
				h.score += titleScore
				h.why = append(h.why, "title: "+a)
			case body[a]:
				h.score += promptScore
				h.why = append(h.why, "prompt: "+a)
			}
		}
		if h.score >= minScore {
			hits = append(hits, h)
		}
	}
	// stable: ties keep file order
	slices.SortStableFunc(hits, func(a, b scored) int { return b.score - a.score })
	var r Result
	for i, h := range hits {
		if i == 0 {
			r.Primary, r.Why = h.id, h.why
		} else {
			r.Also = append(r.Also, h.id)
		}
	}
	return r
}

// Ids is the result's types, then their broader types, each once: what a task filter matches.
func (s *Set) Ids(r Result) []string {
	if r.Primary == "" {
		return nil
	}
	out := append([]string{r.Primary}, r.Also...)
	for _, id := range out {
		for p := s.broader(id); p != ""; p = s.broader(p) {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

func (s *Set) broader(id string) string {
	if i, ok := s.at[id]; ok {
		return s.Types[i].Broader
	}
	return ""
}

// Label is the type's display name; "" for unclassified.
func (s *Set) Label(id string) string {
	if i, ok := s.at[id]; ok && s.Types[i].Label != "" {
		return s.Types[i].Label
	}
	return id
}

// Stat is one type's share of the sessions, counted by primary type only.
type Stat struct {
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	Broader   string  `json:"broader"`
	Certified bool    `json:"certified"`
	Sessions  int     `json:"sessions"`
	Cost      float64 `json:"cost"`
}

// Stats lists every type, used or not, most sessions first, ties in file order.
func (s *Set) Stats(ids []string, cost func(id string) float64, res map[string]Result) []Stat {
	out := make([]Stat, len(s.Types))
	for i, t := range s.Types {
		out[i] = Stat{ID: t.ID, Label: s.Label(t.ID), Broader: t.Broader, Certified: t.Certified}
	}
	for _, id := range ids {
		if i, ok := s.at[res[id].Primary]; ok {
			out[i].Sessions++
			out[i].Cost += cost(id)
		}
	}
	slices.SortStableFunc(out, func(a, b Stat) int { return b.Sessions - a.Sessions })
	return out
}
