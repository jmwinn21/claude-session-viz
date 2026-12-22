// Graph view render cost, run by herdr/graph_test.go through `herdr-app check`. Herdr interrupts a
// render that runs past its budget (50 ms); this times the frame after one STEP and reports it by
// throwing. graph_test.go rewrites STEP.
// The edges, nodes and Find layers are retained views, rebuilt off the pan/zoom frame; a layer's name
// as STEP times its rebuild, which Herdr budgets the same way.
// The graph is made up, sized like a real archive: 806 nodes, 3615 edges.
import Csviz, { indexGraph } from "./csviz.js";

const STEP = "pan";
const STEPS = {
  pan: (v) => { v.view = { ...v.view, ox: v.view.ox + 5 }; }, // every mouse move of a drag
  zoom: (v) => { v.view = { ...v.view, s: v.view.s * 1.1 }; }, // every wheel tick
  find: (v) => v.find.set_value("12"), // every keystroke in Find
  filter: (v) => v.kinds.delete("related"), // turning an edge type off (the paths are built after it)
  edges: () => {}, // reports how many shown edges the edge path misses or draws twice
  // GraphEdges, GraphNodes, GraphLit: report the rebuild of that retained layer
  // paths: reports 1 if the frame's tasks update no layer before their first await
};

function fakeGraph() {
  let seed = 1;
  const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  const els = [];
  const add = (type, n) => Array.from({ length: n }, (_, i) => {
    const id = `${type}:${i}`;
    els.push({ data: { id, type, label: `${type} ${i}`, cost: rnd() * 30, x: rnd() * 1000 - 500, y: rnd() * 1000 - 500 } });
    return id;
  });
  const ses = add("session", 223), notes = add("note", 368), topics = add("topic", 168), projs = add("project", 47);
  const pick = (a) => a[Math.floor(rnd() * a.length)];
  const link = (n, from, to, kind) => { for (let i = 0; i < n; i++) els.push({ data: { source: pick(from), target: pick(to), kind } }); };
  for (const s of ses) els.push({ data: { source: s, target: pick(projs), kind: "project" } });
  link(1271, ses, topics, "topic"); link(1033, notes, notes, "wikilink"); link(666, ses, notes, "related"); link(422, ses, notes, "touched");
  return indexGraph(els);
}

export default class GraphCheck extends Csviz {
  init(props, cx) {
    super.init(props, cx);
    Object.assign(this, { sessions: [], stats: { sync: { Parsed: 0 } }, tab: "Graph", graph: fakeGraph() });
    this.find.set_value("1"); // Find highlights about a third of the graph: the slowest common state
    // check renders once, and Herdr takes element callbacks only while a render runs, so the
    // first frame's work (filtering, then the edge paths a task builds after it) is done here
    this.graphScene();
    this.buildPaths();
    STEPS[STEP]?.(this);
  }
  render(cx) {
    if (STEP === "edges") throw new Error(`graphcheck edges=${this.edgesOff()}`);
    if (STEP === "paths") {
      // A spawned task's body starts inside the render that spawns it, where Herdr refuses to
      // update another view and the task dies silently (the edge lines never showed). Run each
      // body's synchronous start, with a sleep that never ends, and fail if it updates a layer.
      const bodies = [], fake = new Proxy(cx, { get: (o, k) => k === "spawn" ? (b) => bodies.push(b) : typeof o[k] === "function" ? o[k].bind(o) : o[k] });
      this.scene = null; this.layerKey = this.litKey = null;
      super.render(fake);
      let early = 0;
      const tcx = { sleep: () => new Promise(() => {}), notify: () => early++ };
      for (const v of Object.values(this.layers)) v.set_props = () => early++;
      bodies.forEach((b) => b(tcx));
      throw new Error(`graphcheck paths=${bodies.length && !early ? 1 : 0}`);
    }
    if (this.layers[STEP]) {
      const t0 = Date.now();
      this.layers[STEP].render(cx);
      throw new Error(`graphcheck ${STEP}=${Date.now() - t0}`);
    }
    const t0 = Date.now();
    super.render(cx);
    throw new Error(`graphcheck ${STEP}=${Date.now() - t0}`);
  }
  // edgesOff compares the segments in the path of every shown edge with the edges themselves
  edgesOff() {
    const sc = this.scene, xy = this.graph.xy, count = new Map();
    const add = (a, b, n) => { const k = [a, b].sort().join(" "); count.set(k, (count.get(k) || 0) + n); };
    for (const e of sc.shownEdges) add(String(xy[e.s]), String(xy[e.t]), 1);
    let at;
    for (const [c, x, y] of sc.all.commands) { if (c === "line_to") add(at, `${x},${y}`, -1); at = `${x},${y}`; }
    return [...count.values()].reduce((n, v) => n + Math.abs(v), 0);
  }
}
