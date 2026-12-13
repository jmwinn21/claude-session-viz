package harness

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"csviz/internal/parse"
)

// OpenCode is OpenCode's session store: the SQLite database ~/.local/share/opencode/opencode.db
// (tables session_v2, session_message, session_part). Opened read-only and lazily; Close it when
// a scan round is done.
type OpenCode struct {
	DB string

	db *sql.DB
}

func (o *OpenCode) ID() string     { return "opencode" }
func (o *OpenCode) Path() string   { return o.DB }
func (o *OpenCode) Prefix() string { return "opencode://" }

func (o *OpenCode) conn() (*sql.DB, error) {
	if o.db != nil {
		return o.db, nil
	}
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", o.DB))
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	o.db = db
	return db, nil
}

func (o *OpenCode) Close() error {
	if o.db != nil {
		err := o.db.Close()
		o.db = nil
		return err
	}
	return nil
}

func (o *OpenCode) Scan() ([]Entry, error) {
	db, err := o.conn()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query("SELECT id, time_created, time_updated FROM session_v2")
	if err != nil {
		return nil, fmt.Errorf("opencode %s: %w", o.DB, err)
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var id string
		var created, updated int64
		if err := rows.Scan(&id, &created, &updated); err != nil {
			return nil, err
		}
		out = append(out, o.entry(id, created, updated))
	}
	return out, rows.Err()
}

func (o *OpenCode) entry(id string, created, updated int64) Entry {
	return Entry{
		Path:        o.Prefix() + id,
		Fingerprint: fmt.Sprintf("v%d:%d:%d", parse.Version, created, updated),
		Mod:         time.UnixMilli(updated),
	}
}

func (o *OpenCode) Recent(within time.Duration) ([]Entry, error) {
	db, err := o.conn()
	if err != nil {
		return nil, err
	}
	cutoff := time.Now().Add(-within).UnixMilli()
	rows, err := db.Query("SELECT id, time_created, time_updated FROM session_v2 WHERE time_updated >= ?", cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var id string
		var created, updated int64
		if err := rows.Scan(&id, &created, &updated); err != nil {
			return nil, err
		}
		out = append(out, o.entry(id, created, updated))
	}
	return out, rows.Err()
}

// ocMessage is session_message.data for the types csviz reads.
type ocMessage struct {
	Text   string `json:"text"` // user
	Model  struct {
		ID string `json:"id"`
	} `json:"model"` // assistant
	Tokens struct {
		Input, Output, Reasoning int64
		Cache                    struct{ Read, Write int64 }
	} `json:"tokens"` // assistant
	Cost float64 `json:"cost"` // assistant, actual USD
}

// ocPart is session_part.data for a tool part.
type ocPart struct {
	Name  string `json:"name"`
	State struct {
		Status  string          `json:"status"` // "completed" or "error"
		Input   json.RawMessage `json:"input"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"state"`
	Time struct {
		Created, Ran, Completed int64
	} `json:"time"`
}

func (o *OpenCode) Load(e Entry) (*parse.Session, error) {
	db, err := o.conn()
	if err != nil {
		return nil, err
	}
	return o.load(db, strings.TrimPrefix(e.Path, o.Prefix()), e.Path, 0)
}

func (o *OpenCode) load(db *sql.DB, id, path string, depth int) (*parse.Session, error) {
	var s parse.Session
	var created, updated int64
	err := db.QueryRow("SELECT id, directory, COALESCE(title, ''), time_created, time_updated FROM session_v2 WHERE id = ?", id).
		Scan(&s.ID, &s.Project, &s.Title, &created, &updated)
	if err != nil {
		return nil, err
	}
	s.Harness, s.Path = "opencode", path
	s.Start, s.End = time.UnixMilli(created), time.UnixMilli(updated)

	msgs, err := db.Query("SELECT id, type, time_created, data FROM session_message WHERE session_id = ? ORDER BY seq", id)
	if err != nil {
		return nil, err
	}
	defer msgs.Close()
	for msgs.Next() {
		var mid, typ, raw string
		var t int64
		if err := msgs.Scan(&mid, &typ, &t, &raw); err != nil {
			return nil, err
		}
		var m ocMessage
		if json.Unmarshal([]byte(raw), &m) != nil {
			s.Skipped++
			continue
		}
		stamp(&s, time.UnixMilli(t))
		switch typ {
		case "user":
			if m.Text = strings.TrimSpace(m.Text); m.Text != "" {
				s.Prompts = append(s.Prompts, parse.Prompt{Time: time.UnixMilli(t), Text: parse.Truncate(m.Text, 2000)})
			}
		case "assistant":
			if m.Model.ID != "" {
				s.Turns = append(s.Turns, parse.Turn{ID: mid, Model: m.Model.ID, Time: time.UnixMilli(t), Cost: m.Cost,
					Usage: parse.Usage{Input: m.Tokens.Input, Output: m.Tokens.Output + m.Tokens.Reasoning,
						CacheWrite5m: m.Tokens.Cache.Write, CacheRead: m.Tokens.Cache.Read}})
			}
		}
	}
	if err := msgs.Err(); err != nil {
		return nil, err
	}

	parts, err := db.Query("SELECT type, COALESCE(call_id, ''), time_created, time_updated, data FROM session_part WHERE session_id = ? ORDER BY message_id, ordinal", id)
	if err != nil {
		return nil, err
	}
	defer parts.Close()
	for parts.Next() {
		var typ, callID, raw string
		var created, upd int64
		if err := parts.Scan(&typ, &callID, &created, &upd, &raw); err != nil {
			return nil, err
		}
		if typ != "tool" {
			continue // text, reasoning, step markers: not tool calls
		}
		var p ocPart
		if json.Unmarshal([]byte(raw), &p) != nil {
			s.Skipped++
			continue
		}
		name := parse.CanonicalTool(p.Name)
		if name == "Skill" {
			skill(&s, skillName(p.State.Input))
		}
		tc := parse.ToolCall{ID: callID, Name: name, Start: time.UnixMilli(created),
			Summary: parse.Summarize(p.State.Input), Paths: parse.Paths(p.State.Input), IsError: p.State.Status == "error"}
		switch {
		case p.Time.Ran > 0 && p.Time.Completed > p.Time.Ran:
			tc.Duration = time.Duration(p.Time.Completed-p.Time.Ran) * time.Millisecond
		case upd > created:
			tc.Duration = time.Duration(upd-created) * time.Millisecond
		}
		if tc.IsError {
			for _, c := range p.State.Content {
				if c.Text = strings.TrimSpace(c.Text); c.Text != "" {
					tc.Error = parse.Truncate(strings.SplitN(c.Text, "\n", 2)[0], 200)
					break
				}
			}
		}
		s.Tools = append(s.Tools, tc)
	}
	if err := parts.Err(); err != nil {
		return nil, err
	}

	// subagent sessions point at their parent; depth-capped against a corrupted store
	if depth < 8 {
		subs, err := db.Query("SELECT id FROM session_v2 WHERE parent_id = ? ORDER BY time_created", id)
		if err != nil {
			return nil, err
		}
		var ids []string
		for subs.Next() {
			var sid string
			if err := subs.Scan(&sid); err != nil {
				subs.Close()
				return nil, err
			}
			ids = append(ids, sid)
		}
		subs.Close()
		for _, sid := range ids {
			if sub, err := o.load(db, sid, o.Prefix()+sid, depth+1); err == nil {
				s.Subagents = append(s.Subagents, sub)
			}
		}
	}
	title(&s)
	return &s, nil
}
