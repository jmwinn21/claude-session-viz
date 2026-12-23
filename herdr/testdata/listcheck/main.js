// Sessions tab render cost, run by herdr/graph_test.go through `herdr-app check`; reports the
// first frame's time by throwing. Made-up sessions, more than the list shows.
import Csviz from "./csviz.js";

const STEP = "pan"; // graph_test.go rewrites it; this check has one step

export default class ListCheck extends Csviz {
  init(props, cx) {
    super.init(props, cx);
    const byDay = Array.from({ length: 365 }, (_, i) => ({ Key: new Date(Date.UTC(2026, 0, 1 + i)).toISOString().slice(0, 10), Sessions: i % 7 }));
    const sessions = Array.from({ length: 600 }, (_, i) => ({
      id: `s${i}`, title: `Made-up session ${i} about a parser and its tests`, project: `/home/u/code/proj${i % 9}`,
      start: `2026-12-${String(1 + (i % 28)).padStart(2, "0")} 10:00`, model: "claude-opus-5-5", harness: i % 4 ? "claude" : "opencode",
      skills: ["debug"], task: "debug", tasks: ["debug"], cost: i / 3, durationSec: 600, errors: i % 5, tools: 40, notes: i % 3,
    }));
    Object.assign(this, { sessions, stats: { sync: { Parsed: 0 }, byDay }, tab: "Sessions" });
  }
  render(cx) {
    const t0 = Date.now();
    super.render(cx);
    throw new Error(`listcheck list=${Date.now() - t0}`);
  }
}
