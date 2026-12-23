package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/viewport"
)

// A table's header stays on the viewport's top line while its rows scroll, and lets go once the
// table has scrolled past.
func TestStickyHeader(t *testing.T) {
	u := &ui{vp: viewport.New(40, 3)}
	c := head("Tool  Calls") + "\nRead 1\nEdit 2\nBash 3\nGrep 4\n\nnext section\na\nb\nc"
	u.setLines(c)
	first := func() string { return strings.SplitN(u.sticky(), "\n", 2)[0] }
	u.vp.SetYOffset(2)
	if !strings.Contains(first(), "Tool") {
		t.Fatalf("scrolled into the table, top line %q", first())
	}
	u.vp.SetYOffset(6)
	if strings.Contains(first(), "Tool") {
		t.Fatalf("past the table, top line %q", first())
	}
}
