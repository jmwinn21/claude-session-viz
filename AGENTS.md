# AGENTS.md

csviz reads Claude Code transcripts (`~/.claude/projects/**/*.jsonl`), archives them in SQLite,
links them to Obsidian notes, and shows them in four front ends. User docs: [README.md](README.md).

## Commands

```sh
make test    # go test ./... ; run before every commit (herdr/graph_test.go times the mod's graph
             # pan, zoom and Find frames and its Sessions tab through herdr-app check; skipped without herdr-app)
make tui     # static build to bin/csviz (CGO_ENABLED=0), no desktop window
make app     # desktop build (Wails) to the same bin/csviz, a superset; Linux needs gtk3 + webkit2gtk-4.1
make install # make app if GTK + WebKit are present (or macOS), else make tui; copies to BINDIR (~/.local/bin) as `csviz.new`, then renames it over, so a running csviz doesn't block it ("Text file busy"); a running `csviz serve` (the systemd user unit in README "Another machine") keeps the old build until restarted
make windows # bin/csviz.exe (console) and bin/csviz-app.exe (window, no console), cross-built without cgo
make mod     # link herdr/csviz into Herdr's mods folder and run herdr-app check
go vet ./...
```

Development happens on a private Forgejo; GitHub is a read-only mirror of `main` (and its tags).
`main` there takes changes only through a PR, which must pass `.forgejo/workflows/ci.yml` (vet,
test, govulncheck, `make tui windows`; also weekly). `deps.yml` opens one issue a month when
dependencies or the Go toolchain have updates. Tag pushes still build the release binaries on
GitHub (`.github/workflows/release.yml`) once the mirror syncs.

Try changes against a scratch archive so the real one is untouched:
`go run ./cmd/csviz serve --store /tmp/csviz-test.db --vault internal/link/testdata/vault`.

## Layout

| Path | What it does |
|---|---|
| `cmd/csviz` | CLI entry: `tui`, `app`, `serve`, `vault`, `json`, `set`, `digest`, `ask` (`web.Ask`), `note` (one session as a vault note: `model.SaveSessionNote`, also `POST /api/session-note`). `desktop.go` / `nodesktop.go` switch on the `desktop` build tag |
| `internal/parse` | Claude Code JSONL transcript parser: prompts, tool calls, usage, subagents, skills; plus the shared `Summarize`/`Paths`/`CanonicalTool` helpers every harness uses. Bump `parse.Version` when a Session gains data or any harness's parsing changes, so the store re-reads every transcript once |
| `internal/harness` | The harness sources (Claude Code, OpenCode, pi) behind one `Source` interface (Scan/Recent/Load, store-key Prefix, Path). `Sources(cfg)` auto-detects from the config ("" standard location, "off", or a path); Claude is skipped when its folder is missing. OpenCode reads `opencode.db` with modernc (no cgo; close it after a scan round). pi subagents are plain sessions of their own |
| `internal/store` | SQLite archive (modernc, no cgo): sessions, plus parsed vault notes (`notes.go`) so a new process starts incremental. `Sync(src)` imports one harness source and archives only keys with that source's `Prefix`, so a harness that is off loses no rows. Several csviz processes may share one file: keep WAL, `busy_timeout` and `_txlock=immediate` |
| `internal/vault` | Obsidian vault index: titles, aliases, tags, wikilinks. `Load(root, prev)` reuses notes with unchanged size and mtime and parses the rest on all CPUs. Bump `vault.Version` when a Note gains data, so stored notes are parsed again |
| `internal/link` | Session-to-note links: touched (paths in tool calls) and topic match through `link.Index`, a phrase-to-notes map built once per load. Links are cached per session in the archive (`model/linkcache.go`); bump `link.Version` when matching changes |
| `internal/task` | Task types: `tasks.toml` beside `config.toml` (or `Default()`), `Classify` scores skills, project and `alt` words in the title and first 3 prompts and says why. Computed on every Refresh (not cached); `Snap.Tasks` is shared by every `Range`. `[overrides]` (session id → type) win over the score; `Save` validates, writes `tasks.toml.bak` and replaces the file, following a symlink so a synced, linked file stays linked |
| `internal/stats` | Cost and tool rollups, pricing; `explore.go`: prompt cost, hour of week, tool flow, repeated prompts, allowlist suggestions, failures; `trend.go`: `Weekly`, 7 days against the 7 before per key (`Snap.WeekTotal`/`WeekTasks`/`WeekProject`, anchored on the newest session so a past date range still compares its own last week) |
| `internal/graph` | Graph elements and a server-side layout (`Layout`) for front ends without a layout engine |
| `internal/model` | Immutable snapshot every front end renders. `Refresh` re-imports, re-reads the config (vaults, projects, `ignore_skills`), drops hidden-skill sessions and keeps the last vaults for reuse. `Snap.Search` scans prompts; `Model.Live` parses recently written transcripts directly `Snap()` blocks until the first Refresh, so `app` and `serve` start before the import |
| `internal/config` | `config.toml` load/save (`Set` rewrites one key); paths are stored as `~/...` so configs move between machines. `project_overrides` (session id → project) holds projects corrected by hand |
| `internal/diag` | Diagnostic logs by category (`debug` in config.toml) to `csviz.log` next to the archive; never stderr, the TUI owns it |
| `internal/osopen` | Opens URIs, and notes with the viewer from Settings (`Note`): Obsidian, system app or a `{path}` command, no shell |
| `internal/tui` | Bubble Tea UI |
| `internal/web` | HTTP API (`/api/*`) plus the embedded browser/desktop UI in `assets/`. `settings.go` validates and saves Settings (`GET`/`POST /api/settings`), including `task_types` (the whole list plus renames) and `task_override` (one session's type and words for it), which write `tasks.toml` and Refresh, and `project_override` (one session's project, `model.SetProject`, also the TUI's `P`), which writes `config.toml` and Refresh. `ask.go` (`Ask`, `AskAreas`) writes one area's API data to `<cache>/csviz/ask-AREA.json` and returns the `claude` command that reads it; `csviz ask`, the TUI's `A`, the Herdr mod's tab and the browser's copied command all go through it, so a new area is one `AskAreas` entry plus a button in each front end. A section's area id is its feature id (`cost.prompts`; `tools.calls` is the only one with no feature), and every field it sends needs an `askHelp` line (`ask_test.go` checks). `features.go` lists every view and section Settings can hide (`hide` in config.toml); a new one gets an id there and an `on(id)` / `Shows(id)` check in every front end. `auth.go` (`Protect`) gates `csviz serve` with the config `token`; `csviz json` stays unguarded. `/api/export` serves this machine's own sessions to peers only with `share = true` and a token; `Refresh` merges each `peers` URL's export, setting `Session.Machine` (empty for local sessions), and never re-exports them. After the first fetch a process asks `?since=` (the last export's `as_of`, less a minute) and gets only sessions active since then plus every id, so deletions drop (`model.syncPeer`). The UI is also the phone PWA: `manifest.webmanifest`, `sw.js` (cache-first shell; bump `CACHE` when shell assets change), `icon-*.png` (from `make icons`) |
| `tools/genicons` | Draws the PWA icons (rounded square, heatmap strip) with the stdlib image package; `make icons` regenerates them |
| `herdr/csviz` | Herdr mod (JS, GPUI elements, no DOM). Reads data with `csviz json /api/...` and saves settings with `csviz set JSON` |
| `herdr/graph_test.go` | Render-cost check for the mod: runs `testdata/graphcheck` (a made-up graph) and `testdata/listcheck` (made-up sessions; the Sessions tab shows 100 rows to fit the budget) through `herdr-app check` |

Vault indexing and topic matching, with timings and known weaknesses: [docs/indexing.md](docs/indexing.md).

## Rules

- **Keep it minimal.** Standard library first, no new dependencies for what a few lines can do.
  Mark deliberate shortcuts with a `ponytail:` comment naming the limit.
- **One API, many front ends.** Data shapes live in `internal/web` handlers; the browser UI, desktop
  app and Herdr mod all read them. Change a shape, update every reader.
- **Web assets are vendored and embedded** (`sigma` + `graphology` for the graph, the font). No CDN,
  no build step. Rebuild the binary to see asset changes.
- **The phone layout is CSS on the same DOM:** `#tabs` and `#rangedrop` are `display: contents` on
  the desktop rail and fixed bars at ≤860px, so keep their ids and the `.mi`/`.c-*` cell classes in
  `drawSessions` matching `style.css`; the session card's meta line is the `.mline` span (hidden on
  desktop). `#sessions tbody` must stay `minmax(0, 1fr)` or path-like titles widen the page.
- **Linking changes must not change links by accident.** Before and after, run
  `csviz json /api/graph` and compare the element sets (docs/indexing.md, section 7).
- **`/api/live` and `/api/log` need no snapshot** (`web.NoSnap`), so `csviz json` skips the import for
  them and the Herdr mod can poll Live cheaply. Keep it that way.
- **Windows is native:** no cgo in the Windows build, no POSIX-only paths or commands outside a
  `runtime.GOOS` check. Check with `make windows`.
- **A hand-corrected project is applied after import, never stored in the archive:**
  `model.SetProjects` copies the session with `Project` set and the recorded folder in `Cwd`, in
  `Refresh` and in `Live`. Anything that runs in the session's folder (resume, ask) uses
  `Session.Dir()`, not `Project`.
- **Every table has a sticky header.** Browser: `thead th` is `position: sticky`, and `table` must
  stay `overflow: clip` (not `hidden`, which makes the table the scroll box). Herdr mod: build a
  table with `grid(id, ghead(t, cells), rows)` (the header sits above the rows' own scroll area).
  TUI: start a viewport table's header line with `head(...)`; `sticky()` pins it.
- **Session view hover help** lives in `SHELP`, once in `internal/web/assets/app.js` and once in
  `herdr/csviz/main.js`. Change a calculation, update both texts. A new figure in that view gets one.
- **Tool names are canonicalized at parse time** to Claude Code's spelling (`read`→`Read`,
  `shell`→`Bash`, `subagent`→`Task`, `parse.CanonicalTool`), so link kinds, `stats.TopBash` and the
  tool flow need no harness cases. Unknown names pass through.
- **Cost falls back to the harness.** `Turn.Cost` holds the actual cost a harness reported
  (OpenCode, pi); `stats.Rows` uses it only for models missing from the price table, so Claude
  prices still win and "No price for…" means neither source has a number.
- **Herdr mod:** `render` re-runs on every Herdr state change, so keep it cheap (cap long lists).
  Herdr interrupts a render after 50 ms, and `window.paint_path` makes one host call per path
  command on every render: cache work between renders (the graph keeps `this.scene` and its
  paths, in percent of a square so zoom only resizes them, with edges chained to cut commands;
  edges, nodes and Find's highlight are retained views, `GraphEdges`, `GraphNodes`, `GraphHot` and
  `GraphLit`, made with `cx.new` in `init`, so pan and zoom only move their square; edge paths are
  built by `buildPaths` in a task, never in a render, yielding every 600 edges because Herdr
  interrupts a task step after 50 ms too) and keep `herdr/graph_test.go` passing. Never store `cx`. Herdr refuses `set_props` during a render and callbacks outside one, so `graphView` redraws the layers with `cx.notify(layer)` from a `cx.spawn` whose body first awaits `cx.sleep(0)` (a task body starts inside the render that spawned it; an update there throws and kills the task silently, which hid the edge lines; `TestGraphTasksYieldBeforeRedraw` checks), node clicks are hit-tested on the canvas, and `testdata/graphcheck` builds its first frame with `graphScene()`, not a render, in `init`. `gpui-kit.d.ts` is generated by Herdr and gitignored. Check with
  `herdr-app check herdr/csviz`.
- **No personal data in the repo.** Test fixtures use made-up notes and sessions
  (`internal/*/testdata`). Never commit real transcripts, vault notes, archive files or screenshots
  of them.
- Tests are small and table-free: one test per behaviour that would break silently.
- **Docs before every commit.** README.md (user docs) and AGENTS.md (layout, commands, rules) must
  describe the change being committed. Code review checks this: a change that leaves either one
  out of date is not done.
