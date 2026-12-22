package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"csviz/internal/model"
	"csviz/internal/web"
)

// digest writes a Markdown note of the last days' sessions, by default into the first vault's
// csviz folder, named by its last day so a rerun the same day replaces it.
func digest(m *model.Model, vaults []string, days int, out string) error {
	if days < 1 {
		return fmt.Errorf("--days must be 1 or more")
	}
	now := time.Now()
	to := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.Local)
	from := to.AddDate(0, 0, -days)
	text := m.Snap().Digest(from, to)
	if out == "-" {
		fmt.Print(text)
		return nil
	}
	name := fmt.Sprintf("Claude Code %s.md", to.AddDate(0, 0, -1).Format("2006-01-02"))
	switch {
	case out == "" && len(vaults) == 0:
		return fmt.Errorf("no vault linked: pass --out PATH, or --out - to print the digest")
	case out == "":
		out = filepath.Join(vaults[0], "csviz", name)
	default:
		if fi, err := os.Stat(out); err == nil && fi.IsDir() {
			out = filepath.Join(out, name)
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(out, []byte(text), 0o644); err != nil {
		return err
	}
	fmt.Println("wrote", out)
	return nil
}

// sessionNote writes one session as a note (or prints it with --out -).
func sessionNote(m *model.Model, id, out string) error {
	if out == "-" {
		_, text, ok := m.Snap().SessionNote(id)
		if !ok {
			return fmt.Errorf("no such session: %q (ids are in csviz json /api/sessions)", id)
		}
		fmt.Print(text)
		return nil
	}
	path, err := m.SaveSessionNote(id, out)
	if err != nil {
		return err
	}
	fmt.Println("wrote", path)
	return nil
}

// ask starts Claude Code on one area's data (web.Ask) in this terminal and waits for it.
func ask(m *model.Model, pos []string) error {
	if len(pos) == 0 {
		return fmt.Errorf("usage: csviz ask cost|tools|insights|session [SESSION_ID]")
	}
	argv, dir, err := web.Ask(m, pos[0], strings.Join(pos[1:], " "))
	if err != nil {
		return err
	}
	c := exec.Command(argv[0], argv[1:]...)
	c.Dir, c.Stdin, c.Stdout, c.Stderr = dir, os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}
