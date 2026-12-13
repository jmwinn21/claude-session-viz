package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"csviz/internal/parse"
)

// fileSource is a Source over transcript files on disk: <root>/<project>/<file>.
type fileSource struct {
	root      string
	subagents func(path string) []string // extra files that belong to a session (Claude only)
}

// files lists session files: <root>/<project>/*.jsonl, the latest first.
func (f fileSource) files() ([]string, error) {
	return filepath.Glob(filepath.Join(f.root, "*", "*.jsonl"))
}

func (f fileSource) prefix() string { return f.root + string(filepath.Separator) }

// fingerprint covers the session file and its subagent files: parse version, count, size, mtime.
func (f fileSource) fingerprint(path string, size int64, mod time.Time) string {
	n := 1 + len(f.extra(path))
	return fmt.Sprintf("v%d:%d:%d:%d", parse.Version, n, size, mod.UnixNano())
}

func (f fileSource) extra(path string) []string {
	if f.subagents == nil {
		return nil
	}
	return f.subagents(path)
}

func (f fileSource) entry(path string) (Entry, error) {
	var size int64
	var mod time.Time
	for _, x := range append([]string{path}, f.extra(path)...) {
		fi, err := os.Stat(x)
		if err != nil {
			return Entry{}, err
		}
		size += fi.Size()
		if fi.ModTime().After(mod) {
			mod = fi.ModTime()
		}
	}
	return Entry{Path: path, Fingerprint: f.fingerprint(path, size, mod), Mod: mod}, nil
}

func (f fileSource) Scan() ([]Entry, error) {
	paths, err := f.files()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(paths))
	for _, p := range paths {
		e, err := f.entry(p)
		if err != nil {
			continue // a transcript being rotated away is skipped, not fatal
		}
		out = append(out, e)
	}
	return out, nil
}

func (f fileSource) Recent(within time.Duration) ([]Entry, error) {
	all, err := f.Scan()
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range all {
		if time.Since(e.Mod) <= within {
			out = append(out, e)
		}
	}
	return out, nil
}

// Claude is Claude Code's transcripts: ~/.claude/projects/<project>/<id>.jsonl, with subagent
// transcripts in <id>/subagents/.
type Claude struct{ Root string }

func (c Claude) ID() string             { return "claude" }
func (c Claude) Path() string           { return c.Root }
func (c Claude) Prefix() string         { return c.fs().prefix() }
func (c Claude) fs() fileSource         { return fileSource{c.Root, parse.SubagentFiles} }
func (c Claude) Scan() ([]Entry, error) { return c.fs().Scan() }
func (c Claude) Recent(within time.Duration) ([]Entry, error) {
	return c.fs().Recent(within)
}

func (c Claude) Load(e Entry) (*parse.Session, error) {
	s, err := parse.Load(e.Path)
	if err != nil {
		return nil, err
	}
	s.Harness = "claude"
	for _, sub := range s.Subagents {
		sub.Harness = "claude"
	}
	return s, nil
}
