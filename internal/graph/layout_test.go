package graph

import (
	"math"
	"testing"
)

func TestLayout(t *testing.T) {
	n := func(id string) Element { return Element{map[string]any{"id": id}} }
	e := func(s, d string) Element { return Element{map[string]any{"id": s + d, "source": s, "target": d}} }
	els := []Element{n("a"), n("b"), n("c"), n("d"), e("a", "b"), e("c", "d")}
	Layout(els)
	pos := func(i int) (float64, float64) { return els[i].Data["x"].(float64), els[i].Data["y"].(float64) }
	ax, ay := pos(0)
	bx, by := pos(1)
	cx, cy := pos(2)
	for _, v := range []float64{ax, ay, bx, by, cx, cy} {
		if math.IsNaN(v) || math.Abs(v) > 500 {
			t.Fatalf("position out of range: %v", v)
		}
	}
	if math.Hypot(ax-bx, ay-by) >= math.Hypot(ax-cx, ay-cy) {
		t.Errorf("linked a-b should sit closer than unlinked a-c")
	}
}
