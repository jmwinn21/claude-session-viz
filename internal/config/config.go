// Package config loads ~/.config/csviz/config.toml and expands ~ in paths.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"
)

// Price is USD per million tokens.
type Price struct {
	Input        float64 `toml:"input"`
	Output       float64 `toml:"output"`
	CacheWrite5m float64 `toml:"cache_write_5m"`
	CacheWrite1h float64 `toml:"cache_write_1h"`
	CacheRead    float64 `toml:"cache_read"`
}

type Config struct {
	Projects string   `toml:"projects"`
	Vaults   []string `toml:"vaults"`
	Store    string   `toml:"store"`
	// OpenCode and Pi locate those harnesses' session stores. "" auto-detects the standard
	// location (used when it exists), "off" leaves the harness out, any other value is the path.
	OpenCode string `toml:"opencode"`
	Pi       string `toml:"pi"`
	// Token guards `csviz serve` when it listens on an address others can reach; "" is open.
	Token string `toml:"token"`
	// Peers are other csviz servers (http(s) URLs) whose sessions merge into this one's views.
	// Peer requests authenticate with Token, so every peer shares the one token.
	Peers []string `toml:"peers"`
	// Share lets peers read this machine's sessions (/api/export). Off by default, so a machine
	// joins federation only when its own config opts in; it also needs a Token.
	Share   bool   `toml:"share"`
	Theme   string `toml:"theme"`   // system (default), light or dark
	Palette string `toml:"palette"` // csviz (default) or omatic
	Font    string `toml:"font"`    // csviz (default), system, mono, or an installed font's name
	// IgnoreSkills drops every session that ran one of these skills or slash commands.
	IgnoreSkills []string `toml:"ignore_skills"`
	// Viewer opens notes: obsidian (default), system, or command, which runs ViewerCmd ("code {path}").
	Viewer    string `toml:"viewer"`
	ViewerCmd string `toml:"viewer_cmd"`
	// Debug lists the diagnostic log categories that are on (see internal/diag).
	Debug []string `toml:"debug"`
	// Hide lists views and sections no front end shows (ids in internal/web/features.go).
	Hide []string `toml:"hide"`
	// ProjectOverrides maps a session id to the project it belongs to, set by hand in the
	// session view; it wins over the folder the transcript recorded, on every import.
	ProjectOverrides map[string]string `toml:"project_overrides"`
	Pricing          map[string]Price  `toml:"pricing"`
}

// Expand replaces a leading ~ with the home directory.
func Expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}

func DefaultPath() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "csviz", "config.toml")
}

func defaultStore() string {
	if runtime.GOOS == "linux" {
		if x := os.Getenv("XDG_DATA_HOME"); x != "" {
			return filepath.Join(x, "csviz", "csviz.db")
		}
		return Expand("~/.local/share/csviz/csviz.db")
	}
	d, _ := os.UserConfigDir() // macOS Application Support, Windows AppData\Roaming
	return filepath.Join(d, "csviz", "csviz.db")
}

// Load reads path; a missing file means defaults.
func Load(path string) (Config, error) {
	c := Config{Projects: "~/.claude/projects"}
	if _, err := toml.DecodeFile(path, &c); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	if c.Store == "" {
		c.Store = defaultStore()
	}
	c.Projects, c.Store = Expand(c.Projects), Expand(c.Store)
	for i, v := range c.Vaults {
		c.Vaults[i] = Expand(v)
	}
	for id, p := range c.ProjectOverrides {
		c.ProjectOverrides[id] = Expand(p)
	}
	for _, p := range []*string{&c.OpenCode, &c.Pi} {
		if *p != "" && *p != "off" {
			*p = Expand(*p)
		}
	}
	return c, nil
}

// Contract writes a path under the home directory as ~/..., so a config works on other machines.
func Contract(p string) string {
	home, _ := os.UserHomeDir()
	if rel, err := filepath.Rel(home, p); err == nil && home != "" && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(filepath.Join("~", rel))
	}
	return p
}

// Set rewrites one top-level key in the config file at path, keeping its other settings.
// Comments in the file are not kept.
func Set(path, key string, value any) error {
	raw := map[string]any{}
	if _, err := toml.DecodeFile(path, &raw); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("config %s: %w", path, err)
	}
	raw[key] = value
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return toml.NewEncoder(f).Encode(raw)
}
