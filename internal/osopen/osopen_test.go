package osopen

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeBin puts a script named name on an otherwise empty PATH; it writes its arguments, one per
// line, to the returned file.
func fakeBin(t *testing.T, name string) string {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + out + "\n" // builtins only: PATH holds nothing else
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return out
}

func args(t *testing.T, out string) string {
	for range 100 {
		if b, err := os.ReadFile(out); err == nil {
			return strings.TrimSpace(string(b))
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("viewer never ran")
	return ""
}

func TestTerminalUnsetFallsBackToSystemTerminal(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS has no x-terminal-emulator fallback")
	}
	out := fakeBin(t, "x-terminal-emulator")
	t.Setenv("TERMINAL", "")
	if err := Note("command", "$TERMINAL -e nvim {path}", "", "/v/a b.md"); err != nil {
		t.Fatal(err)
	}
	if got := args(t, out); got != "-e\nnvim\n/v/a b.md" {
		t.Fatalf("args %q", got)
	}
}

func TestTerminalUnsetAndNoneFoundNamesTheVariable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("TERMINAL", "")
	err := Note("command", "$TERMINAL -e nvim {path}", "", "/v/a.md")
	if err == nil || !strings.Contains(err.Error(), "$TERMINAL") {
		t.Fatalf("got %v, want an error naming $TERMINAL", err)
	}
}

func TestGUIViewerRunsAsIs(t *testing.T) {
	out := fakeBin(t, "code")
	t.Setenv("TERMINAL", "")
	if err := Note("command", "code {path}", "", "/v/a b.md"); err != nil {
		t.Fatal(err)
	}
	if got := args(t, out); got != "/v/a b.md" {
		t.Fatalf("args %q", got)
	}
}
