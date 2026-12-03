// Graph view render cost, run by herdr/graph_test.go through `herdr-app check`. Herdr interrupts a
// render that runs past its budget (50 ms); this times a pan frame and reports it by throwing.
// The graph is made up, sized like a real archive: 806 nodes, 3615 edges.
import Csviz from "./csviz.js";

function fakeGraph() {
  let seed = 1;
  const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  const nodes = [], edges = [], byId = {};
  const add = (type, n) => Array.from({ length: n }, (_, i) => {
    const d = { id: `${type}:${i}`, type, label: `${type} ${i}`, cost: rnd() * 30, x: rnd() * 1000 - 500, y: rnd() * 1000 - 500 };
    nodes.push(d); byId[d.id] = d; return d.id;
  });
  const ses = add("session", 223), notes = add("note", 368), topics = add("topic", 168), projs = add("project", 47);
  const pick = (a) => a[Math.floor(rnd() * a.length)];
  const link = (n, from, to, kind) => { for (let i = 0; i < n; i++) edges.push({ s: pick(from), t: pick(to), kind }); };
  for (const s of ses) edges.push({ s, t: pick(projs), kind: "project" });
  link(1271, ses, topics, "topic"); link(1033, notes, notes, "wikilink"); link(666, ses, notes, "related"); link(422, ses, notes, "touched");
  return { nodes, edges, byId };
}

export default class GraphCheck extends Csviz {
  init(props, cx) {
    super.init(props, cx);
    Object.assign(this, { sessions: [], stats: { sync: { Parsed: 0 } }, tab: "Graph", graph: fakeGraph() });
    this.find.set_value("1"); // Find highlights about a third of the graph: the slowest common state
    // check renders once, so the first render (filtering, edge paths) runs here and the timed render
    // is a pan frame, as on every mouse move of a drag
    super.render(cx);
    this.view = { ...this.view, ox: this.view.ox + 5 };
  }
  render(cx) {
    const t0 = Date.now();
    super.render(cx);
    throw new Error(`graphcheck pan=${Date.now() - t0}`);
  }
}
