// Package parse reads Claude Code JSONL transcripts into Sessions.
package parse

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"csviz/internal/config"
)

type Usage struct {
	Input, Output, CacheWrite5m, CacheWrite1h, CacheRead int64
}

func (u *Usage) Add(o Usage) {
	u.Input += o.Input
	u.Output += o.Output
	u.CacheWrite5m += o.CacheWrite5m
	u.CacheWrite1h += o.CacheWrite1h
	u.CacheRead += o.CacheRead
}

func (u Usage) Total() int64 {
	return u.Input + u.Output + u.CacheWrite5m + u.CacheWrite1h + u.CacheRead
}

type Prompt struct {
	Time time.Time
	Text string
}

type Turn struct {
	ID, Model string
	Time      time.Time
	Usage     Usage
	// Cost is the turn's actual price in USD when the harness reports one (OpenCode, pi), else 0.
	Cost float64
}

type ToolCall struct {
	ID, Name, Summary string
	Start             time.Time
	Duration          time.Duration
	IsError           bool
	Error             string `json:",omitempty"` // first line of a failed call's result, capped
	Paths             []string
}

// Version changes whenever parsing changes what a Session holds, so the store re-reads every
// transcript once. It versions every harness's parser (internal/harness), not just this file.
const Version = 5

// UsesSkill reports whether the session ran skill, with or without a plugin prefix ("x" matches "plugin:x").
func (s *Session) UsesSkill(skill string) bool {
	skill = strings.TrimPrefix(skill, "/")
	for _, k := range s.Skills {
		if k == skill || strings.HasSuffix(k, ":"+skill) {
			return true
		}
	}
	return false
}

type Session struct {
	ID, Project, Title, Path string
	// Cwd is the folder the session really ran in when Project was corrected by hand
	// (config.toml project_overrides); "" means Project is that folder. Resume uses Dir().
	Cwd string `json:",omitempty"`
	// Harness is the coding harness the session ran in: "claude", "opencode" or "pi".
	// "" means Claude Code (sessions archived before harnesses were recorded).
	Harness string
	// Machine is the host the session ran on: "" for this machine, else the peer's
	// short host name (set when another csviz server's sessions are merged in).
	Machine    string
	Start, End time.Time
	Prompts    []Prompt
	Turns      []Turn
	Tools      []ToolCall
	Subagents  []*Session
	Skills     []string // slash commands and Skill tool calls, e.g. "daily-brief", "superpowers:brainstorming"
	Skipped    int
	Archived   bool
}

// Dir is the folder the session ran in, which a hand-corrected Project does not change.
func (s *Session) Dir() string {
	if s.Cwd != "" {
		return s.Cwd
	}
	return s.Project
}

// ByModel sums usage per model, subagents included.
func (s *Session) ByModel() map[string]Usage {
	out := map[string]Usage{}
	s.walk(func(x *Session) {
		for _, t := range x.Turns {
			u := out[t.Model]
			u.Add(t.Usage)
			out[t.Model] = u
		}
	})
	return out
}

// ByModelCost sums the harness-reported actual cost per model, subagents included
// (0 for harnesses that report no cost, like Claude Code).
func (s *Session) ByModelCost() map[string]float64 {
	out := map[string]float64{}
	s.walk(func(x *Session) {
		for _, t := range x.Turns {
			out[t.Model] += t.Cost
		}
	})
	return out
}

func (s *Session) walk(f func(*Session)) {
	f(s)
	for _, sub := range s.Subagents {
		sub.walk(f)
	}
}

// AllTools returns tool calls of the session and its subagents.
func (s *Session) AllTools() []ToolCall {
	out := append([]ToolCall(nil), s.Tools...)
	for _, sub := range s.Subagents {
		out = append(out, sub.AllTools()...)
	}
	return out
}

// Scan lists main session files: <root>/<project-slug>/<id>.jsonl.
func Scan(root string) ([]string, error) {
	return filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
}

// SubagentFiles lists <session>/subagents/*.jsonl for a session file.
func SubagentFiles(path string) []string {
	m, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "*.jsonl"))
	return m
}

// Load parses a session file and attaches its subagents.
func Load(path string) (*Session, error) {
	s, err := ParseFile(path)
	if err != nil {
		return nil, err
	}
	for _, sp := range SubagentFiles(path) {
		if sub, err := ParseFile(sp); err == nil {
			s.Subagents = append(s.Subagents, sub)
		}
	}
	return s, nil
}

// Truncate flattens whitespace and cuts to n runes.
func Truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func ParseFile(path string) (*Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	p := &parser{
		s:     &Session{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), Path: path, Project: filepath.Base(filepath.Dir(path))},
		turns: map[string]int{},
		tools: map[string]int{},
	}
	r := bufio.NewReaderSize(f, 1<<20) // lines can be many MB; ReadBytes has no line limit
	for {
		b, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(b)) > 0 {
			p.line(b)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if p.s.Title == "" && len(p.s.Prompts) > 0 {
		p.s.Title = Truncate(p.s.Prompts[0].Text, 80)
	}
	if p.s.Title == "" {
		p.s.Title = "(no prompt)"
	}
	return p.s, nil
}

type rawLine struct {
	Type      string      `json:"type"`
	Timestamp string      `json:"timestamp"`
	Cwd       string      `json:"cwd"`
	AITitle   string      `json:"aiTitle"`
	IsMeta    bool        `json:"isMeta"`
	Message   *rawMessage `json:"message"`
}

type rawMessage struct {
	ID      string          `json:"id"`
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
	Usage   *rawUsage       `json:"usage"`
}

type rawUsage struct {
	Input         int64 `json:"input_tokens"`
	Output        int64 `json:"output_tokens"`
	CacheCreate   int64 `json:"cache_creation_input_tokens"`
	CacheRead     int64 `json:"cache_read_input_tokens"`
	CacheCreation *struct {
		M5 int64 `json:"ephemeral_5m_input_tokens"`
		H1 int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

func (r *rawUsage) usage() Usage {
	u := Usage{Input: r.Input, Output: r.Output, CacheRead: r.CacheRead, CacheWrite5m: r.CacheCreate}
	if c := r.CacheCreation; c != nil && c.M5+c.H1 > 0 {
		u.CacheWrite5m, u.CacheWrite1h = c.M5, c.H1
	}
	return u
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   *bool           `json:"is_error"`
	Content   json.RawMessage `json:"content"` // tool_result: a string or text blocks
}

type parser struct {
	s            *Session
	turns, tools map[string]int
	cwdSet       bool
}

func (p *parser) line(b []byte) {
	var l rawLine
	if err := json.Unmarshal(b, &l); err != nil {
		p.s.Skipped++
		return
	}
	t, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
	if !t.IsZero() {
		if p.s.Start.IsZero() || t.Before(p.s.Start) {
			p.s.Start = t
		}
		if t.After(p.s.End) {
			p.s.End = t
		}
	}
	if l.Cwd != "" && !p.cwdSet {
		p.s.Project, p.cwdSet = l.Cwd, true
	}
	switch l.Type {
	case "ai-title":
		p.s.Title = l.AITitle
	case "assistant":
		p.assistant(l.Message, t)
	case "user":
		p.user(l.Message, l.IsMeta, t)
	}
}

func (p *parser) assistant(m *rawMessage, t time.Time) {
	if m == nil || m.Model == "<synthetic>" {
		return
	}
	if m.ID != "" {
		var u Usage
		if m.Usage != nil {
			u = m.Usage.usage()
		}
		if i, ok := p.turns[m.ID]; ok {
			p.s.Turns[i].Usage = u // same message split over lines: last usage wins, counted once
		} else {
			p.turns[m.ID] = len(p.s.Turns)
			p.s.Turns = append(p.s.Turns, Turn{ID: m.ID, Model: m.Model, Time: t, Usage: u})
		}
	}
	var blocks []block
	if json.Unmarshal(m.Content, &blocks) != nil {
		return
	}
	for _, bl := range blocks {
		if bl.Type != "tool_use" {
			continue
		}
		if bl.Name == "Skill" {
			var in struct{ Skill string }
			if json.Unmarshal(bl.Input, &in) == nil && in.Skill != "" {
				p.skill(in.Skill)
			}
		}
		p.tools[bl.ID] = len(p.s.Tools)
		p.s.Tools = append(p.s.Tools, ToolCall{ID: bl.ID, Name: bl.Name, Start: t, Summary: Summarize(bl.Input), Paths: Paths(bl.Input)})
	}
}

func (p *parser) user(m *rawMessage, meta bool, t time.Time) {
	if m == nil {
		return
	}
	var text string
	if json.Unmarshal(m.Content, &text) == nil {
		p.prompt(text, meta, t)
		return
	}
	var blocks []block
	if json.Unmarshal(m.Content, &blocks) != nil {
		return
	}
	for _, bl := range blocks {
		switch bl.Type {
		case "tool_result":
			if i, ok := p.tools[bl.ToolUseID]; ok {
				tc := &p.s.Tools[i]
				if !t.IsZero() && !tc.Start.IsZero() {
					tc.Duration = t.Sub(tc.Start)
				}
				tc.IsError = bl.IsError != nil && *bl.IsError
				if tc.IsError {
					tc.Error = errLine(bl.Content)
				}
			}
		case "text":
			p.prompt(bl.Text, meta, t)
		}
	}
}

// errLine is the first non-empty line of a tool result, at most 200 characters.
func errLine(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		var bs []block
		json.Unmarshal(raw, &bs)
		for _, b := range bs {
			text += b.Text + "\n"
		}
	}
	text = strings.ReplaceAll(text, "<tool_use_error>", "")
	first := ""
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if !exitRe.MatchString(l) { // "Exit code 1" says less than the line after it
			return Truncate(l, 200)
		}
		if first == "" {
			first = l
		}
	}
	return first
}

var exitRe = regexp.MustCompile(`^Exit code \d+$`)

var (
	argsRe    = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	commandRe = regexp.MustCompile(`<command-name>/?([^<\s]+)</command-name>`)
)

func (p *parser) skill(name string) {
	if !slices.Contains(p.s.Skills, name) {
		p.s.Skills = append(p.s.Skills, name)
	}
}

// prompt keeps real user text; harness markup is dropped except slash-command args.
func (p *parser) prompt(text string, meta bool, t time.Time) {
	// "[board] ..." lines are hc agent-status notifications injected as user turns.
	if meta || strings.HasPrefix(text, "[board] ") {
		return
	}
	if strings.HasPrefix(strings.TrimSpace(text), "<") {
		if c := commandRe.FindStringSubmatch(text); c != nil {
			p.skill(c[1])
		}
		m := argsRe.FindStringSubmatch(text)
		if m == nil {
			return
		}
		text = m[1]
	}
	if text = strings.TrimSpace(text); text != "" {
		p.s.Prompts = append(p.s.Prompts, Prompt{Time: t, Text: Truncate(text, 2000)})
	}
}

// Summarize picks the most telling value out of a tool call's input (any harness).
func Summarize(in json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(in, &m)
	for _, k := range []string{"command", "file_path", "filePath", "path", "pattern", "url", "query", "description", "prompt", "skill", "name"} {
		if v, ok := m[k].(string); ok && v != "" {
			return Truncate(v, 200)
		}
	}
	return ""
}

var pathRe = regexp.MustCompile(`(?:^|[\s'"=:(])((?:~/|/)[^\s'"();|&<>]+)`)

// Paths pulls file paths from tool input; Bash commands are scanned for absolute or ~ paths.
// file_path is Claude Code's spelling, filePath OpenCode's, path pi's.
func Paths(in json.RawMessage) []string {
	var m map[string]any
	_ = json.Unmarshal(in, &m)
	var out []string
	for _, k := range []string{"file_path", "filePath", "path", "notebook_path"} {
		if v, ok := m[k].(string); ok && v != "" {
			out = append(out, filepath.Clean(config.Expand(v)))
		}
	}
	if c, ok := m["command"].(string); ok {
		for _, mm := range pathRe.FindAllStringSubmatch(c, -1) {
			out = append(out, filepath.Clean(config.Expand(mm[1])))
		}
	}
	return out
}

// canonicalTool maps other harnesses' tool names to Claude Code's, so a file read shows as
// "Read" wherever it ran. Unknown names keep their harness spelling.
var canonicalTool = map[string]string{
	"read": "Read", "write": "Write", "edit": "Edit", "multiedit": "MultiEdit",
	"bash": "Bash", "shell": "Bash", "grep": "Grep", "glob": "Glob", "find": "Glob", "ls": "LS",
	"task": "Task", "subagent": "Task", "webfetch": "WebFetch", "websearch": "WebSearch",
	"skill": "Skill", "todo": "TodoWrite", "todowrite": "TodoWrite", "notebookedit": "NotebookEdit",
	"question": "Question",
}

// CanonicalTool returns the Claude Code spelling of another harness's tool name, or name unchanged.
func CanonicalTool(name string) string {
	if c, ok := canonicalTool[strings.ToLower(name)]; ok {
		return c
	}
	return name
}
