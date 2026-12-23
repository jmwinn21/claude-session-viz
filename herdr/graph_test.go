// Package herdr holds checks for the Herdr mod in herdr/csviz; it has no Go code of its own.
package herdr

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// Herdr interrupts a mod render that runs past 50 ms ("interrupted ... at paintPath"). The graph
// re-renders on every mouse move of a drag, wheel tick and Find keystroke, so each of those frames
// must cost a fraction of that.
func TestGraphPanFitsRenderBudget(t *testing.T)  { checkGraphFrame(t, "pan") }
func TestGraphZoomFitsRenderBudget(t *testing.T) { checkGraphFrame(t, "zoom") }
func TestGraphFindFitsRenderBudget(t *testing.T) { checkGraphFrame(t, "find") }

// Turning an edge type, node type or Min links on or off refilters the graph in the frame (the
// paths follow in a task). A click, not a stream of frames, so it gets the layers' limit.
func TestGraphFilterFitsRenderBudget(t *testing.T) {
	ms := graphCheck(t, "filter")
	t.Logf("filter frame %d ms", ms)
	if ms > 35 {
		t.Errorf("filter frame took %d ms; want at most 35 of Herdr's 50 ms render budget", ms)
	}
}

// The retained edge, node and Find layers rebuild when a filter, Find or the selection changes;
// each rebuild is its own render, so it must stay well inside the 50 ms budget too.
func TestGraphLayersFitRenderBudget(t *testing.T) {
	for _, layer := range []string{"GraphEdges", "GraphNodes", "GraphHot", "GraphLit"} {
		ms := graphCheck(t, layer)
		t.Logf("%s rebuild %d ms", layer, ms)
		if ms > 35 {
			t.Errorf("%s rebuild took %d ms; want at most 35 of Herdr's 50 ms render budget", layer, ms)
		}
	}
}

// The edge paths are built by tasks the frame spawns. A task body starts inside that render,
// where Herdr refuses to update another view, so it must yield before redrawing a layer:
// otherwise it dies silently and the lines never show.
func TestGraphTasksYieldBeforeRedraw(t *testing.T) {
	if graphCheck(t, "paths") != 1 {
		t.Error("a graph task updates a layer before its first await (or spawned none)")
	}
}

// The edge path chains edges that share a node; it must still draw each shown edge exactly once.
func TestGraphPathDrawsEveryEdgeOnce(t *testing.T) {
	if off := graphCheck(t, "edges"); off != 0 {
		t.Errorf("edge path misses or repeats %d edges", off)
	}
}

func checkGraphFrame(t *testing.T, step string) {
	ms := graphCheck(t, step)
	t.Logf("%s frame %d ms", step, ms)
	if ms > 20 {
		t.Errorf("%s frame took %d ms; want at most 20 of Herdr's 50 ms render budget", step, ms)
	}
}

// graphCheck runs testdata/graphcheck with one step through herdr-app check and returns the number
// it reports.
func graphCheck(t *testing.T, step string) int { return modCheck(t, "graphcheck", step) }

// The Sessions tab renders on launch and on every Herdr state change; a long archive ran it past
// the budget ("This view could not be re-rendered: interrupted ... at list").
func TestSessionsFitRenderBudget(t *testing.T) {
	ms := modCheck(t, "listcheck", "list")
	t.Logf("sessions frame %d ms", ms)
	if ms > 35 {
		t.Errorf("sessions frame took %d ms; want at most 35 of Herdr's 50 ms render budget", ms)
	}
}

// modCheck runs testdata/NAME with one step through herdr-app check and returns the number it
// reports as "NAME step=N".
func modCheck(t *testing.T, name, step string) int {
	herdr, err := exec.LookPath("herdr-app")
	if err != nil {
		t.Skip("herdr-app not on PATH")
	}
	dir := t.TempDir()
	for src, dst := range map[string]string{
		"csviz/main.js": "csviz.js", "testdata/" + name + "/main.js": "main.js", "csviz/mod.json": "mod.json",
	} {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if dst == "main.js" {
			b = bytes.Replace(b, []byte(`const STEP = "pan";`), []byte(`const STEP = "`+step+`";`), 1)
		}
		if err := os.WriteFile(filepath.Join(dir, dst), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, _ := exec.Command(herdr, "check", dir).CombinedOutput()
	m := regexp.MustCompile(name + ` ` + step + `=(\d+)`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("%s render did not finish:\n%s", name, out)
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}
