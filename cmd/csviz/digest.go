package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"csviz/internal/model"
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
