package web

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"csviz/internal/config"
	"csviz/internal/diag"
	"csviz/internal/harness"
	"csviz/internal/model"
	"csviz/internal/osopen"
	"csviz/internal/task"
)

type vaultOut struct {
	Path  string `json:"path"`
	Found bool   `json:"found"`
}

// harnessOut is one session source for the Settings view: what it is, where it reads, whether
// it was found on this machine, and the config value that located it ("", "off" or a path).
type harnessOut struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Found bool   `json:"found"`
	Set   string `json:"set"`
}

// harnesses describes every harness csviz can read: the active ones from the sources, plus any
// the config turned off or names a path for.
func harnesses(c config.Config) []harnessOut {
	cfgVal := map[string]string{"claude": "on", "opencode": c.OpenCode, "pi": c.Pi}
	on := map[string]string{}
	for _, s := range harness.Sources(c) {
		on[s.ID()] = config.Contract(s.Path())
	}
	var out []harnessOut
	for _, id := range []string{"claude", "opencode", "pi"} {
		h := harnessOut{ID: id, Label: harness.Labels[id], Path: on[id], Found: on[id] != "", Set: cfgVal[id]}
		out = append(out, h)
	}
	return out
}

// fontName keeps a font name safe to put in CSS: no quotes, semicolons or braces
var fontName = regexp.MustCompile(`^[\p{L}\p{N} ._-]{1,64}$`)

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

func settings(m *model.Model) (map[string]any, error) {
	c, err := config.Load(m.ConfigPath)
	if err != nil {
		return nil, err
	}
	vaults := []vaultOut{}
	for _, v := range c.Vaults {
		vaults = append(vaults, vaultOut{config.Contract(v), isDir(v)})
	}
	list := func(l []string) []string {
		if l == nil {
			return []string{}
		}
		return l
	}
	ts, terr := task.Load(model.TasksPath(m.ConfigPath))
	taskErr := ""
	if terr != nil {
		taskErr = terr.Error()
	}
	return map[string]any{"taskTypes": ts.Types, "taskFile": config.Contract(model.TasksPath(m.ConfigPath)), "taskOverrides": len(ts.Overrides), "taskError": taskErr,
		"ignore_skills": list(c.IgnoreSkills), "theme": c.Theme, "palette": c.Palette, "font": c.Font, "projects": config.Contract(c.Projects),
		"vaults": vaults, "harnesses": harnesses(c), "peers": list(c.Peers), "share": c.Share, "configPath": m.ConfigPath, "pinned": m.Pinned, "viewer": c.Viewer, "viewer_cmd": c.ViewerCmd,
		"debug": list(c.Debug), "debugCategories": diag.Categories, "hide": list(c.Hide), "features": Features, "logPath": diag.Path()}, nil
}

func saveSettings(m *model.Model, body map[string]json.RawMessage) error {
	c, err := config.Load(m.ConfigPath)
	if err != nil {
		return err
	}
	set, tasks := map[string]any{}, false
	for key, raw := range body {
		switch key {
		case "theme", "palette", "viewer":
			var v string
			ok := map[string][]string{"theme": {"system", "light", "dark"}, "palette": {"csviz", "omatic"}, "viewer": osopen.Viewers}[key]
			if json.Unmarshal(raw, &v) != nil || !slices.Contains(ok, v) {
				return fmt.Errorf("%s must be one of %v", key, ok)
			}
			set[key] = v
		case "font":
			var v string
			if json.Unmarshal(raw, &v) != nil || !fontName.MatchString(strings.TrimSpace(v)) {
				return fmt.Errorf("font must be csviz, system, mono or a font name of letters, digits, spaces and - _ .")
			}
			set[key] = strings.TrimSpace(v)
		case "projects":
			var v string
			if json.Unmarshal(raw, &v) != nil || !isDir(config.Expand(v)) {
				return fmt.Errorf("projects: %s is not a folder", v)
			}
			set[key] = config.Contract(config.Expand(v))
		case "opencode", "pi": // "" auto-detects, "off" disables, anything else must exist
			var v string
			if json.Unmarshal(raw, &v) != nil {
				return fmt.Errorf("%s must be \"off\" or a path", key)
			}
			if v = strings.TrimSpace(v); v != "" && v != "off" {
				if _, err := os.Stat(config.Expand(v)); err != nil {
					return fmt.Errorf("%s: %s not found", key, v)
				}
				v = config.Contract(config.Expand(v))
			}
			set[key] = v
		case "token": // guards csviz serve on an open address; applies on the next serve start
			var v string
			if json.Unmarshal(raw, &v) != nil {
				return fmt.Errorf("token must be a string")
			}
			if v = strings.TrimSpace(v); v != "" && (len(v) < 8 || len(v) > 128 || strings.ContainsAny(v, "\"' \t\n")) {
				return fmt.Errorf("token must be 8–128 characters with no spaces or quotes")
			}
			set[key] = v
		case "task_types": // the whole list, as Settings edits it; renames carry hand-set sessions along
			if m.ConfigPath == "" {
				return fmt.Errorf("no config file, so no tasks.toml to save")
			}
			var v struct {
				Types   []task.Type       `json:"types"`
				Renames map[string]string `json:"renames"`
			}
			if json.Unmarshal(raw, &v) != nil {
				return fmt.Errorf("task_types must be {types: [...], renames: {old: new}}")
			}
			cur, _ := task.Load(model.TasksPath(m.ConfigPath))
			ts := make([]task.Type, len(v.Types))
			for i, t := range v.Types {
				ts[i] = task.Type{ID: strings.TrimSpace(t.ID), Label: strings.TrimSpace(t.Label), Broader: strings.TrimSpace(t.Broader), Certified: t.Certified,
					Alt: words(t.Alt), Skills: words(t.Skills), Projects: words(t.Projects)}
			}
			ov := map[string]string{}
			for id, t := range cur.Overrides {
				if n, ok := v.Renames[t]; ok {
					t = n
				}
				if slices.ContainsFunc(ts, func(x task.Type) bool { return x.ID == t }) {
					ov[id] = t // a deleted type's sessions go back to the rules
				}
			}
			if err := task.Save(model.TasksPath(m.ConfigPath), ts, ov); err != nil {
				return fmt.Errorf("task types: %v", err)
			}
			tasks = true
		case "task_override": // one session's type by hand ("" = back to the rules), and words for its type
			if m.ConfigPath == "" {
				return fmt.Errorf("no config file, so no tasks.toml to save")
			}
			var v struct {
				Session string   `json:"session"`
				Type    string   `json:"type"`
				Words   []string `json:"add_words"`
			}
			if json.Unmarshal(raw, &v) != nil || v.Session == "" {
				return fmt.Errorf("task_override must be {session, type, add_words}")
			}
			cur, err := task.Load(model.TasksPath(m.ConfigPath))
			if err != nil {
				return fmt.Errorf("fix %s first: %v", config.Contract(model.TasksPath(m.ConfigPath)), err)
			}
			if v.Type != "" && !cur.Has(v.Type) {
				return fmt.Errorf("no task type %q", v.Type)
			}
			cur.Override(v.Session, v.Type)
			for i := range cur.Types {
				if cur.Types[i].ID == v.Type {
					cur.Types[i].Alt = words(append(cur.Types[i].Alt, v.Words...))
				}
			}
			if err := task.Save(model.TasksPath(m.ConfigPath), cur.Types, cur.Overrides); err != nil {
				return err
			}
			tasks = true
		case "share": // opt in to peers reading this machine's sessions
			var v bool
			if json.Unmarshal(raw, &v) != nil {
				return fmt.Errorf("share must be true or false")
			}
			set[key] = v
		case "peers": // other csviz servers to pull sessions from; applies on the next Refresh
			var vs []string
			if json.Unmarshal(raw, &vs) != nil {
				return fmt.Errorf("peers must be a list of http(s) URLs")
			}
			out := []string{}
			for _, v := range vs {
				v = strings.TrimRight(strings.TrimSpace(v), "/")
				if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
					return fmt.Errorf("peers: %q is not an http(s) URL", v)
				}
				if !slices.Contains(out, v) {
					out = append(out, v)
				}
			}
			set[key] = out
		case "vaults":
			var vs []string
			if json.Unmarshal(raw, &vs) != nil {
				return fmt.Errorf("vaults must be a list of folders")
			}
			out := []string{}
			for _, v := range vs {
				p, _ := filepath.Abs(config.Expand(v))
				// a vault already in the list may be missing on this machine (synced config); keep it
				if !slices.Contains(c.Vaults, p) && !isDir(p) {
					return fmt.Errorf("%s is not a folder", v)
				}
				if c := config.Contract(p); !slices.Contains(out, c) {
					out = append(out, c)
				}
			}
			set[key] = out
		case "viewer_cmd":
			var v string
			if json.Unmarshal(raw, &v) != nil {
				return fmt.Errorf("viewer_cmd must be a command such as: code {path}")
			}
			if v = strings.TrimSpace(v); v != "" && !strings.Contains(v, "{path}") {
				return fmt.Errorf("the viewer command needs {path} where the note's path goes, e.g. code {path}")
			}
			set[key] = v
		case "debug":
			var vs []string
			if json.Unmarshal(raw, &vs) != nil {
				return fmt.Errorf("debug must be a list of %v", diag.Categories)
			}
			out := []string{}
			for _, v := range vs {
				if !slices.Contains(diag.Categories, v) {
					return fmt.Errorf("debug: %q is not one of %v", v, diag.Categories)
				}
				if !slices.Contains(out, v) {
					out = append(out, v)
				}
			}
			set[key] = out
		case "hide":
			var vs []string
			if json.Unmarshal(raw, &vs) != nil {
				return fmt.Errorf("hide must be a list of feature ids, see /api/settings")
			}
			out := []string{}
			for _, v := range vs {
				if !slices.ContainsFunc(Features, func(f Feature) bool { return f.ID == v }) {
					return fmt.Errorf("hide: %q is not a feature id; /api/settings lists them", v)
				}
				if !slices.Contains(out, v) {
					out = append(out, v)
				}
			}
			set[key] = out
		case "ignore_skills":
			var vs []string
			if json.Unmarshal(raw, &vs) != nil {
				return fmt.Errorf("ignore_skills must be a list of skill names")
			}
			out := []string{}
			for _, v := range vs {
				if v = strings.TrimPrefix(strings.TrimSpace(v), "/"); v != "" && !slices.Contains(out, v) {
					out = append(out, v)
				}
			}
			set[key] = out
		default:
			return fmt.Errorf("unknown setting %q", key)
		}
		if m.Pinned && (key == "projects" || key == "vaults") {
			return fmt.Errorf("csviz was started with --vault or --projects; restart without them to change %s here", key)
		}
	}
	for k, v := range set {
		if err := config.Set(m.ConfigPath, k, v); err != nil {
			return err
		}
	}
	if d, ok := set["debug"].([]string); ok {
		diag.Set(d)
		diag.Logf(d0(d), "logging %v", d)
	}
	if set["vaults"] != nil || set["projects"] != nil || set["ignore_skills"] != nil || set["opencode"] != nil || set["pi"] != nil || set["peers"] != nil || tasks {
		return m.Refresh()
	}
	return nil
}

// words trims, lower-cases and de-duplicates a word list, dropping blanks.
func words(in []string) []string {
	out := []string{}
	for _, w := range in {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func d0(d []string) string {
	if len(d) == 0 {
		return ""
	}
	return d[0]
}
