// Package osopen hands a URI to the OS (Obsidian registers obsidian://).
package osopen

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func Open(uri string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", uri)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", uri)
	default:
		c = exec.Command("xdg-open", uri)
	}
	return c.Start()
}

// getenv is os.Getenv, except an unset $TERMINAL becomes the system terminal: desktop sessions and
// apps launched from them (Herdr, the desktop app) rarely export it.
// ponytail: only Debian's x-terminal-emulator (takes -e); other systems need $TERMINAL set.
func getenv(k string) string {
	v := os.Getenv(k)
	if k == "TERMINAL" && v == "" && runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		v, _ = exec.LookPath("x-terminal-emulator")
	}
	return v
}

// Viewers are the choices for opening a note: Obsidian, the system's app for .md files, or a command.
var Viewers = []string{"obsidian", "system", "command"}

// Note opens the note at path (Obsidian link uri) with viewer. For "command", cmd is split on
// spaces; a word holding {path} becomes one argument with the path in it, other words get $VARs
// expanded ($TERMINAL falls back to the system terminal). No shell runs, so a path cannot inject anything.
func Note(viewer, cmd, uri, path string) error {
	switch viewer {
	case "system":
		return Open(path)
	case "command":
		var argv []string
		for i, w := range strings.Fields(cmd) {
			if strings.Contains(w, "{path}") {
				argv = append(argv, strings.ReplaceAll(w, "{path}", path))
				continue
			}
			words := strings.Fields(os.Expand(w, getenv))
			if i == 0 && len(words) == 0 { // else the next word, like -e, would run as the program
				return fmt.Errorf("%s is not set: set it, or change the viewer command in Settings", w)
			}
			argv = append(argv, words...)
		}
		if len(argv) == 0 {
			return fmt.Errorf("no viewer command set; add one in Settings")
		}
		c := exec.Command(argv[0], argv[1:]...)
		if err := c.Start(); err != nil {
			return err
		}
		go c.Wait() // reap it; editors like `code` return at once, terminals stay open
		return nil
	default:
		return Open(uri)
	}
}
