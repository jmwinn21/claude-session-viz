// Package harness reads coding harnesses' session stores (Claude Code, OpenCode, pi) into
// parse.Sessions, so every csviz view works the same whichever harness a session ran in.
package harness

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"csviz/internal/config"
	"csviz/internal/parse"
)

// Entry is one session a Source found: a unique key, a fingerprint that changes when the
// session's data changes, and the last write time (for Live).
type Entry struct {
	Path        string // unique key; a real file for Claude and pi, "opencode://<id>" for OpenCode
	Fingerprint string
	Mod         time.Time
}

// A Source is one harness's session store on this machine.
type Source interface {
	ID() string     // "claude", "opencode" or "pi"
	Path() string   // where it reads sessions (a folder or the OpenCode database)
	Prefix() string // store keys this source owns start with this (for archiving)
	// Scan lists every session in the store, with fingerprints but without parsing them.
	Scan() ([]Entry, error)
	// Recent is Scan cut to sessions written since within.
	Recent(within time.Duration) ([]Entry, error)
	// Load parses one scanned session, subagents attached.
	Load(e Entry) (*parse.Session, error)
}

// Sources returns the harnesses in use: Claude Code always (its folder is required unless another
// harness is found), OpenCode and pi when their stores exist. A config value of "off" leaves a
// harness out; any other value overrides the standard location.
func Sources(c config.Config) []Source {
	var out []Source
	if isDir(c.Projects) {
		out = append(out, Claude{Root: c.Projects})
	}
	if p := resolve(c.OpenCode, defaultOpenCodeDB()); p != "" {
		out = append(out, &OpenCode{DB: p})
	}
	if p := resolve(c.Pi, defaultPiSessions()); p != "" {
		out = append(out, Pi{Root: p})
	}
	return out
}

// resolve: "" auto-detects the default, "off" disables, anything else is the path.
func resolve(v, def string) string {
	switch {
	case v == "off":
		return ""
	case v != "":
		if fileExists(v) {
			return v
		}
		return ""
	default:
		if fileExists(def) {
			return def
		}
		return ""
	}
}

func isDir(p string) bool      { fi, err := os.Stat(p); return err == nil && fi.IsDir() }
func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func home(parts ...string) string {
	h, _ := os.UserHomeDir()
	return filepath.Join(append([]string{h}, parts...)...)
}

// Both OpenCode and pi keep their data under the home folder on every OS.
func defaultOpenCodeDB() string { return home(".local", "share", "opencode", "opencode.db") }
func defaultPiSessions() string { return home(".pi", "agent", "sessions") }

// Labels name the harnesses for display.
var Labels = map[string]string{"claude": "Claude Code", "opencode": "OpenCode", "pi": "pi"}

// Of is a session's harness id; "" (archived before harnesses were recorded) means Claude Code.
func Of(s *parse.Session) string {
	if s.Harness == "" {
		return "claude"
	}
	return s.Harness
}

// Label is a session's harness name for display.
func Label(s *parse.Session) string {
	if l, ok := Labels[Of(s)]; ok {
		return l
	}
	return Of(s)
}

// ResumeArgs is the command that continues a session in its harness: program and arguments.
func ResumeArgs(s *parse.Session) (string, []string) {
	switch Of(s) {
	case "opencode":
		return "opencode", []string{"--session", s.ID}
	case "pi":
		return "pi", []string{"--session", s.ID}
	default:
		return "claude", []string{"--resume", s.ID}
	}
}

// Resume is the shell command that continues the session in its harness, from its project folder.
func Resume(s *parse.Session) string {
	name, args := ResumeArgs(s)
	cmd := name + " " + strings.Join(args, " ")
	if runtime.GOOS == "windows" {
		return `cd /d "` + s.Project + `" && ` + cmd
	}
	return "cd '" + strings.ReplaceAll(s.Project, "'", `'\''`) + "' && " + cmd
}

// Close shuts anything the sources opened (OpenCode's database). Sources are rebuilt on every
// Refresh, so this runs at the end of one.
func Close(srcs []Source) {
	for _, s := range srcs {
		if c, ok := s.(interface{ Close() error }); ok {
			c.Close()
		}
	}
}
