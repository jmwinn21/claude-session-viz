# csviz

See your coding-agent sessions: what each one did, what it cost, which tools it ran, and which
Obsidian notes it touched or is about. Works with Claude Code, OpenCode and pi (see
[Harnesses](#harnesses)).

- `csviz` opens the terminal UI.
- `csviz app` opens the desktop window with the same views plus a session, note and topic graph.
- `csviz serve` serves the desktop UI at http://127.0.0.1:8765 for any browser.
- The **Herdr mod** shows the same views inside the Herdr app.

## Install

Requires Go 1.27.4 or newer (older Go downloads the right toolchain itself when `GOTOOLCHAIN=auto`,
the default) and at least one harness's session store: Claude Code's `~/.claude/projects`,
OpenCode's `~/.local/share/opencode/opencode.db` or pi's `~/.pi/agent/sessions`, found
automatically when present.

```sh
git clone <repo-url> claude-session-viz && cd claude-session-viz
make install   # builds and copies csviz to ~/.local/bin (another folder: make install BINDIR=...)
csviz          # first run imports every session; later runs read only new ones
```

`make install` builds the desktop version when it can (macOS, or Linux with GTK and WebKit
installed) and otherwise the static version without `csviz app`, saying so. To update later:
`git pull && make install`. It works while csviz runs (it renames the new file over the old
one); restart a running `csviz serve` or `csviz app` to use the new build. The Herdr mod runs the
installed csviz, so its newer buttons (Ask Claude, Save as a vault note) need this too.

To choose the build yourself:

- `make app`: everything, including the desktop window. Linux needs gtk3 and webkit2gtk-4.1 (below).
- `make tui`: everything except the desktop window. Static binary, no system libraries, any OS.

Desktop build packages on Linux:

- Arch: `sudo pacman -S gtk3 webkit2gtk-4.1`
- Debian/Ubuntu (and WSL): `sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev`
- Fedora: `sudo dnf install gtk3-devel webkit2gtk4.1-devel`

WSL shows the window only with WSLg (Windows 11). Otherwise use `csviz serve` and open
http://127.0.0.1:8765 in a Windows browser.

On WSL, `csviz app` may print warnings while the window works normally:

- `Overriding existing handler for signal 10`: WebKit prints this on every start. Ignore it.
- `libEGL warning: ... /dev/dri/... Permission denied` (and DRI3 lines): the window fell back to
  CPU rendering, so the graph may be slower. To give it the GPU, run
  `sudo usermod -aG render,video $USER`, then `wsl --shutdown` from Windows and reopen WSL.
  To silence them and keep CPU rendering instead: `LIBGL_ALWAYS_SOFTWARE=1 csviz app`.

Both write the same file, `bin/csviz`; copy it to a folder on your PATH. The `make app` build won't
start at all where GTK and WebKit are missing, which is why `make install` checks first.

`make install` handles macOS.

### Windows

Native, no WSL needed. Download `csviz-windows-amd64.exe` and `csviz-app-windows-amd64.exe` from a
release, or build both from any OS with `make windows` (no C compiler needed):

- `csviz.exe`: the terminal commands (`csviz`, `csviz serve`, `csviz json`, ...) and `csviz app`.
- `csviz-app.exe`: opens the desktop window with no console; pin it to the Start menu or taskbar.

The window uses WebView2, which Windows 10 and 11 include. Config lives in `%AppData%\csviz\`.

Releases: pushing a tag such as `v1.0.0` runs `.github/workflows/release.yml`, which tests and
attaches the Linux desktop, Linux static and two Windows binaries to a GitHub release.

## Usage

```sh
csviz                       # terminal UI
csviz app                   # desktop window (needs the `make app` build)
csviz serve                 # browser view at http://127.0.0.1:8765
csviz serve --addr :9000    # another port; on anything but 127.0.0.1 it warns unless `token` is set
csviz vault [list|add|rm]   # linked Obsidian vaults, see below
csviz json /api/sessions    # print API data as JSON, for scripts
csviz set '{"theme":"dark"}'  # change settings (keys: theme, palette, font, vaults, ignore_skills, projects, opencode, pi, token, peers, share, viewer, viewer_cmd, debug, hide)
csviz open NOTE_ID          # open a note (id from /api/session or /api/graph) with your viewer
csviz digest                # write a note of the last 7 days' sessions into <first vault>/csviz/
csviz note SESSION_ID       # write one session as a note into <first vault>/csviz/sessions/
csviz ask cost              # start Claude Code on the Cost data, asking for improvements (also tools, insights, session ID)
csviz ask cost.prompts      # the same for one section: its id from Settings → Show (cost.day, tools.flow, insights.allow…)
```

The desktop window and `serve` open at once and fill in when the import finishes. Every front end
has these views (the terminal UI has all but Note, Explore, Insights, Graph and Settings, and shows
Insights inside Tools; the Herdr mod all but Note). On a narrow screen the browser view becomes the
phone layout: tabs in a bottom bar, dates under **Dates** at the top, sessions as cards.

- **Sessions:** an activity heatmap and every session, newest first, with its task type, the model
  that cost the most, the skills it ran and a tag for sessions not from Claude Code. Filter by title,
  project, date, model, harness (`opencode`, `pi`), skill or task type
  (`task:<id>` lists one type and its narrower types). Three or more letters also search everything you typed to the harness, and show the matching
  lines (in the Herdr mod, press Enter to search prompts). The desktop and browser table shows 200
  rows, then "Show the next 500"; the Herdr mod shows the first 100 (filter to reach the rest).
  Every table keeps its header row in view as you scroll: on the page in the desktop and browser
  views (inside the table on a phone), inside each table's own scroll area in the Herdr mod, and
  on the Tools tab's tables in the TUI.
- **Session:** your prompts in order, subagents (click to expand), linked notes, topics and related
  sessions. Tool calls are hidden; "Show tool calls" brings them back. Long sessions show 150 events
  at a time in the Herdr mod. Each prompt shows what it cost (every turn until your next prompt,
  subagents included), and failed tool calls show their error. Desktop, browser and Herdr add a chart of
  the context sent per turn and the cost so far, and a **Replay** slider that rewinds the timeline
  to any moment. **Resume:** copy the session's resume command (`claude --resume`,
  `opencode --session` or `pi --session`, desktop and browser),
  press `R` (TUI, returns to csviz when the harness exits) or "Resume in a new tab" (Herdr).
  **Project:** a session filed under the wrong project can be corrected in its Project box
  (desktop, browser, Herdr) or with `P` (TUI). The correction lives in `config.toml`
  (`[project_overrides]`, session id = project), so every later import keeps it; resume still
  runs in the folder the session ran in. Clear the field, or "Back to the folder it ran in", to undo it.
  In the desktop, browser and Herdr views, hover any figure, heading, chart or control for what it
  means and how it is worked out (cost, cache hits, context, touched vs topic-matched notes).
- **Note:** click a note's name in a session, or double-click it in the graph, for every session
  that touched or matched it, with the time and cost of those sessions. "Open note" opens it in your viewer.
- **Live:** sessions written to in the last 30 minutes, read straight from the harnesses' stores
  every few seconds: working or idle, cost and tokens so far, the burn rate in dollars per hour, the last
  prompt and tool call. "Import and
  rebuild graph" adds them to the other views.
- **Cost:** total spend, tokens and cache hits; cost per day, cache hits per day (a drop often
  follows a CLAUDE.md, plugin or hook change), cost by hour of the week (not in the terminal UI), per
  project and per model; the most expensive prompts and sessions.
- **Tools:** calls, failures and median time per tool; skills and slash commands with how many
  sessions ran them, what those sessions cost and when they last ran (click one to list its
  sessions); tool flow, which tool follows which (the diagonal is often a retry); the most-run
  shell commands and most-touched files.
- **Explore** (desktop, browser and Herdr): projects over time as swimlanes, one bar per session; and two
  sessions side by side (cost, prompts, cost per prompt, peak context, tools, failures).
- **Insights:** this week against last week (the 7 days up to the newest session against the 7
  before: sessions, cost and cache hits in total, then per task type and per project, biggest
  cost change first); task types with how many sessions and dollars each one has, and the newest
  sessions with no type (see [Task types](#task-types)); prompts worth a skill (the same opening typed 3+ times in 2+ sessions), a
  permission allowlist of read-only commands you run often that `~/.claude/settings.json` doesn't
  allow yet, ready to paste, and failing tool calls grouped by command with the latest error.
- **Graph** (desktop, browser and Herdr): sessions, notes, topics and projects, and the links between them.
- **Settings** (desktop, browser and Herdr): appearance (follow the system, or Herdr in the mod;
  light; dark), colours (csviz or Omatic), font (csviz, System, Monospace or any installed font by
  name; Herdr applies only a name, the TUI uses the terminal's font), linked vaults, hidden skills, the Claude Code projects
  folder, where each harness's sessions were found, the note viewer, diagnostic logs and **Show**: tick off any view or section you don't use
  and every front end hides it. Changes are saved to `config.toml`; from scripts, use `csviz set '{"theme":"dark"}'`.
  Started with `--vault` or `--projects`, csviz keeps those for the run and greys out vaults and
  the projects folder.

### Harnesses

csviz reads sessions from every coding harness it finds on the machine:

- **Claude Code:** JSONL transcripts in `~/.claude/projects` (the `projects` setting).
- **OpenCode:** the SQLite store `~/.local/share/opencode/opencode.db`. Subagent sessions attach to
  their parent session.
- **pi:** JSONL sessions in `~/.pi/agent/sessions`.

Sessions from every harness mix in all views and link to vault notes the same way; a tag marks the
non-Claude ones and the filter matches the harness name. Tool names are shown in Claude Code's
spelling (`read`, `shell` and `subagent` show as `Read`, `Bash` and `Task`) so tools, files, links
and the tool flow line up across harnesses. Resume uses each harness's own command.

Cost: priced Claude models use the price table as before. A model with no entry there costs what
the harness reported — OpenCode and pi record the actual cost of every turn — and only models with
neither price nor reported cost count as $0 and show in "No price for…". Task types, skills,
hidden skills, the archive and Live all work per harness the same way.

To point csviz at a store somewhere else, or to leave a harness out entirely:

```toml
# ~/.config/csviz/config.toml
opencode = "~/mnt/laptop/opencode.db"   # another location for the OpenCode database
pi = "off"                              # don't read pi sessions at all
```

Both default to their standard location when it exists (the equivalent of `csviz set
'{"pi":"off"}'` works too). Hiding a harness's sessions never deletes or archives them; turning it
back on shows them again. `Settings` lists every harness and where it was found.

### Task types

Every session gets a task type, such as Review, Debug or Release, from `tasks.toml` beside
`config.toml` (`~/.config/csviz/tasks.toml` on Linux). Without the file, csviz uses eight generic
draft types. The Session view shows the type and the evidence for it, for example
`skill /code-review, title: review`.

```toml
[[type]]
id = "pr"                 # what task:pr filters on
label = "PR"              # shown in lists; defaults to the id
broader = "ticket"        # optional parent type: task:ticket also lists PR sessions
alt = ["pr", "pull request"]               # words and phrases, matched as whole words
skills = ["pull-request-descriptions"]     # skills or slash commands, with or without a plugin prefix
projects = ["MyRepo"]                       # project folder name or full path
certified = true          # you checked it; Insights marks the others as drafts
```

How a session is scored: each listed skill it ran is worth 3, a listed project 2, an `alt` word in
the title 2 and an `alt` word in the first 3 prompts 1. The type with the highest score wins if
the score is 2 or more. Ties go to the type listed first. Other types that reached 2 show as "Also".
csviz reads the file again on every import. A file it cannot read gives a warning and the defaults.

**Editing types in csviz** (browser, desktop app, phone and Herdr mod; the terminal UI opens the
file in your editor with `E`): Settings → Task types lists every type with its skills, projects and
words. Open one to change its id, label, broader type, words, skills or projects, or to certify or
delete it; **Add a type** starts a new one. **Save task types** checks the whole list first (ids are
lower-case letters, digits, `-` and `_`; each broader type must exist) and saves nothing if one is
wrong. Renaming a type keeps the sessions set to it by hand; deleting one sends them back to the
rules.

**Fixing one session:** the Session view shows the type, why it got it, and a **Type** picker. Pick
the right type, optionally add words that should have matched (the browser suggests words from the
title that no type lists yet), and **Save type**. In the Herdr mod, type the words first, then click
the type. The words go into that type, so the rules find
similar sessions next time. **By the rules** removes the hand-set type.

A session the rules get wrong can be set by hand. Its type is then "set by hand" and the Session
view still shows what the rules found. The `[overrides]` table holds these, session id = type id:

```toml
[overrides]
"5f0c2b1e-…" = "debug"
```

An override naming a type that no longer exists is ignored. When csviz saves the file, it keeps the
previous version as `tasks.toml.bak`; comments in the file are not kept.

To share task types between machines, keep `tasks.toml` in a synced folder (Syncthing, Dropbox)
and link it into each machine's config folder, for example
`ln -s ~/Sync/csviz/tasks.toml ~/.config/csviz/tasks.toml`. csviz saves through the link, so it stays
a link. Two machines saving at the same moment leave a sync conflict copy to merge by hand.

### Hiding sessions from a skill

Sessions that ran a listed skill or slash command (for example a scheduled `/daily-brief`) are left
out of every view: lists, cost, tools, note links and the graph. Add names in Settings, or:

```sh
csviz set '{"ignore_skills":["daily-brief"]}'
```

`daily-brief` also matches a plugin skill such as `my-plugin:daily-brief`. The whole session is
hidden, so an interactive session where you ran the skill once is hidden too. Sessions archived
before csviz recorded skills (their transcripts already deleted) can't be matched.

### Opening notes in your editor

Settings → "Open notes with": Obsidian (default), the system's default app for `.md` files, or a
command. In a command, `{path}` becomes the note's full path and `$VARIABLES` are expanded; no shell
runs. Presets: `code {path}`, `$TERMINAL -e nvim {path}`, `emacsclient -n {path}`, `zed {path}`,
`subl {path}`. Each machine has its own `config.toml`, so each can use a different editor.

### Weekly digest in your vault

`csviz digest` writes a Markdown note of the last 7 days to `<first vault>/csviz/Claude Code
DATE.md`: totals and the same number of days before them, cost per project, each session with the notes it touched as `[[wikilinks]]`,
and the most expensive prompts. Rerun the same day and it replaces the note. `--days 30` covers
more, `--out PATH` writes elsewhere, `--out -` prints it. Schedule it with cron or Task Scheduler.

One session gets a note of its own with **Save as a vault note** in the Session view (desktop,
browser, Herdr), `N` in the TUI or `csviz note SESSION_ID`: its cost, task type, each prompt with
what it cost and the notes it touched or matched as `[[wikilinks]]`, in
`<first vault>/csviz/sessions/DATE TITLE.md`. Saving it again replaces the note. `--out` works as
for the digest.

### Ask Claude for improvements

**Ask Claude for improvements** on the Cost, Tools, Insights and Session views (`A` in the TUI)
starts Claude Code on that view's data: csviz writes it to `ask-AREA.json` in your cache folder
(`~/.cache/csviz/` on Linux) and passes a prompt that asks for 3 to 5 concrete changes (a
CLAUDE.md line, a skill, a permission rule, a hook, a model choice), each with the numbers behind
it, and to ask before editing anything. The Herdr mod opens it in a new tab and the TUI runs it in
place; the desktop and browser views copy the command (`csviz ask cost`, `csviz ask session ID`)
to paste in a terminal. A session's ask runs in that session's folder, the others in your home
folder.

Each section of Cost, Tools and Insights has its own **Ask Claude** beside its heading (desktop,
browser, Herdr): Claude gets only that section's data and a goal for it, such as cheaper prompts
for Most expensive prompts, a cause for a drop in cache hits, drafted skills for Prompts worth a
skill or a ready allowlist for Permission allowlist. On the command line it is
`csviz ask SECTION`: `cost.day`, `cost.cache`, `cost.hours`, `cost.project`, `cost.model`,
`cost.prompts`, `cost.top`, `tools.calls`, `tools.flow`, `tools.skills`, `tools.bash`,
`insights.trends`, `insights.tasks`, `insights.repeats`, `insights.allow`, `insights.failures`.
The TUI asks about a whole view only. Every ask covers the whole archive, not the date range, and needs `claude` on your PATH. The data
goes to Claude like any prompt you type.

### Diagnostic logs

Settings → "Diagnostic logs" switches on categories: session import, vault indexing, note links per
session, API requests. Lines go to `csviz.log` next to the archive (emptied at start once it passes
5 MB); "Show the log" displays the last 300. Or: `csviz set '{"debug":["import","vault"]}'`.

### Date range (every front end)

The header has **From** and **To** dates. They apply to every view but Live, Session and Settings:
the Sessions list, Note, Cost, Tools, Explore, Insights and the graph. **Clear filters** empties the
dates and the search boxes, and is greyed out while nothing is filtered. A From date after the To
date is read as the days between them. In the TUI: `F` and `T` edit the dates (Enter applies), `x`
clears.

- **Quick ranges:** 7, 30 and 90 days, and this month, under the dates (`D` cycles through them in
  the TUI). Settings → Show → Dates → Quick ranges turns them off.
- **Dates in the address** (browser and desktop): the page keeps them as `#from=…&to=…`, so a reload
  or a link opens on the same range. Settings → Show → Dates turns it off.
- **Keyboard:** Tab reaches session rows, skill rows, heatmap days and swimlane bars; Enter or
  Space opens them.
- The heatmaps (sessions per day, cost by hour) have a legend from the lightest to the darkest shade.
- Settings → Show → Look → "Buttons shrink a little when pressed" turns off the press effect.

### Graph controls (desktop and browser)

- **Show or hide node types** (sessions, notes, topics, projects) with the checkboxes in the legend,
  and edge types (touched, topic match, wikilinks) in the filter bar. The Herdr mod's legend works
  the same way: click a type to hide it. Hide notes and keep topics, and each session links
  straight to the topics of its notes, so you see sessions by tag and folder.
- **Find:** type in "Find in graph" to highlight matching nodes and their neighbours; Enter moves
  the view to the first match; "Hide the rest" shows only them. The Herdr mod has the same box.
- **Graph** (Sigma, WebGL): scroll to zoom, drag to pan, hover for a node's name. Click a node to
  highlight its neighbours, click the background to clear, double-click to open it. A thick line
  means the session touched the note; a thin one means a topic match. Graphs over 1,500 nodes lay
  out in the background for a few seconds while you can already move around.
- **Less noise:** **Min links** hides notes and topics with fewer links (default 2), **Labels**
  sets how many names show, **Spread** sets how far apart nodes settle, **Lines on click only**
  hides lines until you click or find a node. These and the type and edge toggles are remembered.
  The Herdr mod has Min links, Labels and Lines on click only.

Graphs with more than 1,500 nodes open on the last 90 days, with a note saying so; set a From date
in the header to choose another range. The flat layout arranges only the nodes the filters leave visible, and nodes keep their place when
you change a filter.

`csviz json` paths: `/api/sessions`, `/api/stats`, `/api/session?id=ID`, `/api/note?id=NOTE_ID`,
`/api/search?q=TEXT`, `/api/live`, `/api/log`, `/api/graph` (add `?layout=1` for x/y positions),
`/api/settings`. `/api/sessions`, `/api/stats`, `/api/note`, `/api/search` and `/api/graph` take
`from=` and `to=` (`2026-01-31`, inclusive), e.g. `csviz json '/api/stats?from=2026-11-01'`.
Several paths print one JSON array. `/api/live` and `/api/log` alone skip the import.

## csviz on your phone

`csviz serve` is the client-server half: the browser (and a phone) is the client. The safe way to
reach it from your phone is your Tailnet, which also gives the HTTPS an installable app needs:

```sh
csviz serve                                                    # keep it on 127.0.0.1:8765
tailscale serve --bg --https=443 http://127.0.0.1:8765         # https://<host>.<tailnet>.ts.net
```

On the phone (Tailscale installed and on), open `https://<host>.<tailnet>.ts.net` — the startup
message prints the exact name — and use "Add to Home Screen". csviz is a small PWA: it installs
like an app (its own icon, full screen, the interface cached for instant opens) and adapts to the
phone — the views move to a bottom tab bar, the date range sits under **Dates**, and sessions show
as cards. Only your Tailnet can reach it;
`tailscale serve --reset` takes it down. Without Tailscale, `csviz serve --addr 0.0.0.0:8765`
works on a trusted LAN, but set a token first, and serve again to apply it:

```sh
csviz set '{"token":"a-long-random-string"}'
```

Then open `http://<machine>:8765/?token=a-long-random-string` once; a cookie keeps you in for 400 days, also in the installed phone app.
Scripts pass `Authorization: Bearer a-long-random-string`.

## Configure

`~/.config/csviz/config.toml` (macOS: `~/Library/Application Support/csviz/`, Windows: `%AppData%\csviz\`):

```toml
projects = "~/.claude/projects"            # default; the Claude Code projects folder
opencode = ""                              # "" auto-detects ~/.local/share/opencode/opencode.db; "off" or a path
pi       = ""                              # "" auto-detects ~/.pi/agent/sessions; "off" or a path
token    = ""                              # require this token for `csviz serve`; see "csviz on your phone"
peers    = []                              # other csviz servers to merge in; see "Sessions from other machines"
share    = false                           # let peers read this machine's sessions (needs token)
vaults   = ["~/notes", "~/work-vault"]
theme    = "system"                        # system, light or dark (desktop, browser, Herdr mod)
palette  = "csviz"                         # csviz or omatic
font     = "csviz"                         # csviz, system, mono, or a font name such as "Inter"
ignore_skills = ["daily-brief"]            # hide sessions that ran these skills or slash commands
viewer   = "command"                       # obsidian (default), system or command
viewer_cmd = "code {path}"                 # for viewer = "command"
debug    = []                              # diagnostic logs: import, vault, links, api
hide     = ["cost.hours"]                  # views and sections to hide; ids in GET /api/settings "features"

[pricing."claude-opus-5-5"]                # optional, USD per million tokens
input = 4.0
output = 20.0
cache_write_5m = 5.0
cache_write_1h = 8.0
cache_read = 0.20

[project_overrides]                        # written by the session view's Project box
"0b9c6c1e-…" = "~/code/right-project"
```

No config file is needed. Flags override it (see the table below).

### Linking vaults

Every front end (TUI, desktop app, browser view, Herdr mod) reads the one vault list in
`config.toml`. Change it in any of these ways:

```sh
csviz vault add ~/work-vault     # stored as ~/..., so the same config works on other machines
csviz vault rm ~/work-vault
csviz vault                      # list; vaults missing on this machine are marked
```

- In the desktop app or browser view: Settings.
- In the Herdr mod: Settings (type a path or choose a folder).
- By hand: edit `vaults = [...]` in `config.toml`.

Settings, `csviz set` and `csviz vault` rewrite `config.toml` without its comments.

Running apps pick up the change on their next refresh (`r` in the TUI, "Import new sessions" elsewhere).
`--vault PATH` links vaults for one run only.

### Flags

| Flag | Meaning |
|---|---|
| `--vault PATH` | Vault to link. Repeat for several. Replaces the config list for this run. |
| `--projects DIR` | Claude Code projects directory for this run |
| `--store PATH` | Session archive location |
| `--config FILE` | Another config file |
| `--addr HOST:PORT` | Listen address for `serve` |
| `--reset-store` | Rebuild an archive written by an incompatible csviz version |

## Herdr mod

Needs `csviz` on your PATH (either build), then:

```sh
make mod   # links herdr/csviz into ~/.config/herdr-app/mods and runs herdr-app check
```

Open it from the command palette ("Claude sessions (csviz)"), or with
`herdr-app do tab.new --mod csviz --props '{"tab":"Graph"}'` (`tab` picks the view: Sessions,
Session, Live, Cost, Tools, Graph or Settings; `session` opens one session). A session's "Resume in a new tab" runs `claude --resume` in
its project folder; a note opens in your viewer.

If csviz lives somewhere else, the mod asks for its path and remembers it.

## Another machine

1. Clone this repo and run `make install`. On Linux, install the desktop build packages above first
   if you want `csviz app`.
2. `make mod` if the machine runs Herdr.
3. Link that machine's vaults in Settings, or `csviz vault add <path>` for each. Vault paths under your home folder are
   saved as `~/...`, so a synced `config.toml` keeps working when the home folder differs.

Each machine keeps its own archive of its own sessions.

To update a machine: `git pull && make install` in the repo, then restart whatever runs csviz
(`systemctl --user restart csviz` with the unit below; otherwise quit and start `csviz serve` or
`csviz app` again). The Herdr mod is a link to the repo, so it is current after the pull.

To keep `csviz serve` running on Linux, save this as `~/.config/systemd/user/csviz.service`, then
run `systemctl --user enable --now csviz` (and `loginctl enable-linger $USER` to keep it running
while you are logged out):

```ini
[Unit]
Description=csviz serve
After=network.target

[Service]
ExecStart=%h/.local/bin/csviz serve
Restart=on-failure
RestartSec=2

[Install]
WantedBy=default.target
```

## Sessions from other machines

One csviz can show every machine's sessions: each machine runs `csviz serve` (behind
`tailscale serve`, as in "csviz on your phone"), and each lists the others as peers. On every
import a server reads its peers' sessions from `/api/export` and merges them in, tagged with the
machine's name (filter the list with it, e.g. `homelab`). The first import downloads them all;
after that a server asks only for the sessions active since its last import (`?since=`), so a
running app or `serve` stays cheap. They are not archived: a peer that is off drops out until it
answers again, with a warning in the status line.

A machine shares nothing unless its own config opts in, so a work laptop that runs csviz stays
out unless you turn sharing on there. On each machine that should share:

```sh
csviz set '{"share":true}'                                    # off by default; needs a token
csviz set '{"token":"the-same-token-on-every-machine"}'       # peers send it as a Bearer header
csviz set '{"peers":["https://homelab.<tailnet>.ts.net"]}'   # the machines to read from
```

Sharing is also a switch in Settings (desktop, browser and Herdr mod); `share = false` opts a
machine back out. A server never passes on sessions it merged from a peer, so two machines can
list each other. Live shows only this machine's running sessions, and the resume command only
works on the machine the session ran on.

## Session archive

Claude Code deletes transcripts older than `cleanupPeriodDays` (default 30); OpenCode and pi keep
theirs. csviz copies every session it sees into `~/.local/share/csviz/csviz.db` (macOS and Windows: next to the config file).
Sessions stay there after the transcript is deleted and show as "archived". Only new or changed
transcripts are read on each start or refresh. After an upgrade that records something new (such
as the skills a session ran), csviz re-reads every transcript once; on a large archive the first
start after updating is slower.

To keep the raw transcripts longer too (for `claude --resume`), set `"cleanupPeriodDays": 180`
in `~/.claude/settings.json`.

## How sessions link to notes

- **Touched:** the session read, edited or wrote the note, or a shell command named its path.
- **Topic match:** the session's title or first prompts contain the note's title, an alias, or
  its tags. Top 5 per session.

Indexing and matching in detail, with timings: [docs/indexing.md](docs/indexing.md).

A note's topics are its tags and its top-level folder. The graph and the "Related sessions"
list connect sessions that share notes.

## Keys (TUI)

`tab`/`shift+tab` switch view (the last one is Live), `/` filter (3+ letters also search prompts),
`F`/`T` from and to date (Enter applies), `D` quick ranges, `x` clear the dates and the filter,
`enter` open session, `esc` back, `1`-`9` open that note in your viewer, `R` resume the session in
Claude Code, `N` save the session as a vault note, `A` ask Claude for improvements from the view's
data (Session, Cost, Tools; Insights from the others), `t` set the session's task type by hand (then a letter; `a` goes back to the rules),
`P` correct the session's project (Enter saves, empty goes back to the folder it ran in),
`E` edit `tasks.toml` in `$VISUAL` or `$EDITOR` (an edit that doesn't load is undone and kept as
`tasks.toml.rejected`), `r` import new sessions, `q` quit.

## Develop

```sh
make test      # go test ./...
make tui       # rebuild, then run ./bin/csviz
make install   # rebuild and replace the installed csviz
```

This GitHub repo is a read-only mirror: development happens on a private Forgejo, where CI
checks every change. Releases are still built here from the mirrored tags.

See [AGENTS.md](AGENTS.md) for the layout of the code and [docs/indexing.md](docs/indexing.md) for
how vaults are indexed.

## Known limits

- A note touched through a relative path in a shell command (`cd vault && cat note.md`) counts
  as a topic match, not as touched.
- Cache-write prices assume the standard 1.25x (5 min) and 2x (1 h) input multipliers. Check
  them against your bill and override them in `[pricing]` if they differ.
- Models missing from the price table count as $0 and are listed on the Cost view.
- The vault index isn't saved to disk, so every new csviz process reads the whole vault again.
  The Herdr mod runs a new csviz for each load, which makes opening a session take from a fraction
  of a second up to a few seconds on large vaults.
- Herdr stops a mod view that takes over 50 ms to draw ("This view could not be re-rendered"). The
  Herdr mod's graph draws its edges, its nodes and Find's highlight as separate views that Herdr
  keeps between frames, and builds edge lines in the background, so at 800 nodes and 3,600 edges
  panning, zooming and typing in Find take about a fifth of that, and turning an edge type, node
  type or Min links on or off under half. The lines appear a moment after a filter change. Much
  larger graphs can hit the limit: narrow the date range.
- Each new csviz process downloads a peer's sessions whole once (several MB for a few hundred
  sessions); only later imports in the same process are incremental. The Herdr mod starts a new
  process per load, so it pays the full download every time.

## License

MIT, see [LICENSE](LICENSE).
