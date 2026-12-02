// Package diag writes troubleshooting logs for the categories switched on in Settings (`debug` in
// config.toml). Logs go to a file, not stderr: the TUI owns the terminal and the desktop app has none.
package diag

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync/atomic"
)

// Categories are the switches Settings offers.
var Categories = []string{"import", "vault", "links", "api"}

var (
	on   atomic.Pointer[[]string]
	lg   atomic.Pointer[log.Logger]
	path string
)

// Open starts logging to file. ponytail: no rotation; the file is emptied at start once it passes 5 MB.
func Open(file string) error {
	path = file
	flag := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if fi, err := os.Stat(file); err == nil && fi.Size() > 5<<20 {
		flag |= os.O_TRUNC
	}
	f, err := os.OpenFile(file, flag, 0o644)
	if err != nil {
		return err
	}
	lg.Store(log.New(f, "", log.LstdFlags|log.Lmicroseconds))
	return nil
}

// Path is the log file, or "" before Open.
func Path() string { return path }

// Set switches categories on; any others go off.
func Set(cats []string) { c := slices.Clone(cats); on.Store(&c) }

// On reports whether cat is logged.
func On(cat string) bool {
	c := on.Load()
	return c != nil && slices.Contains(*c, cat) && lg.Load() != nil
}

// Logf writes one line for cat when it is on.
func Logf(cat, format string, a ...any) {
	if On(cat) {
		lg.Load().Printf("[%s] %s", cat, fmt.Sprintf(format, a...))
	}
}

// Tail returns the last n lines of the log file.
func Tail(n int) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return []string{}
	}
	lines := strings.Split(string(bytes.TrimRight(b, "\n")), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return []string{}
	}
	return lines[max(0, len(lines)-n):]
}
