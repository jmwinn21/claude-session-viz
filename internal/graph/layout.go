package graph

import "math"

// Layout gives every node an x,y (in -500..500) with a Fruchterman-Reingold force layout, for
// front ends that draw the graph themselves (the herdr mod). Deterministic: same input, same picture.
// ponytail: O(n²) per step, fine to ~2,000 nodes; Barnes-Hut if graphs get bigger.
func Layout(els []Element) {
	idx := map[string]int{}
	var nodes []map[string]any
	var edges [][2]int
	for _, e := range els {
		if _, ok := e.Data["source"]; !ok {
			idx[e.Data["id"].(string)] = len(nodes)
			nodes = append(nodes, e.Data)
		}
	}
	for _, e := range els {
		if s, ok := e.Data["source"].(string); ok {
			edges = append(edges, [2]int{idx[s], idx[e.Data["target"].(string)]})
		}
	}
	n := len(nodes)
	if n == 0 {
		return
	}
	x, y := make([]float64, n), make([]float64, n)
	for i := range nodes { // golden-angle spiral start
		r, a := 10*math.Sqrt(float64(i)), float64(i)*2.399963
		x[i], y[i] = r*math.Cos(a), r*math.Sin(a)
	}
	k := math.Sqrt(1e6 / float64(n))
	dx, dy := make([]float64, n), make([]float64, n)
	for it, t := 0, 100.0; it < 300; it, t = it+1, t*0.985 {
		clear(dx)
		clear(dy)
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				ex, ey := x[i]-x[j], y[i]-y[j]
				d2 := math.Max(ex*ex+ey*ey, 0.01)
				f := k * k / d2
				dx[i], dy[i], dx[j], dy[j] = dx[i]+ex*f, dy[i]+ey*f, dx[j]-ex*f, dy[j]-ey*f
			}
		}
		for _, e := range edges {
			ex, ey := x[e[0]]-x[e[1]], y[e[0]]-y[e[1]]
			f := math.Hypot(ex, ey) / k
			dx[e[0]], dy[e[0]], dx[e[1]], dy[e[1]] = dx[e[0]]-ex*f, dy[e[0]]-ey*f, dx[e[1]]+ex*f, dy[e[1]]+ey*f
		}
		for i := range nodes {
			d := math.Max(math.Hypot(dx[i], dy[i]), 0.01)
			m := math.Min(d, t) / d
			x[i], y[i] = x[i]+dx[i]*m-x[i]*0.01, y[i]+dy[i]*m-y[i]*0.01 // slight pull to centre keeps islands near
		}
	}
	// scale into -500..500
	var mx float64 = 1
	for i := range nodes {
		mx = math.Max(mx, math.Max(math.Abs(x[i]), math.Abs(y[i])))
	}
	for i, d := range nodes {
		d["x"], d["y"] = math.Round(x[i]*500/mx), math.Round(y[i]*500/mx)
	}
}
