// Command csviz visualizes Claude Code sessions: `csviz` (TUI), `csviz app` (desktop), `csviz serve` (browser).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"csviz/internal/config"
	"csviz/internal/diag"
	"csviz/internal/harness"
	"csviz/internal/model"
	"csviz/internal/store"
	"csviz/internal/tui"
	"csviz/internal/web"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "csviz: "+format+"\n", a...)
	os.Exit(1)
}

// tailName is this machine's Tailscale name for the serve hint, or a placeholder when unknown.
func tailName() string {
	out, err := exec.Command("tailscale", "status", "--json").Output()
	if err != nil {
		return "<host>.<tailnet>.ts.net"
	}
	var st struct {
		Self struct{ DNSName string }
	}
	if json.Unmarshal(out, &st) != nil || st.Self.DNSName == "" {
		return "<host>.<tailnet>.ts.net"
	}
	return strings.TrimSuffix(st.Self.DNSName, ".")
}

// defaultCmd runs when no command is given; the Windows csviz-app.exe sets it to "app" at build time.
var defaultCmd = "tui"

func main() {
	cmd, args := defaultCmd, os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("csviz", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), `usage: csviz [tui|app|serve] [flags]
       csviz vault [list | add PATH | rm PATH]   Obsidian vaults every csviz front end links
       csviz json API_PATH...                      print API responses, e.g. /api/sessions
       csviz set JSON                              change settings, e.g. '{"ignore_skills":["daily-brief"]}'
       csviz open NOTE_ID                          open a note (id from /api/session) with the viewer from Settings
       csviz digest [--days 7] [--out PATH|-]      write a note of recent sessions to <first vault>/csviz/
       csviz note SESSION_ID [--out PATH|-]        write one session as a note to <first vault>/csviz/sessions/
       csviz ask cost|tools|insights|session [ID]  start Claude Code on that data, asking for improvements`)
		fs.PrintDefaults()
	}
	cfgPath := fs.String("config", config.DefaultPath(), "config file")
	projects := fs.String("projects", "", "Claude Code projects dir (overrides config)")
	storePath := fs.String("store", "", "SQLite store path (overrides config)")
	reset := fs.Bool("reset-store", false, "rebuild a store written by an incompatible csviz version")
	addr := fs.String("addr", "127.0.0.1:8765", "listen address for serve")
	days := fs.Int("days", 7, "digest: days to cover, ending today")
	out := fs.String("out", "", "digest, note: file or folder to write (- prints it); default <first vault>/csviz/")
	var vaults multi
	fs.Var(&vaults, "vault", "Obsidian vault path; repeatable; replaces config vaults")
	var pos []string // positional words; flags may come before or after them
	for {
		fs.Parse(args)
		if fs.NArg() == 0 {
			break
		}
		pos, args = append(pos, fs.Arg(0)), fs.Args()[1:]
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		die("%v", err)
	}
	if cmd == "vault" {
		vaultCmd(*cfgPath, cfg.Vaults, pos)
		return
	}
	if *projects != "" {
		cfg.Projects = config.Expand(*projects)
	}
	if *storePath != "" {
		cfg.Store = config.Expand(*storePath)
	}
	if len(vaults) > 0 {
		cfg.Vaults = nil
		for _, v := range vaults {
			cfg.Vaults = append(cfg.Vaults, config.Expand(v))
		}
	}
	if len(harness.Sources(cfg)) == 0 {
		die("no session stores found: no Claude Code projects dir (%s), OpenCode database or pi sessions; pass --projects DIR or set harness paths in %s", cfg.Projects, *cfgPath)
	}
	st, err := store.Open(cfg.Store, *reset)
	if err != nil {
		die("%v", err)
	}
	defer st.Close()
	if err := diag.Open(filepath.Join(filepath.Dir(cfg.Store), "csviz.log")); err != nil {
		fmt.Fprintf(os.Stderr, "csviz: no diagnostic log: %v\n", err)
	}
	diag.Set(cfg.Debug)
	m := model.New(cfg, st)
	m.ConfigPath, m.Pinned = *cfgPath, len(vaults) > 0 || *projects != ""
	refresh := func() {
		if err := m.Refresh(); err != nil {
			die("loading sessions: %v", err)
		}
	}
	// `csviz json /api/live` (the Herdr mod polls it) reads transcripts directly: skip the import
	noSnap := cmd == "json" && len(pos) > 0 && !slices.ContainsFunc(pos, func(p string) bool {
		return !slices.ContainsFunc(web.NoSnap, func(n string) bool { return strings.HasPrefix(p, n) })
	})
	if cmd == "app" || cmd == "serve" {
		go refresh() // the window or server starts now; the API waits for the first import
	} else if !noSnap {
		refresh()
	}

	switch cmd {
	case "tui":
		err = tui.Run(m)
	case "app":
		err = runApp(m)
	case "json":
		err = printJSON(m, pos)
	case "set":
		err = setSettings(m, pos)
	case "open":
		b, _ := json.Marshal(map[string]string{"ID": strings.Join(pos, " ")})
		err = post(m, "/api/open", string(b))
	case "digest":
		err = digest(m, cfg.Vaults, *days, *out)
	case "ask":
		err = ask(m, pos)
	case "note":
		err = sessionNote(m, strings.Join(pos, " "), *out)
	case "serve":
		host, _, _ := net.SplitHostPort(*addr)
		loopback := host == "" || host == "127.0.0.1" || host == "::1" || host == "localhost"
		fmt.Printf("csviz on http://%s\n", *addr)
		if loopback {
			fmt.Println("phone or another machine: tailscale serve --bg --https=443 http://" + *addr + "\n" +
				"then open https://" + tailName() + " there (see README, \"csviz on your phone\")")
		} else if cfg.Token == "" {
			fmt.Println("warning: no token set (config.toml `token`): anyone who can reach this address can read your sessions")
		}
		err = http.ListenAndServe(*addr, web.Protect(web.Handler(m), cfg.Token))
	default:
		fs.Usage()
		os.Exit(2)
	}
	if err != nil {
		die("%v", err)
	}
}

// printJSON runs GETs against the web API in-process, for front ends that can run a program but
// not keep a server (the herdr mod). One path prints its response; several print a JSON array.
func printJSON(m *model.Model, paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("usage: csviz json API_PATH...")
	}
	var out []json.RawMessage
	for _, p := range paths {
		if !strings.HasPrefix(p, "/api/") {
			return fmt.Errorf("json needs API paths such as /api/sessions, got %q", p)
		}
		rec := httptest.NewRecorder()
		web.Handler(m).ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Code != http.StatusOK {
			return fmt.Errorf("%s: %s", p, strings.TrimSpace(rec.Body.String()))
		}
		out = append(out, rec.Body.Bytes())
	}
	if len(out) == 1 {
		_, err := os.Stdout.Write(out[0])
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

// setSettings saves settings the way the Settings tab does; keys are those of /api/settings.
func setSettings(m *model.Model, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf(`usage: csviz set '{"theme":"dark"}'`)
	}
	return post(m, "/api/settings", args[0])
}

// post runs a JSON POST against the web API in-process and prints the response.
func post(m *model.Model, path, body string) error {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	web.Handler(m).ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		return fmt.Errorf("%s", strings.TrimSpace(rec.Body.String()))
	}
	_, err := os.Stdout.Write(rec.Body.Bytes())
	return err
}

func vaultCmd(cfgPath string, have []string, args []string) {
	if len(args) == 0 || args[0] == "list" {
		for _, v := range have {
			note := ""
			if _, err := os.Stat(v); err != nil {
				note = "  (not found on this machine)"
			}
			fmt.Println(config.Contract(v) + note)
		}
		return
	}
	if len(args) != 2 || (args[0] != "add" && args[0] != "rm") {
		die("usage: csviz vault [list | add PATH | rm PATH]")
	}
	p, err := filepath.Abs(config.Expand(args[1]))
	if err != nil {
		die("%v", err)
	}
	var out []string
	for _, v := range have {
		if filepath.Clean(v) != p {
			out = append(out, config.Contract(v))
		}
	}
	if args[0] == "add" {
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			die("%s is not a folder", p)
		}
		if _, err := os.Stat(filepath.Join(p, ".obsidian")); err != nil {
			fmt.Fprintf(os.Stderr, "csviz: note: %s has no .obsidian folder; linking it anyway\n", p)
		}
		out = append(out, config.Contract(p))
	} else if len(out) == len(have) {
		die("%s is not in the vault list", config.Contract(p))
	}
	if err := config.Set(cfgPath, "vaults", out); err != nil {
		die("%v", err)
	}
	fmt.Printf("%s %s (%s)\n", map[string]string{"add": "added", "rm": "removed"}[args[0]], config.Contract(p), cfgPath)
}
