// csviz in Herdr: your Claude Code sessions, their cost, tools and the vault notes they link to.
// Data comes from the csviz program (`csviz json ...`), so the TUI, the desktop app and this mod
// read the same archive and the same vault list (~/.config/csviz/config.toml).
//   Open: command palette → "Claude sessions (csviz)", or herdr-app do tab.new --mod csviz

import { View, div, PathBuilder } from "gpui-kit";
import { v_flex, h_flex, InputState, Input } from "gpui-base";
import { exec, theme, settings, run, pickFolder, checking, props as hprops } from "herdr";

const TABS = ["Sessions", "Session", "Live", "Cost", "Tools", "Explore", "Insights", "Graph", "Settings"];
// on: whether Settings shows a feature (config.toml hide = [...]); a hidden view drops its tab
const on = (id) => !(prefs.hide || []).includes(id);
const tabOn = (name) => on("view." + name.toLowerCase());
const VIEWERS = [["VS Code", "code {path}"], ["Neovim in a terminal", "$TERMINAL -e nvim {path}"], ["Emacs", "emacsclient -n {path}"], ["Zed", "zed {path}"]];
const DEBUG = [["import", "Session import"], ["vault", "Vault indexing"], ["links", "Note links per session"], ["api", "API requests"]];
const KINDS = [["touched", "Touched"], ["related", "Topic match"], ["wikilink", "Wikilinks"]];
const TYPES = [["session", "Sessions, sized by cost"], ["note", "Vault notes"], ["topic", "Topics"], ["project", "Projects"]];

const usd = (n) => "$" + (n ?? 0).toFixed(2);
const dur = (s) => (s < 60 ? Math.round(s) + "s" : s < 3600 ? Math.round(s / 60) + "m" : (s / 3600).toFixed(1) + "h");
const tok = (n) => (n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e3 ? Math.round(n / 1e3) + "k" : String(n));
const base = (p) => String(p ?? "").split("/").filter(Boolean).pop() || p;
const ymd = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
const cacheHit = (u) => (u.CacheRead || 0) / ((u.Input || 0) + (u.CacheRead || 0) + (u.CacheWrite5m || 0) + (u.CacheWrite1h || 0) || 1);
// burn: a live session's average spend per hour so far
const burn = (r) => { const h = (Date.now() - Date.parse(r.start.replace(" ", "T"))) / 3.6e6; return h > 0.05 && r.cost > 0 ? `   ${usd(r.cost / h)}/hour` : ""; };
const plural = (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`;
const hms = (t) => new Date(t).toTimeString().slice(0, 8);

// SHELP: hover text for the Session view, what each figure means and how it is worked out.
// The browser UI has the same list (internal/web/assets/app.js); change both.
const SHELP = {
  harness: 'The coding harness the session ran in: Claude Code, OpenCode or pi. Filter the list with its name, e.g. opencode',
  machine: 'The machine the session ran on. This server\'s own sessions have no tag; peer servers (config.toml peers) show their short host name, e.g. homelab',
  project: 'The folder the harness ran in, or the project set by hand in this view (Project box), which every import keeps',
  start: 'When the first message of the session was written',
  duration: 'Time from the first message to the last, idle time included',
  cost: 'Estimated API price: tokens of every turn, subagents included, times the model\'s price per million tokens. Models with no known price count the cost the harness reported (OpenCode, pi), or $0',
  tokens: 'Every token billed: input + output + cache writes + cache reads, subagents included',
  cache: 'Cache reads ÷ all input (new input + cache reads + cache writes). Cache reads cost about a tenth of new input, so higher is cheaper',
  resume: 'Command that reopens this session in its harness, from its folder',
  context: 'Tokens sent to the model on each turn (input + cache reads + cache writes): how full the context window was. Main session only',
  costLine: 'Running total of the main session\'s turns. Subagent turns are left out, so it can end below the cost above',
  replay: 'Drag to rewind: the timeline and chart stop at that moment',
  turns: 'A turn is one model reply. Counts and cost here are the main session\'s turns up to that moment',
  tools: 'Show every tool call (Read, Bash, Edit…) between the prompts; failed ones are red',
  pcost: 'Cost of every turn from this prompt to the next one, subagents included',
  tdur: 'How long the tool call took, from the call to its result',
  sub: 'A subagent the session started: its own prompts and tool calls. Click to open',
  notes: 'Vault notes linked to this session, touched first',
  read: 'Touched: a Read tool call in this session opened this note',
  edited: 'Touched: this session edited this note',
  written: 'Touched: this session wrote this note',
  mentioned: 'Touched: a tool call (search, Bash…) named this note’s path without reading or changing it',
  related: 'Topic match: the note’s title, an alias or its tags appear in the session title or first 20 prompts. Title or alias scores 3, each tag 1; 3 or more links it. A guess, not proof',
  topics: 'Tags (#) and folders (/) of the linked notes',
  relatedSessions: 'Other sessions linked to the same notes, most shared notes first',
  task: 'Task type from tasks.toml: a skill it ran scores 3, its project 2, a type\'s word in the title 2, in the first 3 prompts 1. The highest score of 2 or more wins; a type set by hand wins over all of it. Filter with task:<id>',
};
const tipped = (id, key, text) => div().id(id).tooltip(SHELP[key]).child(text);

// Harness names for display and filtering (summary.harness is "claude", "opencode" or "pi").
const HARNESS = { claude: "Claude Code", opencode: "OpenCode", pi: "pi" };

// Settings from config.toml (theme, palette), shared with the desktop app and browser view.
let prefs = {};
const isDark = () => prefs.theme === "dark" || (prefs.theme !== "light" && !!settings()?.dark);
const palName = () => (prefs.palette === "omatic" ? "omatic" : "csviz");

// Node types and the heatmap ramp, light and dark steps. Omatic comes from the omatic-light/dark btop themes.
const PAL = {
  csviz: {
    light: { session: "#257de0", note: "#f47230", topic: "#00b894", project: "#8a8a8a", ramp: ["#b6d5f8", "#6aabf1", "#257de0", "#1757ac"] },
    dark: { session: "#338ced", note: "#e76624", topic: "#00a888", project: "#8a8a8a", ramp: ["#0f4a96", "#2370cd", "#519ced", "#9dc8f7"] },
  },
  omatic: {
    light: { session: "#0d5fa4", note: "#8b5e00", topic: "#2e7d32", project: "#757575", ramp: ["#b5d3ee", "#5fa0d8", "#0d5fa4", "#03234d"] },
    dark: { session: "#5bc2e7", note: "#ffb11c", topic: "#5fb886", project: "#7c8da6", ramp: ["#0a4275", "#1f7fb8", "#41b6e6", "#a6e1f5"] },
  },
};
const pal = () => PAL[palName()][isDark() ? "dark" : "light"];

// UI colours when the theme is forced or the palette is Omatic; otherwise Herdr's own theme.
const LOOKS = {
  csviz: {
    light: { surface: "#eef1f4", background: "#ffffff", raised: "#ffffff", chrome: "#e4e8ed", foreground: "#1a1d22", muted: "#4a515c", dim: "#5b6270", border: "#d5dae1", input: "#d5dae1", hover: "#e4e8ed", selected: "#d5dae1", accent: "#257de0", blocked: "#c8333a", canvas: "#f7f9fb" },
    dark: { surface: "#1c2027", background: "#242932", raised: "#242932", chrome: "#242932", foreground: "#e9ecf0", muted: "#b4bcc8", dim: "#9aa3b0", border: "#343a45", input: "#343a45", hover: "#2c323c", selected: "#343a45", accent: "#519ced", blocked: "#eb6263", canvas: "#20252d" },
  },
  omatic: {
    light: { surface: "#f3f6f9", background: "#ffffff", raised: "#ffffff", chrome: "#ffffff", foreground: "#03234d", muted: "#404040", dim: "#5f6b7a", border: "#dce3ea", input: "#dce3ea", hover: "#dce7f2", selected: "#dce7f2", accent: "#0d5fa4", blocked: "#a00215", canvas: "#f8fafc" },
    dark: { surface: "#03234d", background: "#072d5c", raised: "#072d5c", chrome: "#072d5c", foreground: "#ececec", muted: "#c3cdd9", dim: "#9aabc2", border: "#0a4275", input: "#0a4275", hover: "#0a3a6b", selected: "#0a4275", accent: "#5bc2e7", blocked: "#ff7a88", canvas: "#042958" },
  },
};
const look = () => (prefs.palette === "omatic" || prefs.theme === "light" || prefs.theme === "dark"
  ? { ...theme(), ...LOOKS[palName()][isDark() ? "dark" : "light"] } : theme());

export default class Csviz extends View {
  init(props, cx) {
    props = { ...(props || {}), ...(hprops() || {}) }; // init's argument can be empty; props() has them
    this.tab = TABS.includes(props?.tab) ? props.tab : "Sessions"; // props.tab opens a view directly
    this.hits = {}; this.hitsFor = ""; // prompt search: session id -> matching prompt excerpts
    this.bin = localStorage.getItem("bin") || "csviz";
    this.kinds = new Set(KINDS.map((k) => k[0]));
    // the graph's edges and nodes are retained views, rebuilt only when what they show changes
    this.gEdges = cx.new(GraphEdges, { owner: this }); this.gNodes = cx.new(GraphNodes, { owner: this }); this.gHot = cx.new(GraphHot, { owner: this }); this.gLit = cx.new(GraphLit, { owner: this });
    this.cmp = []; this.cmpData = null; this.laneDays = 0; // Explore: sessions to compare, swimlane range (0 = all)
    this.types = new Set(TYPES.map((k) => k[0])); // node types shown in the graph
    this.minLinks = 2; this.labels = "some"; this.quiet = false; // graph noise controls, as in the desktop UI
    this.view = { ox: 0, oy: 0, s: 1 };
    this.size = { width: 800, height: 600 };
    this.filter = InputState.new({ placeholder: "Filter by title, project or date; Enter also searches your prompts" });
    this.filter.on("change", (_e, cx) => cx.notify());
    this.filter.on("submit", (_e, cx) => this.search(cx));
    // the header's date range, YYYY-MM-DD; Enter applies it to every view but Session, Live and Settings
    this.from = InputState.new({ placeholder: "From YYYY-MM-DD" });
    this.to = InputState.new({ placeholder: "To YYYY-MM-DD" });
    for (const f of [this.from, this.to]) f.on("submit", (_e, cx) => this.applyRange(cx));
    this.range = "";
    this.find = InputState.new({ placeholder: "Find in graph" });
    this.find.on("change", (_e, cx) => cx.notify());
    this.viewerCmd = InputState.new({ placeholder: "code {path}" });
    this.viewerCmd.on("submit", (_e, cx) => this.save({ viewer_cmd: this.viewerCmd.value().trim() }, cx));
    this.vaultPath = InputState.new({ placeholder: "Vault folder, e.g. ~/work-vault" });
    this.vaultPath.on("submit", (_e, cx) => this.addVault(this.vaultPath.value(), cx));
    this.fontName = InputState.new({ placeholder: "Or a font on this machine, e.g. Inter" });
    this.fontName.on("submit", (_e, cx) => this.saveFont(cx));
    this.skills = InputState.new({ placeholder: "e.g. daily-brief, morning" });
    this.skills.on("submit", (_e, cx) => this.saveSkills(cx));
    this.projects = InputState.new({ placeholder: "~/.claude/projects" });
    this.projects.on("submit", (_e, cx) => this.save({ projects: this.projects.value().trim() }, cx));
    // task types: words for a session's hand-set type, and the fields of the type being edited
    this.twords = InputState.new({ placeholder: "Words that should have matched, e.g. traceback" });
    this.pfield = InputState.new({ placeholder: "Project folder, e.g. ~/code/app" }); // the open session's project, saved on enter
    this.pfield.on("submit", (_e, cx) => this.setProject(this.pfield.value(), cx));
    this.tt = Object.fromEntries(["id", "label", "broader", "alt", "skills", "projects"].map((k) => [k, InputState.new({ placeholder: k === "alt" ? "words, separated by commas" : k })]));
    this.ttEdit = null; // index in prefs.taskTypes, -1 for a new type, null for none
    this.binPath = InputState.new({ placeholder: "Full path to csviz" });
    this.binPath.on("submit", (_e, cx) => { this.bin = this.binPath.value().trim() || "csviz"; localStorage.setItem("bin", this.bin); this.load(cx); });
    if (checking()) return;
    this.load(cx);
    if (props.session) this.openSession(props.session, cx); // props.session opens one session
    if (this.tab === "Live") this.pollLive(cx);
  }

  async csviz(args) {
    const r = await exec(this.bin, args, { timeout: 120000 });
    if (r.code !== 0) throw new Error((r.stderr || r.stdout).trim() || `csviz exited ${r.code}`);
    return r.stdout;
  }

  // rng appends the applied date range to an API path
  rng(p) { return this.range ? p + (p.includes("?") ? "&" : "?") + this.range : p; }

  applyRange(cx) {
    const d = [this.from.value().trim(), this.to.value().trim()];
    if (d.some((x) => x && !/^\d{4}-\d{2}-\d{2}$/.test(x))) { this.rangeErr = "Dates look like 2026-01-31"; cx.notify(); return; }
    this.rangeErr = null;
    const r = [["from", d[0]], ["to", d[1]]].filter(([, v]) => v).map(([k, v]) => `${k}=${v}`).join("&");
    if (r === this.range) return;
    this.range = r; this.hitsFor = "";
    this.load(cx);
  }

  clearFilters(cx) {
    for (const f of [this.from, this.to, this.filter, this.find]) f.set_value("");
    this.rangeErr = null; this.hitsFor = "";
    if (this.range) { this.range = ""; this.load(cx); } else cx.notify();
  }

  load(cx) {
    this.loading = true;
    this.error = null;
    cx.spawn(async (cx) => {
      try {
        const [sessions, stats, graph, prefsNow] = JSON.parse(await this.csviz(["json", this.rng("/api/sessions"), this.rng("/api/stats"), this.rng("/api/graph?layout=1"), "/api/settings"]));
        Object.assign(this, { sessions, stats, graph: indexGraph(graph), missing: false });
        this.useSettings(prefsNow);
      } catch (e) {
        this.missing = /ENOENT|not found|No such file|cannot start|spawn/i.test(String(e.message));
        this.error = String(e.message);
      }
      this.loading = false;
      cx.notify();
    });
  }

  openSession(id, cx) {
    this.tab = "Session";
    this.detail = null;
    this.noteNotice = "";
    this.tl = { limit: 150, open: new Set(), tools: false, replay: 1, // replay: 0..1 of the session's time span
      showTools: (cx) => { this.tl.tools = !this.tl.tools; cx.notify(); },
      toggle: (id, cx) => { this.tl.open.has(id) ? this.tl.open.delete(id) : this.tl.open.add(id); cx.notify(); },
      more: (cx) => { this.tl.limit += 150; cx.notify(); } };
    cx.notify();
    cx.spawn(async (cx) => {
      try { this.detail = JSON.parse(await this.csviz(["json", "/api/session?id=" + encodeURIComponent(id)])); this.pfield.set_value(this.detail.summary.project); }
      catch (e) { this.detail = { error: String(e.message) }; }
      cx.notify();
    });
  }

  // opens a note with the viewer chosen in Settings (Obsidian, the system app or a command)
  openNote(id, cx) {
    cx.spawn(async (cx) => {
      try { await this.csviz(["open", id]); } catch (e) { this.notice = "Could not open note: " + String(e.message).replace(/^csviz: /, ""); cx.notify(); }
    });
  }

  search(cx) {
    const q = this.filter.value().trim().toLowerCase();
    if (q.length < 3) return;
    cx.spawn(async (cx) => {
      try {
        const r = JSON.parse(await this.csviz(["json", this.rng("/api/search?q=" + encodeURIComponent(q))]));
        this.hits = Object.fromEntries(r.map((h) => [h.id, h.snippets || []])); this.hitsFor = q;
      } catch (e) { this.notice = "Search failed: " + String(e.message); }
      cx.notify();
    });
  }

  // Live re-reads /api/live every 3 s while its tab is open; `csviz json /api/live` skips the import, so it is cheap
  pollLive(cx) {
    if (this.polling) return;
    this.polling = true;
    cx.spawn(async (cx) => {
      while (this.tab === "Live") {
        try { this.live = JSON.parse(await this.csviz(["json", "/api/live"])); this.liveErr = null; } catch (e) { this.liveErr = String(e.message); }
        cx.notify();
        await cx.sleep(3000);
      }
      this.polling = false;
    });
  }

  useSettings(s) {
    this.prefs = prefs = s;
    this.skills.set_value(s.ignore_skills.join(", "));
    this.viewerCmd.set_value(s.viewer_cmd || "");
    this.projects.set_value(s.projects);
    this.fontName.set_value(FONTS.some(([v]) => v === s.font) ? "" : s.font || "");
  }

  saveFont(cx) { const f = this.fontName.value().trim(); if (f) this.save({ font: f }, cx); }

  // save writes settings with `csviz set`. Theme and colours apply at once; the rest re-imports.
  save(body, cx) {
    const quick = Object.keys(body).every((k) => ["theme", "palette", "font", "viewer", "viewer_cmd", "debug", "hide"].includes(k));
    if (quick) prefs = this.prefs = { ...this.prefs, ...body };
    this.notice = quick ? "" : "Saving and re-reading your notes…";
    cx.notify();
    cx.spawn(async (cx) => {
      try { this.useSettings(JSON.parse(await this.csviz(["set", JSON.stringify(body)]))); this.notice = quick ? "" : "Saved."; }
      catch (e) { this.notice = "Not saved: " + String(e.message).replace(/^csviz: /, ""); }
      if (quick) cx.notify(); else this.load(cx);
    });
  }

  addVault(path, cx) {
    path = String(path ?? "").trim();
    if (path) this.save({ vaults: [...this.prefs.vaults.map((v) => v.path), path] }, cx);
    this.vaultPath.set_value("");
  }

  removeVault(path, cx) { this.save({ vaults: this.prefs.vaults.map((v) => v.path).filter((p) => p !== path) }, cx); }

  saveSkills(cx) { this.save({ ignore_skills: this.skills.value().split(",") }, cx); }

  // setProject corrects the open session's project ("" = back to the folder it ran in); config.toml
  // keeps it, so every import applies it again.
  setProject(project, cx) {
    const id = this.detail?.summary?.id;
    this.projNotice = "Saving…";
    cx.notify();
    cx.spawn(async (cx) => {
      try { this.useSettings(JSON.parse(await this.csviz(["set", JSON.stringify({ project_override: { session: id, project: project.trim() } })]))); this.projNotice = ""; }
      catch (e) { this.projNotice = "Not saved: " + String(e.message).replace(/^csviz: /, ""); }
      this.load(cx);
      this.openSession(id, cx);
    });
  }

  // setTask sets the open session's type by hand ("" = back to the rules), adding the typed words
  // to that type, then reloads the session so its new type and the rules' verdict show.
  setTask(type, cx) {
    const id = this.detail?.summary?.id, add_words = type ? this.twords.value().split(",") : [];
    this.taskNotice = "Saving…";
    cx.notify();
    cx.spawn(async (cx) => {
      try { this.useSettings(JSON.parse(await this.csviz(["set", JSON.stringify({ task_override: { session: id, type, add_words } })]))); this.taskNotice = ""; this.twords.set_value(""); }
      catch (e) { this.taskNotice = "Not saved: " + String(e.message).replace(/^csviz: /, ""); }
      this.load(cx);
      this.openSession(id, cx);
    });
  }

  // askBtn opens a Herdr tab running `csviz ask AREA [ID]`: Claude Code reads that view's data and
  // suggests improvements.
  askBtn(area, id, folder, label = "Ask Claude for improvements") {
    return btn(`ask-${area}`, label, false, () => run("tab.new", { name: `Ask Claude: ${area}`, ...(folder ? { folder } : {}), argv: [this.bin, "ask", area, ...(id ? [id] : [])] }))
      .tooltip(area.includes(".") ? "Open a tab with Claude Code reading this section's data alone and asking how to improve it"
        : "Open a tab with Claude Code reading this view's data (written to a file) and asking for 3 to 5 concrete improvements: a CLAUDE.md line, a skill, a permission rule, a model choice");
  }

  // askHead: a section heading with an Ask Claude button for that section's data (area: its feature id)
  askHead(area, text, tip) {
    return h_flex().gap(10).items_end().children([head3(text, tip), div().pb(2).child(this.askBtn(area, "", "", "Ask Claude"))]);
  }

  // saveNote writes the open session as a note in the first vault (csviz note ID).
  saveNote(id, cx) {
    this.noteNotice = "Saving…";
    cx.notify();
    cx.spawn(async (cx) => {
      try { this.noteNotice = "Saved: " + (await this.csviz(["note", id])).trim().replace(/^wrote /, ""); }
      catch (e) { this.noteNotice = "Not saved: " + String(e.message).replace(/^csviz: /, ""); }
      cx.notify();
    });
  }

  // editType loads a task type into the edit fields (-1: a new, empty one).
  editType(i, cx) {
    const x = this.prefs.taskTypes[i] || {};
    for (const [k, st] of Object.entries(this.tt)) st.set_value(Array.isArray(x[k]) ? x[k].join(", ") : x[k] || "");
    this.ttEdit = this.ttEdit === i ? null : i;
    this.ttCert = !!x.certified;
    cx.notify();
  }

  // saveTypes sends the whole list: the edited type put back (or appended), or one deleted.
  saveTypes(del, cx) {
    const list = (v) => v.split(",").map((w) => w.trim()).filter(Boolean), i = this.ttEdit, types = [...this.prefs.taskTypes], renames = {};
    if (del) types.splice(i, 1);
    else {
      const v = (k) => this.tt[k].value().trim();
      const x = { id: v("id"), label: v("label"), broader: v("broader"), alt: list(v("alt")), skills: list(v("skills")), projects: list(v("projects")), certified: this.ttCert };
      if (i >= 0 && types[i].id !== x.id) renames[types[i].id] = x.id;
      if (i >= 0) types[i] = x; else types.push(x);
    }
    this.ttEdit = null;
    this.save({ task_types: { types, renames } }, cx);
  }

  render(cx) {
    const t = look();
    const head = h_flex().gap(2).px(12).py(6).items_center().border_b(1).border_color(t.border).bg(t.chrome).flex_none().children([
      ...TABS.filter(tabOn).map((name) => btn(`tab-${name}`, name, this.tab === name, (_e, cx) => { this.tab = name; if (name === "Live") this.pollLive(cx); cx.notify(); })),
      div().flex_1(),
      ...(["Session", "Live", "Settings"].includes(this.tab) ? [] : [
        div().w(130).child(field(t, this.from)), div().w(130).child(field(t, this.to)),
        btn("clear", "Clear filters", !!this.range, (_e, cx) => this.clearFilters(cx)),
        ...(on("range.presets") ? PRESETS.map(([l, v]) => btn(`preset-${v}`, l, this.from.value() === presetFrom(v) && !this.to.value(), (_e, cx) => {
          this.from.set_value(presetFrom(v)); this.to.set_value(""); this.applyRange(cx);
        })) : []), div().w(8)]),
      div().text_size(12).text_color(this.rangeErr ? t.blocked : t.dim).pr(8).child(this.rangeErr || (this.loading ? "Importing sessions…" : this.stats ? `${this.sessions.length} sessions${this.range ? " in range" : ""}, ${this.stats.sync.Parsed} new` : "")),
      btn("refresh", "Import new sessions", false, (_e, cx) => this.load(cx)),
    ]);
    let body;
    if (this.missing) body = this.setup(t);
    else if (this.error && !this.sessions) body = empty(t, `csviz failed: ${this.error}`);
    else if (!this.sessions) body = empty(t, "Loading sessions…");
    else body = { Sessions: this.list, Session: this.session, Live: this.liveView, Cost: this.cost, Tools: this.tools, Explore: this.explore, Insights: this.insights, Graph: this.graphView, Settings: this.settingsView }[this.tab].call(this, t, cx);
    const font = prefs.font && !FONTS.some(([v]) => v === prefs.font) ? prefs.font : "";
    return v_flex().id("root").size_full().when(!!font, (d) => d.font_family(font)).bg(t.surface).text_color(t.foreground).text_size(13)
      .on_size_change((size, cx) => { this.size = size; cx.notify(); })
      .child(head).child(div().flex_1().min_h(0).child(body));
  }

  setup(t) {
    return v_flex().p(24).gap(10).max_w(640).children([
      div().text_size(18).font_semibold().child("csviz isn't installed on this machine"),
      div().text_color(t.muted).child("Install it from the csviz repo with `make install` (it goes to ~/.local/bin). Or enter where it is:"),
      field(t, this.binPath),
      this.error ? div().text_size(12).text_color(t.dim).child(this.error) : null,
    ].filter(Boolean));
  }

  // ---- Sessions: summary, heatmap, list

  list(t, cx) {
    const q = this.filter.value().toLowerCase();
    const hits = q && this.hitsFor === q.trim() ? this.hits : {};
    const rows = this.sessions.filter((s) => !q || hits[s.id] || `${s.title} ${s.project} ${s.start} ${s.model} ${s.harness} ${HARNESS[s.harness] || ""} ${s.machine || ""} ${(s.skills || []).join(" ")} ${s.task} ${(s.tasks || []).map((k) => "task:" + k).join(" ")}`.toLowerCase().includes(q));
    const linked = this.sessions.filter((s) => s.notes).length;
    const total = this.sessions.reduce((a, s) => a + s.cost, 0);
    const first = this.sessions.map((s) => s.start).sort()[0];
    return v_flex().id("sessions").size_full().min_h(0).p(20).gap(14).children([
      div().text_size(22).child(`${this.sessions.length} sessions since ${first?.slice(0, 10)}. ${usd(total)} spent, ${linked} linked to your notes.`),
      on("sessions.heatmap") ? heatmap(t, this.stats.byDay || [], (day, cx) => { this.filter.set_value(day); cx.notify(); }) : null,
      field(t, this.filter),
      // ponytail: first 100 rows only, more runs past Herdr's 50 ms render budget; the filter reaches the rest
      grid("srows", ghead(t, [["Start", 118], ["Project", 140], ["Title", 0], on("sessions.task") ? ["Task", 100] : null, on("sessions.model") ? ["Model", 110] : null,
        ["Time", 48, 1], ["Cost", 64, 1], ["Tools", 70, 1], ["Notes", 56, 1]]), rows.slice(0, 100).map((s) =>
        h_flex().id(`s-${s.id}`).gap(14).px(8).py(5).rounded(4).hover((x) => x.bg(t.hover)).cursor_pointer()
          .on_click((_e, cx) => this.openSession(s.id, cx))
          .children([
            div().w(118).flex_none().text_color(t.dim).child(s.start),
            div().w(140).flex_none().truncate().text_color(t.muted).child(base(s.project)),
            v_flex().flex_1().min_w(0).children([div().truncate().child(s.title + (s.archived ? "  (archived)" : "") + (s.harness && s.harness !== "claude" ? `  · ${HARNESS[s.harness] || s.harness}` : "") + (s.machine ? `  · @${s.machine}` : "")),
              on("sessions.model") && s.skills?.length ? div().truncate().text_size(11).text_color(t.muted).child(s.skills.map((k) => "/" + k).join("  ")) : null,
              ...(hits[s.id] || []).slice(0, 2).map((x) => div().truncate().text_size(11).text_color(t.dim).child(x))].filter(Boolean)),
            on("sessions.task") ? div().w(100).flex_none().truncate().text_color(t.muted).child(s.task || "") : null,
            on("sessions.model") ? div().w(110).flex_none().truncate().text_color(t.muted).child((s.model || "").replace(/^claude-/, "")) : null,
            div().w(48).flex_none().text_right().text_color(t.muted).child(dur(s.durationSec)),
            div().w(64).flex_none().text_right().child(usd(s.cost)),
            div().w(70).flex_none().text_right().text_color(s.errors ? t.blocked : t.dim).child(s.errors ? `${s.errors} failed` : plural(s.tools, "tool")),
            div().w(56).flex_none().text_right().text_color(t.dim).child(s.notes ? plural(s.notes, "note") : ""),
          ])), 0),
      rows.length > 100 ? div().text_color(t.dim).child(`Showing 100 of ${rows.length}. Filter to find the rest.`) : null,
      rows.length ? null : empty(t, "No sessions match. Clear the filter to see all."),
    ].filter(Boolean));
  }

  // ---- Session: timeline, notes, topics, related

  session(t, cx) {
    const d = this.detail;
    if (!d) return empty(t, this.tab === "Session" && this.sessions ? "Pick a session on the Sessions tab." : "Loading…");
    if (d.error) return empty(t, d.error);
    const sm = d.summary, s = d.session;
    const side = v_flex().w(280).flex_none().gap(6).children([
      btn("resume", "Resume in a new tab", true, () => run("tab.new", { name: sm.title.slice(0, 30), folder: s.Cwd || s.Project, argv: d.resumeArgv || ["claude", "--resume", s.ID] })).tooltip("Open a Herdr tab in the session's folder running its harness's resume command, to carry on where it stopped"),
      btn("savenote", "Save as a vault note", false, (_e, cx) => this.saveNote(sm.id, cx)).tooltip("Write this session (prompts with their cost, task type, linked notes) as a Markdown note in your first vault's csviz/sessions folder"),
      this.askBtn("session", sm.id, s.Cwd || s.Project),
      this.noteNotice ? div().text_size(11).text_color(t.muted).child(this.noteNotice) : null,
      on("view.explore") && on("explore.compare") ? btn("cmp-add", this.cmp.includes(sm.id) ? "In compare" : `Compare (${this.cmp.length}/2)`, this.cmp.includes(sm.id), (_e, cx) => this.addCompare(sm.id, cx)).tooltip("Pick two sessions to see side by side on the Explore tab") : null,
      head3("Project", SHELP.project),
      s.Cwd ? div().text_size(11).text_color(t.dim).child("Set by hand; ran in " + s.Cwd) : null,
      field(t, this.pfield),
      h_flex().gap(4).children([btn("proj-save", "Save project", false, (_e, cx) => this.setProject(this.pfield.value(), cx)),
        s.Cwd ? btn("proj-reset", "Back to the folder it ran in", false, (_e, cx) => this.setProject("", cx)) : null].filter(Boolean)),
      this.projNotice ? div().text_size(11).text_color(t.muted).child(this.projNotice) : null,
      ...(on("sessions.task") ? [head3("Task", SHELP.task), d.task?.why?.length
        ? v_flex().children([div().child(d.task.label), div().text_size(11).text_color(t.dim).child(d.task.why.join(", ")),
          d.task.byHand ? div().text_size(11).text_color(t.dim).child(`The rules said: ${d.task.auto ? `${d.task.auto} (${(d.task.autoWhy || []).join(", ")})` : "no type"}`) : null,
          d.task.also.length ? div().text_size(11).text_color(t.dim).child("Also: " + d.task.also.join(", ")) : null].filter(Boolean))
        : div().text_color(t.dim).child("No task type matched"),
        div().text_size(11).text_color(t.dim).child("Set it by hand; typed words are added to the type picked:"),
        field(t, this.twords),
        h_flex().gap(4).flex_wrap().children([btn("tt-auto", "By the rules", !d.task?.byHand, (_e, cx) => this.setTask("", cx)),
          ...(d.task?.types || []).map((x) => btn(`tt-${x.id}`, x.label || x.id, d.task.byHand && d.task.primary === x.id, (_e, cx) => this.setTask(x.id, cx)))]),
        this.taskNotice ? div().text_size(11).text_color(t.muted).child(this.taskNotice) : null] : []),
      head3("Vault notes", SHELP.notes),
      ...(d.notes.length ? d.notes.map((n, i) => v_flex().id(`note-${i}`).cursor_pointer().on_click((_e, cx) => this.openNote(n.id, cx)).children([
        h_flex().gap(6).children([div().text_color(t.accent).child(n.title), div().id(`kind-${i}`).tooltip(SHELP[n.kind] + (n.kind === "related" ? `. Score: ${n.score}` : "")).text_size(11).text_color(t.dim).child(n.kind === "related" ? "topic match" : n.kind)]),
        div().text_size(11).text_color(t.dim).truncate().child(`${n.vault}/${n.rel}`),
      ])) : [div().text_color(t.dim).child("No vault notes linked")]),
      ...(on("session.related") ? [head3("Topics", SHELP.topics),
      div().text_color(t.muted).child((d.topics || []).join("  ") || "None"),
      head3("Related sessions", SHELP.relatedSessions)] : []),
      ...(!on("session.related") ? [] : d.related.length ? d.related.map((r) => div().id(`rel-${r.id}`).cursor_pointer().text_color(t.accent).on_click((_e, cx) => this.openSession(r.id, cx)).child(`${r.title}  `).child(div().text_color(t.dim).text_size(11).child(r.start))) : [div().text_color(t.dim).child("None share a note")]),
    ].filter(Boolean));
    return v_flex().id("session").size_full().overflow_y_scrollbar().p(20).gap(6).children([
      div().text_size(20).font_semibold().child(sm.title),
      h_flex().gap(20).flex_wrap().text_color(t.muted).children([tipped("m-project", "project", base(sm.project)), tipped("m-start", "start", sm.start), tipped("m-dur", "duration", dur(sm.durationSec)),
        tipped("m-cost", "cost", usd(sm.cost)), tipped("m-tok", "tokens", `${tok(sm.tokens)} tokens`), tipped("m-cache", "cache", `${Math.round(sm.cacheHit * 100)}% cache hits`)]),
      on("session.context") ? contextChart(t, s.Turns || [], d.turnCost || [], on("session.replay") ? this.tl.replay : 1) : null,
      on("session.replay") ? this.replayBar(t, d) : null,
      h_flex().gap(28).items_start().pt(10).children([v_flex().flex_1().min_w(0).children([
        div().id("showtools").cursor_pointer().pb(6).text_color(t.accent).tooltip(SHELP.tools).on_click((_e, cx) => this.tl.showTools(cx)).child(`${this.tl.tools ? "Hide" : "Show"} tool calls (${(s.Tools || []).length})`),
        ...timeline(t, s, this.tl, this.tl.limit, on("session.cost") ? d.promptCost : null, this.replayCut(d))]), side]),
    ].filter(Boolean));
  }

  // ---- Live: sessions written to in the last 30 minutes

  liveView(t, cx) {
    const rows = this.live;
    if (!rows) return empty(t, this.liveErr ? `csviz failed: ${this.liveErr}` : "Reading running sessions…");
    const fresh = rows.filter((r) => !r.imported).length;
    return v_flex().id("live").size_full().overflow_y_scrollbar().p(20).gap(10).children([
      div().text_color(t.muted).child("Sessions written to in the last 30 minutes, updated every 3 seconds."),
      h_flex().gap(10).items_center().children([
        btn("rebuild", "Import and rebuild graph", true, (_e, cx) => { this.tab = "Graph"; this.load(cx); }),
        div().text_color(t.dim).child(fresh ? `${plural(fresh, "session")} not imported yet.` : "All of these are imported."),
      ]),
      ...(rows.length ? rows.map((r) => v_flex().id(`live-${r.id}`).px(12).py(8).rounded(6).bg(t.raised).border_l(3).border_color(r.idleSec < 90 ? t.accent : t.border)
        .cursor_pointer().on_click((_e, cx) => r.imported && this.openSession(r.id, cx)).children([
          h_flex().gap(10).children([div().font_semibold().child(r.idleSec < 90 ? "● Working" : `Idle ${dur(r.idleSec)}`), div().flex_1().truncate().child(r.title), div().text_color(t.dim).child(base(r.project))]),
          div().text_size(12).text_color(t.muted).child(`${usd(r.cost)}   ${tok(r.tokens)} tokens   ${r.turns} turns   ${plural(r.tools, "tool call")}   started ${r.start.slice(11)}   last write ${r.active}${on("live.burn") ? burn(r) : ""}`),
          r.lastPrompt ? div().truncate().child(r.lastPrompt) : null,
          r.lastTool ? div().truncate().text_size(12).text_color(t.dim).child(r.lastTool) : null,
        ].filter(Boolean))) : [empty(t, "No session is running. Start a harness and it shows up here within a few seconds.")]),
    ]);
  }

  // ---- Cost

  cost(t) {
    const st = this.stats, byDay = st.byDay || [];
    const total = byDay.reduce((a, d) => a + d.Cost, 0);
    const u = byDay.reduce((a, d) => { for (const k in d.Usage) a[k] = (a[k] || 0) + d.Usage[k]; return a; }, {});
    const hit = (u.CacheRead || 0) / ((u.Input || 0) + (u.CacheRead || 0) + (u.CacheWrite5m || 0) + (u.CacheWrite1h || 0) || 1);
    const byProject = [...(st.byProject || [])].sort((a, b) => b.Cost - a.Cost);
    return v_flex().id("cost").size_full().overflow_y_scrollbar().p(20).gap(8).children([
      h_flex().child(this.askBtn("cost")),
      h_flex().gap(40).children([figure(t, "Total cost", usd(total)), figure(t, "Output tokens", tok(u.Output || 0)), figure(t, "Input served from cache", Math.round(hit * 100) + "%")]),
      ...(on("cost.day") ? [this.askHead("cost.day", "Cost per day, last 30 days with sessions"), bars(t, byDay.slice(-30).map((d) => [d.Key, d.Cost]), usd)] : []),
      ...(on("cost.cache") ? [this.askHead("cost.cache", "Input served from cache, per day"), bars(t, byDay.slice(-30).map((d) => [d.Key, cacheHit(d.Usage)]), (v) => Math.round(v * 100) + "%")] : []),
      ...(on("cost.hours") && st.hours ? [this.askHead("cost.hours", "Cost by hour of the week"), hoursMap(t, st.hours)] : []),
      ...(on("cost.project") ? [this.askHead("cost.project", "Cost per project"), bars(t, byProject.map((d) => [base(d.Key), d.Cost]), usd)] : []),
      ...(on("cost.model") ? [this.askHead("cost.model", "Cost per model"), bars(t, (st.byModel || []).map((d) => [`${d.Key.replace(/^claude-/, "")} · ${plural(d.Sessions, "session")}`, d.Cost]), usd)] : []),
      ...(on("cost.prompts") ? [this.askHead("cost.prompts", "Most expensive prompts"), div().text_color(t.dim).child("Each prompt's cost covers every turn until your next prompt, subagents included."),
        grid("tprows", ghead(t, [["Cost", 64, 1], ["Prompt", 0], ["When", 118]]), (st.topPrompts || []).slice(0, 15).map((p, i) => h_flex().id(`tp-${i}`).gap(14).px(8).py(4).rounded(4).hover((x) => x.bg(t.hover)).cursor_pointer()
          .on_click((_e, cx) => this.openSession(p.Session, cx))
          .children([div().w(64).text_right().child(usd(p.Cost)), div().flex_1().truncate().child(p.Text), div().w(118).text_color(t.dim).child(p.Time)])))] : []),
      on("cost.top") ? this.askHead("cost.top", "Most expensive sessions") : null,
      on("cost.top") ? grid("toprows", ghead(t, [["Cost", 64, 1], ["Title", 0], ["Project", 140], ["Start", 118]]), (st.top || []).map((s) => h_flex().id(`top-${s.id}`).gap(14).px(8).py(4).rounded(4).hover((x) => x.bg(t.hover)).cursor_pointer()
        .on_click((_e, cx) => this.openSession(s.id, cx))
        .children([div().w(64).text_right().child(usd(s.cost)), div().flex_1().truncate().child(s.title), div().w(140).truncate().text_color(t.muted).child(base(s.project)), div().w(118).text_color(t.dim).child(s.start)]))) : null,
      st.unpriced?.length ? div().text_color(t.dim).child(`No price for ${st.unpriced.join(", ")}. Counted as $0; add them under [pricing] in config.toml.`) : null,
    ].filter(Boolean));
  }

  // ---- Tools

  tools(t) {
    const st = this.stats;
    return v_flex().id("tools").size_full().overflow_y_scrollbar().p(20).gap(4).children([
      h_flex().child(this.askBtn("tools")),
      this.askHead("tools.calls", "Tool calls"),
      grid("toolrows", ghead(t, [["Tool", 0], ["Calls", 70, 1], ["Failed", 90, 1], ["Median time", 90, 1]]), (st.tools || []).map((x) => h_flex().gap(14).px(8).py(3).border_b(1).border_color(t.border).children([
        div().flex_1().child(x.Name), div().w(70).text_right().child(String(x.Calls)),
        div().w(90).text_right().text_color(x.Errors ? t.blocked : t.dim).child(x.Errors ? `${x.Errors} (${Math.round((100 * x.Errors) / x.Calls)}%)` : "0"),
        div().w(90).text_right().text_color(t.muted).child((x.Median / 1e9).toFixed(1) + "s"),
      ]))),
      ...(on("tools.flow") ? [this.askHead("tools.flow", "Tool flow: which tool follows which"), bars(t, (st.flow || []).slice(0, 15).map((f) => [`${f.From} → ${f.To}`, f.N]), String)] : []),
      on("tools.skills") ? this.askHead("tools.skills", "Skills and slash commands") : null,
      ...(!on("tools.skills") ? [] : (st.skills || []).length ? [
        grid("skillrows", ghead(t, [["Skill", 0], ["Sessions", 70, 1], ["Cost", 90, 1], ["Last run", 90]]), st.skills.slice(0, 50).map((k) => h_flex().id(`sk-${k.Name}`).gap(14).px(8).py(3).border_b(1).border_color(t.border).hover((x) => x.bg(t.hover)).cursor_pointer()
          .on_click((_e, cx) => { this.filter.set_value(k.Name); this.tab = "Sessions"; cx.notify(); })
          .children([div().flex_1().truncate().child("/" + k.Name), div().w(70).text_right().child(String(k.Sessions)), div().w(90).text_right().child(usd(k.Cost)), div().w(90).text_color(t.dim).child(k.Last)]))),
      ] : [empty(t, "No session ran a skill or slash command.")]),
      !on("tools.bash") ? null : h_flex().gap(28).items_start().children([
        v_flex().flex_1().min_w(0).children([this.askHead("tools.bash", "Most-run shell commands"), bars(t, (st.bash || []).map((c) => [c.Key, c.N]), String)]),
        v_flex().flex_1().min_w(0).children([head3("Most-touched files"), bars(t, (st.files || []).map((c) => [c.Key.split("/").slice(-2).join("/"), c.N]), String)]),
      ]),
    ].filter(Boolean));
  }

  // ---- Session replay: a bar to drag; the timeline and chart stop at that moment

  replayBar(t, d) {
    const f = this.tl.replay, [t0, t1] = span(d), T = t0 + f * (t1 - t0);
    const turns = d.session.Turns || [];
    let n = 0, cost = 0;
    turns.forEach((x, i) => { if (Date.parse(x.Time) <= T) { n++; cost += d.turnCost?.[i] || 0; } });
    const at = (x, cx) => { this.tl.replay = Math.min(1, Math.max(0, x)); cx.notify(); };
    return h_flex().gap(10).items_center().pt(6).children([
      div().id("replay-l").tooltip(SHELP.replay).text_color(t.muted).child("Replay"),
      div().id("replay").tooltip(SHELP.replay).relative().flex_1().h(14).rounded(7).bg(t.raised).cursor_pointer()
        .on_size_change((size) => { this.rsize = size; })
        .on_mouse_down("left", (e, cx) => {
          const w = this.rsize?.width || 1, x = (e.local_position?.x ?? 0) / w;
          this.scrub = { x: e.position.x, f: x, w }; at(x, cx);
        })
        .on_window_mouse_move((e, cx) => {
          if (!this.scrub) return;
          if (e.pressed_button !== "left") { this.scrub = null; return; }
          at(this.scrub.f + (e.position.x - this.scrub.x) / this.scrub.w, cx);
        })
        .on_window_mouse_up("left", () => { this.scrub = null; })
        .child(div().absolute().top(0).left(0).h_full().rounded(7).bg(t.accent).w(`${f * 100}%`)),
      div().id("replay-at").tooltip(SHELP.turns).w(220).flex_none().text_color(t.dim).child(f < 1 ? `${hms(new Date(T).toISOString())}: ${plural(n, "turn")}, ${usd(cost)} so far` : "Whole session"),
      f < 1 ? btn("replay-end", "Whole session", false, (_e, cx) => at(1, cx)) : null,
    ].filter(Boolean));
  }

  replayCut(d) {
    if (!on("session.replay") || this.tl.replay >= 1) return Infinity;
    const [t0, t1] = span(d);
    return t0 + this.tl.replay * (t1 - t0);
  }

  // ---- Explore: projects over time, and two sessions side by side

  addCompare(id, cx) {
    this.cmp = this.cmp.includes(id) ? this.cmp.filter((x) => x !== id) : [...this.cmp, id].slice(-2);
    this.cmpData = null;
    cx.notify();
    if (this.cmp.length < 2) return;
    const ids = this.cmp.slice();
    cx.spawn(async (cx) => {
      try {
        const out = JSON.parse(await this.csviz(["json", ...ids.map((x) => "/api/session?id=" + encodeURIComponent(x))]));
        if (ids.join() === this.cmp.join()) this.cmpData = out;
      } catch (e) { this.cmpData = { error: String(e.message) }; }
      cx.notify();
    });
  }

  explore(t) {
    const lanes = on("explore.lanes") ? [head3("Projects over time"), div().text_color(t.dim).child("One row per project; each bar is a session, as long as it ran and darker the more it cost. Click one to open it."),
      h_flex().gap(4).children([[30, "30 days"], [90, "90 days"], [365, "Year"], [0, "Everything"]].map(([v, l]) => btn(`ld-${v}`, l, this.laneDays === v, (_e, cx) => { this.laneDays = v; cx.notify(); }))),
      swimlanes(t, this.sessions, this.laneDays, (id, cx) => this.openSession(id, cx))] : [];
    const recent = this.sessions.slice(0, 12);
    const d = this.cmpData;
    const cmp = on("explore.compare") ? [head3("Compare two sessions"),
      div().text_color(t.dim).child(`Add sessions with "Compare" on a session, or from the recent ones below. ${this.cmp.length}/2 picked.`),
      ...recent.map((s) => h_flex().id(`cr-${s.id}`).gap(14).px(8).py(3).rounded(4).hover((x) => x.bg(t.hover)).children([
        div().w(118).flex_none().text_color(t.dim).child(s.start), div().flex_1().truncate().child(s.title),
        btn(`ca-${s.id}`, this.cmp.includes(s.id) ? "Picked" : "Compare", this.cmp.includes(s.id), (_e, cx) => this.addCompare(s.id, cx)),
      ])),
      d?.error ? empty(t, d.error) : d ? compareTable(t, d, (id, cx) => this.openSession(id, cx)) : this.cmp.length === 2 ? empty(t, "Loading…") : null] : [];
    return v_flex().id("explore").size_full().overflow_y_scrollbar().p(20).gap(6).children(
      [...lanes, ...cmp].filter(Boolean).length ? [...lanes, ...cmp].filter(Boolean) : [empty(t, "Every Explore section is hidden. Turn them on in Settings.")]);
  }

  // ---- Insights: what csviz suggests changing

  insights(t) {
    const st = this.stats, allow = (st.allow || []).map((a) => a.Rule);
    const row = (id, cells) => h_flex().id(id).gap(14).px(8).py(3).border_b(1).border_color(t.border).children(cells);
    const tk = st.tasks || { types: [], total: 0, unclassified: 0, unclassifiedRows: [] }, typed = tk.total - tk.unclassified;
    const w = st.weeks, wk = w && w.total.sessions + w.total.prevSessions ? w : null;
    const delta = (a, b) => (a > b ? "+" : a < b ? "−" : "") + usd(Math.abs(a - b));
    const trend = (pre, xs) => grid(pre, ghead(t, [["", 0], ["Sessions (before)", 80, 1], ["Cost", 80, 1], ["Week before", 80, 1], ["Change", 80, 1]]), xs.map((x, i) => row(`${pre}-${i}`, [div().flex_1().truncate().child(x.key), div().w(80).text_right().child(`${x.sessions} (${x.prevSessions})`),
      div().w(80).text_right().child(usd(x.cost)), div().w(80).text_right().text_color(t.dim).child(usd(x.prevCost)),
      div().w(80).text_right().text_color(x.cost > x.prevCost ? t.blocked : t.dim).child(delta(x.cost, x.prevCost))])));
    return v_flex().id("insights").size_full().overflow_y_scrollbar().p(20).gap(4).children([
      h_flex().child(this.askBtn("insights")),
      ...(on("insights.trends") && wk ? [this.askHead("insights.trends", "This week against last week"),
        div().text_color(t.dim).child(`The 7 days to ${wk.end} (the newest session) against the 7 before: ${wk.total.sessions} sessions (${wk.total.prevSessions}), ${usd(wk.total.cost)} (${usd(wk.total.prevCost)}, ${delta(wk.total.cost, wk.total.prevCost)}), cache hits ${Math.round(100 * wk.total.cacheHit)}% (${Math.round(100 * wk.total.prevCacheHit)}%). Columns: sessions (week before), cost, week before, change.`),
        ...(wk.tasks?.length ? [div().pt(4).font_semibold().child("By task type"), trend("wt", wk.tasks)] : []),
        ...(wk.projects?.length ? [div().pt(4).font_semibold().child("By project"), trend("wp", wk.projects)] : [])] : []),
      ...(on("insights.tasks") ? [this.askHead("insights.tasks", "Task types", SHELP.task),
        div().text_color(t.dim).child(`${typed} of ${tk.total} sessions (${tk.total ? Math.round((100 * typed) / tk.total) : 0}%) have a task type, from ${tk.file || "the defaults"}. Click a type to list its sessions.`),
        grid("tkrows", ghead(t, [["Type", 0], ["Broader", 110], ["Sessions", 70, 1], ["Cost", 90, 1], ["Status", 70]]), tk.types.map((x) => row(`tk-${x.id}`, [div().flex_1().truncate().child(x.label), div().w(110).truncate().text_color(t.dim).child(x.broader || ""), div().w(70).text_right().child(String(x.sessions)),
          div().w(90).text_right().child(usd(x.cost)), div().w(70).text_color(t.dim).child(x.certified ? "certified" : "draft")])
          .hover((h) => h.bg(t.hover)).cursor_pointer().on_click((_e, cx) => { this.filter.set_value("task:" + x.id); this.tab = "Sessions"; cx.notify(); }))),
        ...(tk.unclassifiedRows.length ? [div().pt(6).text_color(t.dim).child(`Unclassified: the newest ${tk.unclassifiedRows.length} of ${tk.unclassified}`),
          grid("unrows", ghead(t, [["Start", 118], ["Title", 0], ["Project", 140]]), tk.unclassifiedRows.map((s) => row(`un-${s.id}`, [div().w(118).flex_none().text_color(t.dim).child(s.start), div().flex_1().truncate().child(s.title), div().w(140).truncate().text_color(t.muted).child(base(s.project))])
            .hover((h) => h.bg(t.hover)).cursor_pointer().on_click((_e, cx) => this.openSession(s.id, cx))))] : [])] : []),
      ...(on("insights.repeats") ? [this.askHead("insights.repeats", "Prompts worth a skill"), div().text_color(t.dim).child("Prompts that start the same way, typed 3 or more times in 2 or more sessions."),
        ...((st.repeats || []).length ? [grid("rprows", ghead(t, [["Starts with", 260], ["Times", 60, 1], ["Examples", 0]]), st.repeats.map((r, i) => row(`rp-${i}`, [div().w(260).flex_none().truncate().child(r.Key + "…"), div().w(60).text_right().child(String(r.N)),
          div().flex_1().truncate().text_size(12).text_color(t.dim).child(r.Examples.join("  ·  "))])))] : [empty(t, "Nothing repeats often enough yet.")])] : []),
      ...(on("insights.allow") ? [this.askHead("insights.allow", "Permission allowlist"), div().text_color(t.dim).child("Read-only commands you run often that ~/.claude/settings.json does not allow. Copy them into permissions.allow."),
        ...(allow.length ? [grid("alrows", ghead(t, [["Rule", 0], ["Runs", 70, 1]]), st.allow.map((a, i) => row(`al-${i}`, [div().flex_1().child(a.Rule), div().w(70).text_right().child(String(a.N))]))),
          btn("copy-allow", "Copy the list", true, (_e, cx) => cx.write_to_clipboard(JSON.stringify(allow, null, 2)))] : [empty(t, "Every read-only command you run often is allowed already.")])] : []),
      ...(on("insights.failures") ? [this.askHead("insights.failures", "Failing tool calls"),
        ...((st.failures || []).length ? [grid("flrows", ghead(t, [["Failed", 70, 1], ["Command", 220], ["Error", 0]]), st.failures.map((f, i) => row(`fl-${i}`, [div().w(70).text_right().text_color(t.blocked).child(String(f.N)), div().w(220).flex_none().truncate().child(`${f.Tool} ${f.Key}`),
          div().flex_1().truncate().text_size(12).text_color(t.dim).child(f.Error || "")])))] : [empty(t, "No tool call failed.")])] : []),
    ]);
  }

  // ---- Graph: positions come from csviz; scroll zooms, drag pans, click selects

  // graphScene filters the graph and keeps the result between renders: Herdr re-renders on every
  // state change, drag frame and wheel tick, and interrupts a render that runs past 50 ms. The
  // filters build every edge into one path; Find and the selection add only a path of their edges.
  graphScene() {
    const g = this.graph, q = this.find.value().trim().toLowerCase();
    const bkey = JSON.stringify([[...this.kinds], [...this.types], this.minLinks, this.hideRest ? q : ""]);
    const matches = (shown) => q ? new Set(shown.filter((n) => (n.find ||= `${n.label} ${n.project || ""} ${n.vault || ""}`.toLowerCase()).includes(q)).map((n) => n.id)) : null;
    const around = (ids, es) => new Set([...ids, ...es.filter((e) => ids.has(e.s) || ids.has(e.t)).flatMap((e) => [e.s, e.t])]);
    const xy = g.xy; // node positions in percent of the graph's square (indexGraph)
    let base = this.scene?.g === g && this.scene.bkey === bkey ? this.scene : null;
    if (!base) {
      const typed = (id) => this.types.has(g.byId[id]?.type);
      let shownEdges = g.edges.filter((e) => (this.kinds.has(e.kind) || e.kind === "topic" || e.kind === "project") && typed(e.s) && typed(e.t));
      // Topics without notes: topics only link to notes, so with notes hidden each session links
      // straight to the topics of its notes (the note's link kind still applies), as in the desktop UI
      if (!this.types.has("note") && this.types.has("topic")) {
        const tops = {}, seen = new Set();
        for (const e of g.edges) if (e.kind === "topic") (tops[e.s] ||= []).push(e.t);
        for (const e of g.edges) {
          if (!this.kinds.has(e.kind) || !typed(e.s) || !tops[e.t]) continue;
          for (const t of tops[e.t]) if (!seen.has(e.s + "\n" + t)) { seen.add(e.s + "\n" + t); shownEdges.push({ s: e.s, t, kind: "topic" }); }
        }
      }
      // Min links: notes and topics need that many visible edges (one pass, like the desktop UI)
      const deg = {};
      for (const e of shownEdges) { deg[e.s] = (deg[e.s] || 0) + 1; deg[e.t] = (deg[e.t] || 0) + 1; }
      let shown = g.nodes.filter((n) => this.types.has(n.type) && (n.type === "session" || (deg[n.id] || 0) >= (n.type === "project" ? 1 : this.minLinks)));
      const kept = new Set(shown.map((n) => n.id));
      shownEdges = shownEdges.filter((e) => kept.has(e.s) && kept.has(e.t));
      // "Hide the rest" drops everything but Find's matches and their neighbours
      if (q && this.hideRest) {
        const keep = around(matches(shown), shownEdges);
        shown = shown.filter((n) => keep.has(n.id)); shownEdges = shownEdges.filter((e) => keep.has(e.s) && keep.has(e.t));
      }
      base = { g, bkey, shown, shownEdges, all: null }; // all: built by buildPaths, outside render
    }
    const lkey = JSON.stringify([q, this.selected]);
    if (base === this.scene && base.lkey === lkey) return base;
    // Find: matches and their neighbours stand out; a selected node does the same for itself
    const { shown, shownEdges } = base, hit = matches(shown), sel = this.selected && g.byId[this.selected];
    const near = sel ? around(new Set([sel.id]), shownEdges) : hit ? around(hit, shownEdges) : new Set();
    const lit = sel || hit;
    const hot = lit ? shownEdges.filter((e) => sel ? e.s === sel.id || e.t === sel.id : hit.has(e.s) || hit.has(e.t)) : [];
    return (this.scene = { ...base, lkey, q, hit, sel, near, lit, hotEdges: hot, hot: null });
  }

  // buildPaths builds the scene's edge paths: one host call per line, so tens of ms at a few
  // thousand edges. graphView runs it in a task after a render, never inside one.
  // With cx (a task's) it yields between steps; without, as in the graph check's init, it does not.
  async buildPaths(which, cx) {
    const sc = this.scene, xy = this.graph?.xy, build = (es) => cx ? chainPathAsync(es, xy, cx) : chainPath(es, xy);
    if (!sc || !xy) return;
    if (which !== "hot" && !sc.all) sc.all = await build(sc.shownEdges);
    if (which !== "all" && sc.lit && !sc.hot) sc.hot = await build(sc.hotEdges);
  }

  graphView(t, cx) {
    const g = this.graph, P = pal();
    const z = Number(settings()?.zoom) || 1; // sizes and event positions are window px
    const W = (this.csize?.width ?? this.size.width) / z, H = (this.csize?.height ?? this.size.height - 80) / z;
    const k = (Math.min(W, H) / 1100) * this.view.s;
    const px = (n) => W / 2 + this.view.ox + n.x * k, py = (n) => H / 2 + this.view.oy + n.y * k;
    const sc = this.graphScene(), { q, shown, hit, sel, near, lit } = sc;
    // Edges and nodes live in two retained views (GraphEdges, GraphNodes) laid out in a square of
    // the graph's size: pan and zoom only move and size that square, so Herdr re-renders neither.
    // They are rebuilt when the filters, the theme or "Lines on click only" change. Find and the
    // selection veil the square and draw their edges and nodes on top.
    const r = g.R * k, square = (el) => el.absolute().left(W / 2 + this.view.ox - r).top(H / 2 + this.view.oy - r).w(2 * r).h(2 * r);
    const lkey = [sc.bkey, this.quiet, palName(), isDark()].join("|"), hkey = lkey + "|" + sc.lkey;
    // A spawned task's body starts inside this render, where Herdr refuses to update another
    // view, so each task first yields; then it builds the paths and redraws the layers that read them.
    if (this.layerKey !== lkey || this.litKey !== hkey) {
      const base = this.layerKey !== lkey;
      this.layerKey = lkey; this.litKey = hkey;
      if (base) cx.spawn(async (cx) => { await cx.sleep(0); cx.notify(this.gNodes); await this.buildPaths("all", cx); cx.notify(this.gEdges); });
      cx.spawn(async (cx) => { await cx.sleep(0); cx.notify(this.gLit); await this.buildPaths("hot", cx); cx.notify(this.gHot); });
    }
    const lines = [square(div()).child(this.gEdges), square(div()).child(this.gNodes), square(div()).child(this.gHot), square(div()).child(this.gLit)];
    // Node clicks are hit-tested here: a handler inside GraphNodes would notify only that view
    this.hitNode = (e) => {
      const lp = e.local_position; if (!lp) return null;
      const x = lp.x / z, y = lp.y / z; let best = null, bd = Infinity;
      for (const n of shown) { const d = Math.hypot(px(n) - x, py(n) - y), rr = nodeRadius(n) + 2; if (d <= rr && d < bd) { best = n; bd = d; } }
      return best;
    };
    const named = (n) => this.labels === "all" || (this.labels === "some" && this.view.s > 2.5 && n.type !== "topic");
    const labels = shown.filter((n) => (sel ? near.has(n.id) : hit ? hit.has(n.id) : false) || named(n)).slice(0, 400).map((n) =>
      div().absolute().left(px(n) + 8).top(py(n) - 8).text_size(11).text_color(t.foreground).whitespace_nowrap().child(n.label.slice(0, 48)));
    const canvas = div().id("canvas").relative().flex_1().overflow_hidden().bg(t.canvas)
      .on_size_change((size, cx) => { this.csize = size; cx.notify(); })
      .on_scroll_wheel((e, cx) => {
        const f = Math.exp(e.delta.y * 0.003) /* GPUI: wheel up is +y, zoom in */, lx = (e.local_position?.x ?? W * z / 2) / z - W / 2, ly = (e.local_position?.y ?? H * z / 2) / z - H / 2;
        const s = Math.min(20, Math.max(0.3, this.view.s * f)), ff = s / this.view.s;
        this.view = { s, ox: lx - (lx - this.view.ox) * ff, oy: ly - (ly - this.view.oy) * ff };
        cx.notify();
      })
      .on_mouse_down("left", (e, cx) => {
        const n = this.hitNode?.(e);
        if (!n) { this.drag = { x: e.position.x, y: e.position.y, ox: this.view.ox, oy: this.view.oy, moved: false }; return; }
        if (e.click_count >= 2) return n.type === "session" ? this.openSession(n.id.slice(2), cx) : n.type === "note" ? this.openNote(n.id, cx) : null;
        this.selected = n.id; cx.notify();
      })
      .on_window_mouse_move((e, cx) => {
        if (!this.drag) return;
        if (e.pressed_button !== "left") { this.drag = null; return; }
        this.view = { ...this.view, ox: this.drag.ox + (e.position.x - this.drag.x) / z, oy: this.drag.oy + (e.position.y - this.drag.y) / z };
        this.drag.moved = true;
        cx.notify();
      })
      .on_window_mouse_up("left", (_e, cx) => {
        if (this.drag && !this.drag.moved && this.selected) { this.selected = null; cx.notify(); }
        this.drag = null;
      })
      .children([...lines, ...labels].filter(Boolean));
    const legend = h_flex().gap(14).px(12).py(6).text_size(12).text_color(t.muted).flex_none().children([
      ...TYPES.map(([k, l]) => h_flex().id(`type-${k}`).gap(5).px(6).py(2).rounded(5).items_center().cursor_pointer().hover((s) => s.bg(t.hover))
        .text_color(this.types.has(k) ? t.foreground : t.dim)
        .on_click((_e, cx) => { this.types.has(k) ? this.types.delete(k) : this.types.add(k); cx.notify(); })
        .children([div().w(9).h(9).rounded(k === "note" ? 2 : 5).bg(this.types.has(k) ? P[k] : t.border), div().child(l)])),
      div().flex_1(),
      div().text_color(t.dim).child(sel ? `${sel.label}: double-click to open` : hit ? `${plural(hit.size, "match")} for “${q}”` : "Click a type to hide it. Scroll to zoom, drag to pan, double-click to open."),
    ]);
    const filters = h_flex().gap(4).px(12).py(6).flex_none().border_b(1).border_color(t.border).children([
      ...KINDS.map(([k, l]) => btn(`k-${k}`, l, this.kinds.has(k), (_e, cx) => { this.kinds.has(k) ? this.kinds.delete(k) : this.kinds.add(k); cx.notify(); })),
      div().flex_1(),
      div().w(200).child(field(t, this.find)),
      btn("min-links", `Min links ${this.minLinks}`, this.minLinks > 1, (_e, cx) => { this.minLinks = { 1: 2, 2: 3, 3: 5, 5: 1 }[this.minLinks]; cx.notify(); }),
      btn("labels", `Labels: ${this.labels}`, this.labels !== "none", (_e, cx) => { this.labels = { none: "some", some: "all", all: "none" }[this.labels]; cx.notify(); }),
      btn("quiet", "Lines on click only", this.quiet, (_e, cx) => { this.quiet = !this.quiet; cx.notify(); }),
      btn("hide-rest", "Hide the rest", !!this.hideRest, (_e, cx) => { this.hideRest = !this.hideRest; cx.notify(); }),
      btn("fit", "Fit", false, (_e, cx) => { this.view = { ox: 0, oy: 0, s: 1 }; cx.notify(); }),
    ]);
    return v_flex().size_full().children([filters, canvas, legend]);
  }

  // ---- Settings: shared with every csviz front end through config.toml

  typeForm(t, isNew) {
    const f = (k, l) => h_flex().gap(8).items_center().children([div().w(70).flex_none().text_color(t.dim).child(l), div().flex_1().child(field(t, this.tt[k]))]);
    return v_flex().gap(4).p(10).rounded(6).border_1().border_color(t.border).children([
      f("id", "Id"), f("label", "Label"), f("broader", "Broader"), f("alt", "Words"), f("skills", "Skills"), f("projects", "Projects"),
      h_flex().gap(4).children([btn("tt-cert", "Certified", !!this.ttCert, (_e, cx) => { this.ttCert = !this.ttCert; cx.notify(); }),
        btn("tt-save", isNew ? "Add type" : "Save type", true, (_e, cx) => this.saveTypes(false, cx)),
        isNew ? null : btn("tt-del", "Delete type", false, (_e, cx) => this.saveTypes(true, cx)),
        btn("tt-cancel", "Cancel", false, (_e, cx) => { this.ttEdit = null; cx.notify(); })].filter(Boolean)),
    ]);
  }

  settingsView(t, cx) {
    const s = this.prefs, off = s.pinned;
    const seg = (key, opts) => h_flex().gap(2).children(opts.map(([v, l]) => btn(`${key}-${v}`, l, (s[key] || opts[0][0]) === v, (_e, cx) => this.save({ [key]: v }, cx))));
    const row = (state, id, label, click) => h_flex().gap(8).items_center().children([div().flex_1().child(field(t, state)), btn(id, label, true, click)]);
    return v_flex().id("settings").size_full().overflow_y_scrollbar().p(20).gap(8).max_w(720).children([
      div().text_size(18).font_semibold().child("Settings"),
      div().text_color(t.muted).child(`Saved to ${s.configPath} and shared by the terminal UI, the desktop app, the browser view and this mod.`),
      head3("Appearance"), seg("theme", [["system", "Follow Herdr"], ["light", "Light"], ["dark", "Dark"]]),
      head3("Colours"), seg("palette", [["csviz", "csviz"], ["omatic", "Omatic"]]),
      head3("Font"), seg("font", FONTS),
      div().text_color(t.dim).child("Herdr keeps its own font for csviz, System and Monospace; a font name applies here too."),
      row(this.fontName, "save-font", "Use font", (_e, cx) => this.saveFont(cx)),
      head3("Obsidian vaults"),
      off ? div().text_color(t.dim).child("csviz was started with --vault or --projects, so vaults and the projects folder can't change here.") : null,
      ...s.vaults.map((v, i) => h_flex().gap(10).px(10).py(6).rounded(6).bg(t.raised).items_center().children([
        div().flex_1().child(v.path + (v.found ? "" : "  (not found on this machine)")), btn(`rm-${i}`, "Remove", false, (_e, cx) => this.removeVault(v.path, cx)),
      ])),
      s.vaults.length ? null : div().text_color(t.dim).child("No vaults linked yet. Link one to see which sessions touched which notes."),
      h_flex().gap(8).items_center().children([
        div().flex_1().child(field(t, this.vaultPath)),
        btn("add-path", "Link vault", true, (_e, cx) => this.addVault(this.vaultPath.value(), cx)),
        btn("pick", "Choose folder…", false, (_e, cx) => cx.spawn(async (cx) => { const p = await pickFolder({ prompt: "Choose an Obsidian vault" }); if (p) this.addVault(p, cx); })),
      ]),
      head3("Show"),
      div().text_color(t.dim).child("Views and sections every csviz front end shows. Click one to hide or show it."),
      ...[...new Set((s.features || []).map((f) => f.view))].map((v) => h_flex().gap(4).flex_wrap().items_center().children([
        div().w(80).flex_none().text_color(t.muted).child(v),
        ...s.features.filter((f) => f.view === v).map((f) => btn(`feat-${f.id}`, f.label, !s.hide.includes(f.id), (_e, cx) =>
          this.save({ hide: s.hide.includes(f.id) ? s.hide.filter((x) => x !== f.id) : [...s.hide, f.id] }, cx))),
      ])),
      head3("Hidden skills"),
      div().text_color(t.dim).child("Sessions that ran any of these skills or slash commands are left out everywhere. Separate names with commas."),
      row(this.skills, "save-skills", "Save skills", (_e, cx) => this.saveSkills(cx)),
      head3("Claude Code projects folder"),
      row(this.projects, "save-projects", "Save folder", (_e, cx) => this.save({ projects: this.projects.value().trim() }, cx)),
      head3("Session stores"),
      div().text_color(t.dim).child("Where each harness's sessions were found. Change paths or turn a harness off with csviz set or config.toml."),
      ...(s.harnesses || []).map((h) => h_flex().gap(10).px(10).py(6).rounded(6).bg(t.raised).children([
        div().flex_1().child(`${h.label}  ·  ${h.found ? h.path : h.set === "off" ? "off" : "not found on this machine"}`),
      ])),
      head3("Task types"),
      div().text_color(t.dim).child(`From ${s.taskFile}${s.taskOverrides ? `; ${s.taskOverrides} sessions set by hand` : ""}. Click a type to edit it. Saving checks the whole list and keeps tasks.toml.bak.`),
      s.taskError ? div().text_color(t.muted).child(s.taskError) : null,
      ...(s.taskTypes || []).flatMap((x, i) => [
        h_flex().id(`ttype-${i}`).gap(10).px(10).py(6).rounded(6).bg(this.ttEdit === i ? t.hover : t.raised).cursor_pointer().on_click((_e, cx) => this.editType(i, cx)).children([
          div().w(110).flex_none().font_semibold().truncate().child(x.label || x.id),
          div().flex_1().truncate().text_color(t.dim).child([...(x.skills || []).map((k) => "/" + k), ...(x.projects || []), ...(x.alt || [])].join(", ")),
          x.certified ? null : div().text_size(11).text_color(t.dim).child("draft")].filter(Boolean)),
        this.ttEdit === i ? this.typeForm(t, false) : null].filter(Boolean)),
      this.ttEdit === -1 ? this.typeForm(t, true) : btn("tt-new", "Add a type", false, (_e, cx) => this.editType(-1, cx)),
      head3("Other machines"),
      div().text_color(t.dim).child((s.peers || []).length ? `Peers merged into every view: ${s.peers.join(", ")}. Change with csviz set '{"peers":[...]}'.` : `No peers; add one with csviz set '{"peers":["https://host.tailnet.ts.net"]}'.`),
      h_flex().gap(4).items_center().children([btn("share", "Share this machine's sessions with peers", !!s.share, (_e, cx) => this.save({ share: !s.share }, cx)),
        div().text_color(t.dim).child("Off by default; leave it off on a work machine. Needs a token.")]),
      head3("Open notes with"), seg("viewer", [["obsidian", "Obsidian"], ["system", "System default app"], ["command", "A command"]]),
      ...(s.viewer === "command" ? [
        div().text_color(t.dim).child("{path} is replaced by the note's full path. $VARIABLES are expanded; no shell runs."),
        row(this.viewerCmd, "save-viewer", "Save command", (_e, cx) => this.save({ viewer_cmd: this.viewerCmd.value().trim() }, cx)),
        h_flex().gap(4).children(VIEWERS.map(([l, c], i) => btn(`vc-${i}`, l, s.viewer_cmd === c, (_e, cx) => this.save({ viewer_cmd: c }, cx)))),
      ] : []),
      head3("Diagnostic logs"),
      div().text_color(t.dim).child(`For troubleshooting. Written to ${s.logPath || "csviz.log next to the archive"}; leave them off otherwise.`),
      h_flex().gap(4).children(DEBUG.map(([k, l]) => btn(`dbg-${k}`, l, s.debug.includes(k), (_e, cx) =>
        this.save({ debug: s.debug.includes(k) ? s.debug.filter((x) => x !== k) : [...s.debug, k] }, cx)))),
      this.notice ? div().pt(6).text_color(t.muted).child(this.notice) : null,
    ].filter(Boolean));
  }
}

// ---- pieces

export function indexGraph(els) {
  const nodes = [], edges = [], byId = {};
  for (const { data: d } of els) {
    if (d.source) edges.push({ s: d.source, t: d.target, kind: d.kind });
    else { nodes.push(d); byId[d.id] = d; }
  }
  // Edge paths are drawn in percent of a square around the centre, R units each way, so a pan or a
  // zoom only moves and sizes them; xy holds each node's position in those units, formatted once
  const R = Math.max(1, ...nodes.map((n) => Math.max(Math.abs(n.x), Math.abs(n.y))));
  const xy = Object.fromEntries(nodes.map((n) => [n.id, [n.x, n.y].map((v) => `${(50 + (50 * v) / R).toFixed(3)}%`)]));
  return { nodes, edges, byId, R, xy };
}

// Settings → Font. ponytail: Herdr uses only a named font; the presets keep Herdr's, as there is no
// embedded Bricolage or generic monospace name in GPUI here.
const FONTS = [["csviz", "csviz"], ["system", "System"], ["mono", "Monospace"]];

// quick ranges in the header (Settings: range.presets); presetFrom gives the From date
const PRESETS = [["7d", "7"], ["30d", "30"], ["90d", "90"], ["Month", "month"]];
function presetFrom(v) {
  const d = new Date();
  if (v === "month") d.setDate(1); else d.setDate(d.getDate() - +v + 1);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

// chainPath: paint_path costs one host call per command on every render, so edges that share a node are
// chained into one line: a line_to per edge instead of a move_to and a line_to (about 45% fewer)
// chainSteps does it in steps: it yields every 600 edges, so a task can await between them
// (Herdr interrupts a task step, like a render, after 50 ms); its return value is the path.
function chainPath(es, xy) {
  const it = chainSteps(es, xy);
  for (;;) { const r = it.next(); if (r.done) return r.value; }
}

async function chainPathAsync(es, xy, cx) {
  const it = chainSteps(es, xy);
  for (;;) { const r = it.next(); if (r.done) return r.value; await cx.sleep(0); }
}

function* chainSteps(es, xy) {
  if (!es.length) return null;
  const adj = {}, ptr = {}, used = new Uint8Array(es.length);
  es.forEach((e, i) => { (adj[e.s] ||= []).push(i); (adj[e.t] ||= []).push(i); });
  yield;
  let n = 0;
  const next = (v) => { const l = adj[v]; let p = ptr[v] || 0; while (p < l.length && used[l[p]]) p++; ptr[v] = p; return p < l.length ? l[p] : -1; };
  const b = PathBuilder.stroke(1);
  // odd-degree nodes first: a chain has to end at one, so starting there leaves fewer chains
  for (const v of Object.keys(adj).sort((x, y) => (adj[y].length % 2) - (adj[x].length % 2))) {
    for (let i = next(v); i >= 0; i = next(v)) {
      b.move_to(xy[v][0], xy[v][1]);
      for (let at = v; i >= 0; i = next(at)) {
        used[i] = 1; at = es[i].s === at ? es[i].t : es[i].s; b.line_to(xy[at][0], xy[at][1]);
        if (++n % 600 === 0) yield;
      }
    }
  }
  return b.build();
}

const nodeRadius = (n) => n.type === "session" ? 4 + Math.min(n.cost || 0, 50) / 5 : n.type === "project" ? 7 : 4;
const dot = (g, P, n) => { const r = nodeRadius(n), [x, y] = g.xy[n.id]; return div().absolute().left(x).top(y).ml(-r).mt(-r).w(2 * r).h(2 * r).rounded(n.type === "note" ? 2 : r).bg(P[n.type]); };

// GraphEdges: every shown edge in one path, in the square GraphView sizes. Retained: Herdr
// re-renders it only when graphView passes a new lkey.
class GraphEdges extends View {
  init(props) { this.o = props?.owner; if (this.o) (this.o.layers ||= {})[this.constructor.name] = this; }
  update(props) { this.o = props?.owner || this.o; }
  render() {
    const sc = this.o?.scene;
    return sc?.all && !this.o.quiet ? window.paint_path(sc.all, look().border).size_full() : div();
  }
}

// GraphNodes: one dot per shown node, placed in percent of the square so zoom needs no rebuild.
class GraphNodes extends View {
  init(props) { this.o = props?.owner; if (this.o) (this.o.layers ||= {})[this.constructor.name] = this; }
  update(props) { this.o = props?.owner || this.o; }
  render() {
    const sc = this.o?.scene, g = this.o?.graph, P = pal();
    if (!sc || !g) return div();
    return div().size_full().relative().children(sc.shown.map((n) => dot(g, P, n).id(`g-${n.id}`).tooltip(n.label)));
  }
}

// GraphHot and GraphLit: with Find or a selection, a veil over the graph and their edges in the
// accent (GraphHot), then their nodes and neighbours at full strength (GraphLit). Two views, so
// each rebuild (on Find, the selection or the graph changing) has a render budget of its own.
class GraphHot extends View {
  init(props) { this.o = props?.owner; if (this.o) (this.o.layers ||= {})[this.constructor.name] = this; }
  update(props) { this.o = props?.owner || this.o; }
  render() {
    const sc = this.o?.scene, g = this.o?.graph, t = look();
    if (!sc?.lit || !g) return div();
    return div().size_full().relative().children([div().absolute().size_full().bg(t.canvas).opacity(0.85),
      sc.hot && window.paint_path(sc.hot, t.accent).absolute().size_full()].filter(Boolean));
  }
}

class GraphLit extends View {
  init(props) { this.o = props?.owner; if (this.o) (this.o.layers ||= {})[this.constructor.name] = this; }
  update(props) { this.o = props?.owner || this.o; }
  render() {
    const sc = this.o?.scene, g = this.o?.graph, P = pal();
    if (!sc?.lit || !g) return div();
    return div().size_full().relative().children(sc.shown.filter((n) => sc.near.has(n.id)).map((n) => dot(g, P, n)));
  }
}

// grid: a table whose header row stays put while its rows scroll under it. Herdr has no sticky
// positioning, so the rows get a scroll area of their own, at most maxH tall; 0 fills the rest
// of the view, for the table that ends it.
function grid(id, head, rows, maxH = 360) {
  const body = v_flex().id(id).overflow_y_scrollbar().children(rows);
  return v_flex().when(!maxH, (d) => d.flex_1().min_h(0)).children([head, maxH ? body.max_h(maxH) : body.flex_1().min_h(0)]);
}

// ghead: a grid's header row, cells [label, width (0: the column that takes the rest), right-aligned]
function ghead(t, cells) {
  return h_flex().gap(14).px(8).py(3).text_size(12).text_color(t.dim).border_b(1).border_color(t.border)
    .children(cells.filter(Boolean).map(([l, w, r]) => (w ? div().w(w).flex_none() : div().flex_1().min_w(0)).when(!!r, (d) => d.text_right()).truncate().child(l)));
}

function btn(id, label, on, click) {
  const t = look();
  return div().id(id).px(9).py(3).rounded(5).cursor_pointer().whitespace_nowrap()
    .bg(on ? t.selected : t.surface).text_color(on ? t.foreground : t.muted).hover((s) => s.bg(t.hover))
    .on_click(click).child(label);
}

function field(t, state) {
  return div().px(8).py(4).rounded(5).border(1).border_color(t.input).bg(t.background).child(Input.new(state).w_full());
}

const empty = (t, text) => div().p(24).text_color(t.dim).child(text);
const head3 = (text, tip) => tip ? div().id(`h3-${text}`).tooltip(tip).pt(14).pb(2).font_semibold().child(text) : div().pt(14).pb(2).font_semibold().child(text);
const figure = (t, label, value) => v_flex().children([div().text_size(12).text_color(t.dim).child(label), div().text_size(30).child(value)]);

function bars(t, data, fmt) {
  const max = Math.max(1e-9, ...data.map((d) => d[1]));
  return v_flex().gap(2).children(data.map(([label, v]) => h_flex().gap(10).items_center().children([
    div().w(170).flex_none().truncate().text_color(t.muted).child(label),
    div().flex_1().child(div().h(9).rounded(3).bg(pal().session).w(`${Math.max(0.5, (100 * v) / max)}%`)),
    div().w(70).flex_none().text_right().child(fmt(v)),
  ])));
}

// span: a session's time range in ms, from its first to last turn (or start to end)
function span(d) {
  const ts = (d.session.Turns || []).map((x) => Date.parse(x.Time));
  return ts.length > 1 ? [ts[0], Math.max(ts.at(-1), ts[0] + 1)] : [Date.parse(d.session.Start), Math.max(Date.parse(d.session.End), Date.parse(d.session.Start) + 1)];
}

// contextChart: tokens sent per turn as a filled area, cost so far as a line; frac < 1 adds the replay marker.
// Coordinates are percentages of the box, so it needs no measuring.
function contextChart(t, turns, tc, frac) {
  if (turns.length < 2) return null;
  const ts = turns.map((x) => Date.parse(x.Time)), t0 = ts[0], sp = Math.max(1, ts.at(-1) - t0);
  const ctx = turns.map((x) => x.Usage.Input + x.Usage.CacheRead + x.Usage.CacheWrite5m + x.Usage.CacheWrite1h);
  let run = 0; const cum = tc.map((c) => (run += c));
  const mx = Math.max(1, ...ctx), mc = Math.max(1e-9, run);
  const X = (i) => `${(100 * (ts[i] - t0)) / sp}%`, Y = (v, m) => `${100 - (92 * v) / m}%`;
  const area = PathBuilder.fill().move_to("0%", "100%");
  ts.forEach((_, i) => area.line_to(X(i), Y(ctx[i], mx)));
  area.line_to("100%", "100%").close();
  const line = PathBuilder.stroke(2);
  ts.forEach((_, i) => (i ? line.line_to(X(i), Y(cum[i] || 0, mc)) : line.move_to(X(i), Y(cum[i] || 0, mc))));
  const P = pal(), layer = (b, c) => window.paint_path(b.build(), c).absolute().top(0).left(0).size_full();
  const layers = [layer(area, P.ramp[0]), layer(line, P.note)];
  if (frac < 1) layers.push(layer(PathBuilder.stroke(1).move_to(`${frac * 100}%`, "0%").line_to(`${frac * 100}%`, "100%"), t.foreground));
  return v_flex().gap(4).pt(10).children([
    div().id("ctx").tooltip(`${SHELP.context}. ${SHELP.costLine}`).relative().w_full().h(110).rounded(6).bg(t.raised).overflow_hidden().children(layers),
    h_flex().gap(16).text_size(11).text_color(t.dim).children([tipped("ctx-area", "context", `Shaded: context sent per turn, peak ${tok(mx)} tokens`), tipped("ctx-line", "costLine", `Line: cost so far, ${usd(run)}`)]),
  ]);
}

// hoursMap: weekday rows (Monday first) by hour, shaded by cost
function hoursMap(t, h) {
  const names = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"], mx = Math.max(1e-9, ...h.Cost.flat());
  return v_flex().gap(2).children([1, 2, 3, 4, 5, 6, 0].map((d) => h_flex().gap(2).items_center().children([
    div().w(34).text_size(11).text_color(t.dim).child(names[d]),
    ...h.Cost[d].map((c, hr) => div().id(`h-${d}-${hr}`).w(12).h(12).rounded(2).bg(c ? pal().ramp[Math.ceil((4 * c) / mx) - 1] : t.raised)
      .tooltip(`${names[d]} ${hr}:00: ${usd(c)}, ${plural(h.Turns[d][hr], "turn")}`)),
  ])));
}

// swimlanes: one row per project, one bar per session placed by start and length (percentages of the range)
function swimlanes(t, sessions, days, open) {
  const at = (s) => Date.parse(s.start.replace(" ", "T")), now = Date.now();
  const from = days ? now - days * 864e5 : Math.min(now - 864e5, ...sessions.map(at));
  const ss = sessions.filter((s) => at(s) >= from).slice(0, 1500); // ponytail: capped so render stays cheap
  if (!ss.length) return empty(t, "No sessions in this range.");
  const n = {}; for (const s of ss) n[s.project] = (n[s.project] || 0) + 1;
  const projs = Object.keys(n).sort((a, b) => n[b] - n[a]), mc = Math.max(1e-9, ...ss.map((s) => s.cost)), sp = now - from;
  return v_flex().gap(2).children(projs.map((p) => h_flex().gap(8).items_center().children([
    div().w(140).flex_none().truncate().text_size(12).text_color(t.muted).child(base(p)),
    div().relative().flex_1().h(18).border_b(1).border_color(t.border).children(ss.filter((s) => s.project === p).map((s) =>
      div().id(`ln-${s.id}`).absolute().top(3).h(12).rounded(2).cursor_pointer()
        .left(`${(100 * (at(s) - from)) / sp}%`).w(`${Math.max(0.3, (100 * s.durationSec * 1000) / sp)}%`)
        .bg(pal().ramp[Math.max(1, Math.ceil((4 * s.cost) / mc)) - 1]).tooltip(`${s.title}: ${s.start}, ${dur(s.durationSec)}, ${usd(s.cost)}`)
        .on_click((_e, cx) => open(s.id, cx)))),
  ])));
}

// compareTable: two /api/session answers side by side
function compareTable(t, [a, b], open) {
  const tools = (d) => { const m = {}; for (const x of d.session.Tools || []) m[x.Name] = (m[x.Name] || 0) + 1; return m; };
  const ta = tools(a), tb = tools(b);
  const names = [...new Set([...Object.keys(ta), ...Object.keys(tb)])].sort((x, y) => (ta[y] || 0) + (tb[y] || 0) - (ta[x] || 0) - (tb[x] || 0)).slice(0, 10);
  const peak = (d) => tok(Math.max(0, ...(d.session.Turns || []).map((x) => x.Usage.Input + x.Usage.CacheRead + x.Usage.CacheWrite5m + x.Usage.CacheWrite1h)));
  const prompts = (d) => (d.session.Prompts || []).length;
  const row = (l, f, i) => h_flex().id(`cmp-${i}`).gap(14).px(8).py(3).border_b(1).border_color(t.border).children([
    div().w(140).flex_none().text_color(t.muted).child(l), div().flex_1().min_w(0).truncate().child(String(f(a))), div().flex_1().min_w(0).truncate().child(String(f(b)))]);
  const rows = [
    ["Started", (d) => d.summary.start], ["Model", (d) => (d.summary.model || "").replace(/^claude-/, "")], ["Duration", (d) => dur(d.summary.durationSec)],
    ["Cost", (d) => usd(d.summary.cost)], ["Prompts", prompts], ["Cost per prompt", (d) => usd(d.summary.cost / Math.max(1, prompts(d)))],
    ["Turns", (d) => (d.session.Turns || []).length], ["Peak context", peak], ["Cache hits", (d) => Math.round(d.summary.cacheHit * 100) + "%"],
    ["Tool calls", (d) => d.summary.tools], ["Failed", (d) => d.summary.errors], ["Subagents", (d) => (d.session.Subagents || []).length],
    ["Skills", (d) => (d.summary.skills || []).map((k) => "/" + k).join(" ") || "–"], ["Notes", (d) => d.notes.length],
    ...names.map((nm) => [nm, (d) => (d === a ? ta : tb)[nm] || 0]),
  ];
  return v_flex().pt(6).children([
    h_flex().gap(14).px(8).py(4).children([div().w(140).flex_none(),
      ...[a, b].map((d) => div().id(`co-${d.summary.id}`).flex_1().min_w(0).truncate().font_semibold().text_color(t.accent).cursor_pointer().on_click((_e, cx) => open(d.summary.id, cx)).child(d.summary.title))]).border_b(1).border_color(t.border),
    v_flex().id("cmprows").max_h(360).overflow_y_scrollbar().children(rows.map(([l, f], i) => row(l, f, i))),
  ]);
}

function heatmap(t, byDay, pick) {
  const counts = Object.fromEntries(byDay.map((d) => [d.Key, d.Sessions]));
  const max = Math.max(1, ...byDay.map((d) => d.Sessions));
  const end = new Date(); end.setHours(0, 0, 0, 0);
  const start = new Date(end); start.setDate(start.getDate() - 7 * 25 - end.getDay());
  const cols = [];
  for (let d = new Date(start); d <= end;) {
    const col = [];
    for (let i = 0; i < 7; i++, d.setDate(d.getDate() + 1)) {
      if (d > end) { col.push(div().w(12).h(12)); continue; }
      const key = ymd(d), n = counts[key] || 0;
      const fill = n ? pal().ramp[Math.ceil((4 * n) / max) - 1] : t.raised;
      col.push(div().id(`d-${key}`).w(12).h(12).rounded(2).bg(fill).tooltip(`${key}: ${n} session${n === 1 ? "" : "s"}`)
        .cursor_pointer().on_click((_e, cx) => pick(key, cx)));
    }
    cols.push(v_flex().gap(2).children(col));
  }
  return h_flex().gap(2).children(cols);
}

// ui: { limit, tools: show tool calls, open: Set of expanded subagent ids, toggle(id, cx), more(cx) }. Herdr redraws a mod
// whenever any agent changes, so only `limit` events are built and subagents start collapsed.
// cut (ms) hides everything after that time, for the replay bar
function timeline(t, s, ui, limit = ui.limit, pc = null, cut = Infinity) {
  const items = [
    ...(s.Prompts || []).map((p, i) => ({ t: p.Time, el: () => h_flex().gap(10).items_start().py(4).children([
      div().w(60).flex_none().text_size(11).text_color(t.dim).pt(6).child(hms(p.Time)),
      div().flex_1().min_w(0).px(10).py(6).rounded(6).bg(t.raised).border_l(3).border_color(pal().session).child(p.Text),
      pc ? div().id(`pc-${s.ID}-${i}`).tooltip(SHELP.pcost).w(56).flex_none().pt(6).text_right().text_size(11).text_color(t.dim).child(usd(pc[i] || 0)) : null,
    ].filter(Boolean)) })),
    ...(ui.tools ? s.Tools || [] : []).map((c, i) => ({ t: c.Start, el: () => h_flex().gap(10).items_start().children([
      div().w(60).flex_none().text_size(11).text_color(t.dim).child(hms(c.Start)),
      h_flex().flex_1().min_w(0).gap(6).children([
        div().flex_none().font_semibold().text_color(c.IsError ? t.blocked : t.foreground).child(c.Name),
        div().id(`td-${s.ID}-${i}`).tooltip(SHELP.tdur).flex_none().text_size(11).text_color(c.IsError ? t.blocked : t.dim).child((c.Duration / 1e9).toFixed(1) + "s" + (c.IsError ? ", failed" : "")),
        div().flex_1().min_w(0).truncate().text_size(12).text_color(c.Error ? t.blocked : t.muted).child(c.Error || c.Summary || ""),
      ]),
    ]) })),
    ...(s.Subagents || []).map((sub) => ({ t: sub.Start, el: () => v_flex().ml(70).pl(10).my(4).border_l(2).border_color(t.border).children([
      div().id(`sub-${sub.ID}`).tooltip(SHELP.sub).cursor_pointer().text_color(t.muted).py(2).on_click((_e, cx) => ui.toggle(sub.ID, cx))
        .child(`${ui.open.has(sub.ID) ? "▾" : "▸"} Subagent: ${sub.Title || sub.ID} (${plural((sub.Tools || []).length, "tool call")})`),
      ...(ui.open.has(sub.ID) ? timeline(t, sub, ui, 100) : []),
    ]) })),
  ].filter((i) => Date.parse(i.t) <= cut).sort((a, b) => Date.parse(a.t) - Date.parse(b.t));
  const out = items.slice(0, limit).map((i) => i.el());
  if (items.length > limit) {
    out.push(limit === ui.limit
      ? div().id("more").cursor_pointer().ml(70).py(8).text_color(t.accent).on_click((_e, cx) => ui.more(cx)).child(`Show the next ${Math.min(150, items.length - limit)} of ${items.length - limit} more events`)
      : div().ml(70).py(4).text_color(t.dim).child(`${items.length - limit} more events in this subagent not shown`));
  }
  return out;
}
