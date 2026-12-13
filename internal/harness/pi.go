package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"csviz/internal/parse"
)

// Pi is the pi harness's sessions: ~/.pi/agent/sessions/<project-slug>/<time>_<id>.jsonl.
// pi writes subagent sessions as plain sessions of their own, so they import unlinked.
type Pi struct{ Root string }

func (p Pi) ID() string                              { return "pi" }
func (p Pi) Path() string                            { return p.Root }
func (p Pi) Prefix() string                          { return p.fs().prefix() }
func (p Pi) fs() fileSource                          { return fileSource{root: p.Root} }
func (p Pi) Scan() ([]Entry, error)                  { return p.fs().Scan() }
func (p Pi) Recent(w time.Duration) ([]Entry, error) { return p.fs().Recent(w) }

func (p Pi) Load(e Entry) (*parse.Session, error) {
	s, err := parsePi(e.Path)
	if err != nil {
		return nil, err
	}
	s.Harness = "pi"
	return s, nil
}

// piEntry is one JSONL line: a session header, a settings change, or a message.
type piEntry struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Cwd       string `json:"cwd"`
	Message   struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		Model      string          `json:"model"`
		Usage      *piUsage        `json:"usage"`
		ToolCallID string          `json:"toolCallId"`
		IsError    bool            `json:"isError"`
		Timestamp  int64           `json:"timestamp"` // milliseconds
	} `json:"message"`
}

type piUsage struct {
	Input, Output, CacheRead, CacheWrite, Reasoning int64
	Cost                                            struct{ Total float64 } `json:"cost"`
}

// piBlock is one content block: text, thinking or a tool call.
type piBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func parsePi(path string) (*parse.Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s := &parse.Session{ID: piTranscriptID(path), Path: path, Project: filepath.Base(filepath.Dir(path))}
	tools := map[string]int{} // tool call id -> index in s.Tools
	ms := func(n int64, fallback time.Time) time.Time {
		if n > 0 {
			return time.UnixMilli(n)
		}
		return fallback
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		b, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(b)) > 0 {
			var l piEntry
			if json.Unmarshal(b, &l) != nil {
				s.Skipped++
			} else {
				t, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
				switch {
				case l.Type == "session":
					if l.ID != "" {
						s.ID = l.ID
					}
					if l.Cwd != "" {
						s.Project = l.Cwd
					}
				case l.Type != "message":
					// model_change, thinking_level_change, custom: settings, not events
				default:
					stamp(s, ms(l.Message.Timestamp, t))
					piMessage(s, &l, ms(l.Message.Timestamp, t), tools)
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	title(s)
	return s, nil
}

func piMessage(s *parse.Session, l *piEntry, t time.Time, tools map[string]int) {
	m := &l.Message
	switch m.Role {
	case "assistant":
		if m.Model != "" {
			tr := parse.Turn{ID: l.ID, Model: m.Model, Time: t}
			if m.Usage != nil {
				tr.Usage = parse.Usage{Input: m.Usage.Input, Output: m.Usage.Output + m.Usage.Reasoning,
					CacheWrite5m: m.Usage.CacheWrite, CacheRead: m.Usage.CacheRead}
				tr.Cost = m.Usage.Cost.Total
			}
			s.Turns = append(s.Turns, tr)
		}
		var blocks []piBlock
		if json.Unmarshal(m.Content, &blocks) != nil {
			return
		}
		for _, bl := range blocks {
			if bl.Type != "toolCall" {
				continue
			}
			name := parse.CanonicalTool(bl.Name)
			if name == "Skill" {
				skill(s, skillName(bl.Arguments))
			}
			tools[bl.ID] = len(s.Tools)
			s.Tools = append(s.Tools, parse.ToolCall{ID: bl.ID, Name: name, Start: t, Summary: parse.Summarize(bl.Arguments), Paths: parse.Paths(bl.Arguments)})
		}
	case "user":
		var text string
		if json.Unmarshal(m.Content, &text) != nil {
			var blocks []piBlock
			if json.Unmarshal(m.Content, &blocks) == nil {
				for _, bl := range blocks {
					if bl.Type == "text" {
						text += bl.Text + "\n"
					}
				}
			}
		}
		if text = strings.TrimSpace(text); text != "" {
			s.Prompts = append(s.Prompts, parse.Prompt{Time: t, Text: parse.Truncate(text, 2000)})
		}
	case "toolResult":
		if i, ok := tools[m.ToolCallID]; ok {
			tc := &s.Tools[i]
			if !t.IsZero() && !tc.Start.IsZero() {
				tc.Duration = t.Sub(tc.Start)
			}
			tc.IsError = m.IsError
			if m.IsError {
				var blocks []piBlock
				if json.Unmarshal(m.Content, &blocks) == nil {
					for _, bl := range blocks {
						if bl.Text = strings.TrimSpace(bl.Text); bl.Text != "" {
							tc.Error = parse.Truncate(strings.SplitN(bl.Text, "\n", 2)[0], 200)
							break
						}
					}
				}
			}
		}
	}
}

// skillName pulls the skill's name out of a skill tool's input: pi and OpenCode have used
// {"skill": "x"}, {"name": "x"} and {"id": "x"}.
func skillName(in json.RawMessage) string {
	var m map[string]any
	_ = json.Unmarshal(in, &m)
	for _, k := range []string{"skill", "name", "id"} {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func skill(s *parse.Session, name string) {
	if name == "" {
		return
	}
	for _, k := range s.Skills {
		if k == name {
			return
		}
	}
	s.Skills = append(s.Skills, name)
}

// stamp keeps the session's start and end at its first and last event.
func stamp(s *parse.Session, t time.Time) {
	if t.IsZero() {
		return
	}
	if s.Start.IsZero() || t.Before(s.Start) {
		s.Start = t
	}
	if t.After(s.End) {
		s.End = t
	}
}

// title falls back to the first prompt, then "(no prompt)", as in parse.ParseFile.
func title(s *parse.Session) {
	if s.Title == "" && len(s.Prompts) > 0 {
		s.Title = parse.Truncate(s.Prompts[0].Text, 80)
	}
	if s.Title == "" {
		s.Title = "(no prompt)"
	}
}

// piTranscriptID is the session id in a pi transcript name: <time>_<id>.jsonl.
func piTranscriptID(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if i := strings.LastIndex(base, "_"); i >= 0 {
		return base[i+1:]
	}
	return base
}
