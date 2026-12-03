// Package herdr holds checks for the Herdr mod in herdr/csviz; it has no Go code of its own.
package herdr

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// Herdr interrupts a mod render that runs past 50 ms ("interrupted ... at paintPath"). A pan frame
// re-renders the graph on every mouse move, so it must cost a fraction of that.
func TestGraphPanFitsRenderBudget(t *testing.T) {
	herdr, err := exec.LookPath("herdr-app")
	if err != nil {
		t.Skip("herdr-app not on PATH")
	}
	dir := t.TempDir()
	for src, dst := range map[string]string{
		"csviz/main.js": "csviz.js", "testdata/graphcheck/main.js": "main.js", "csviz/mod.json": "mod.json",
	} {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, dst), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, _ := exec.Command(herdr, "check", dir).CombinedOutput()
	m := regexp.MustCompile(`graphcheck pan=(\d+)`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("graph render did not finish:\n%s", out)
	}
	pan, _ := strconv.Atoi(string(m[1]))
	t.Logf("pan frame %d ms", pan)
	if pan > 20 {
		t.Errorf("pan frame took %d ms; want at most 20 of Herdr's 50 ms render budget", pan)
	}
}
