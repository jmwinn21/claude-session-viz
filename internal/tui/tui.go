// Package tui is the Bubble Tea front end.
package tui

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"csviz/internal/harness"
	"csviz/internal/link"
	"csviz/internal/model"
	"csviz/internal/parse"
	"csviz/internal/stats"
	"csviz/internal/task"
	"csviz/internal/web"
)

var (
	tabNames = []string{"Sessions", "Session", "Cost", "Tools", "Live"}
	// tabFeature: the Settings feature that hides each tab ("" for always shown)
	tabFeature = []string{"", "", "view.cost", "view.tools", "view.live"}
	activeT    = lipgloss.NewStyle().Bold(true).Reverse(true).Padding(0, 1)
	tabT       = lipgloss.NewStyle().Padding(0, 1).Faint(true)
	errT       = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	dimT       = lipgloss.NewStyle().Faint(true)
	boldT      = lipgloss.NewStyle().Bold(true)
	heat       = []string{"·", "░", "▒", "▓", "█"}
)

type refreshed struct{ err error }
type resumed struct{ err error }
type asked struct{ err error }
type liveTick struct{}

const liveTab = 4

func tickLive() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return liveTick{} })
}

type ui struct {
	m        *model.Model
	tab      int
	table    table.Model
	filter   textinput.Model
	from, to textinput.Model // the header's date range, YYYY-MM-DD; applied on enter
	rows     []*stats.Row
	curID    string
	notes    []link.Match
	vp       viewport.Model
	status   string
	applied  [2]string // from and to as last applied, so esc can undo an edit
	preset   int       // the next quick range D applies, an index into presets
	picking  bool      // t on a session: the next letter picks its task type
	lines    []string  // the viewport's content, and which lines are table headers (sticky)
	heads    []int
	proj     textinput.Model // P on a session: its project, saved on enter ("" = the recorded folder)
}

func Run(m *model.Model) error {
	u := &ui{m: m, filter: textinput.New(), from: dateInput(), to: dateInput(), proj: textinput.New(), vp: viewport.New(80, 20)}
	u.proj.Prompt = ""
	u.filter.Placeholder = "/ to filter by title, project, date, model or skill"
	u.table = table.New(table.WithColumns(columns(100)), table.WithFocused(true))
	u.reload()
	_, err := tea.NewProgram(u, tea.WithAltScreen()).Run()
	return err
}

func (u *ui) Init() tea.Cmd { return nil }

// presets are the quick ranges D cycles through; days 0 is this month
var presets = []struct {
	name string
	days int
}{{"last 7 days", 7}, {"last 30 days", 30}, {"last 90 days", 90}, {"this month", 0}}

func dateInput() textinput.Model {
	t := textinput.New()
	t.Placeholder, t.CharLimit, t.Width, t.Prompt = "YYYY-MM-DD", 10, 10, ""
	return t
}

// projKey edits the open session's project: enter saves it in config.toml and re-imports, esc cancels.
func (u *ui) projKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		u.proj.Blur()
		if err := model.SetProject(u.m.ConfigPath, u.curID, u.proj.Value()); err != nil {
			u.status = "project not saved: " + err.Error()
			u.setContent()
			return nil
		}
		u.status = "project saved"
		return func() tea.Msg { return refreshed{u.m.Refresh()} }
	case "esc":
		u.proj.Blur()
		u.setContent()
		return nil
	}
	var cmd tea.Cmd
	u.proj, cmd = u.proj.Update(msg)
	u.setContent()
	return cmd
}

// snap is the Snap cut to the header's dates; every tab but Session and Live reads it.
func (u *ui) snap() *model.Snap { return u.m.Snap().Range(u.applied[0], u.applied[1]) }

// dateKey edits a focused date field: enter applies it if it is a date (or empty), esc undoes.
func (u *ui) dateKey(in *textinput.Model, msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		if _, err := time.Parse("2006-01-02", in.Value()); in.Value() != "" && err != nil {
			u.status = "dates look like 2026-01-31"
			return nil
		}
		in.Blur()
		u.applied = [2]string{u.from.Value(), u.to.Value()}
		u.reload()
		u.setContent()
		return nil
	case "esc":
		u.from.SetValue(u.applied[0])
		u.to.SetValue(u.applied[1])
		in.Blur()
		return nil
	}
	var cmd tea.Cmd
	*in, cmd = in.Update(msg)
	return cmd
}

func columns(w int) []table.Column {
	title := max(20, w-16-14-12-12-7-8-6-6-20)
	return []table.Column{{Title: "Start", Width: 16}, {Title: "Project", Width: 14}, {Title: "Title", Width: title}, {Title: "Task", Width: 12}, {Title: "Model", Width: 12},
		{Title: "Dur", Width: 7}, {Title: "Cost", Width: 8}, {Title: "Tools", Width: 6}, {Title: "Notes", Width: 6}}
}

func (u *ui) reload() {
	s := u.snap()
	q := strings.ToLower(u.filter.Value())
	inPrompts := map[string]bool{} // 3+ letters also search what you typed to Claude
	if len([]rune(q)) >= 3 && s.Shows("sessions.search") {
		for _, h := range s.Search(q, 0) {
			inPrompts[h.Row.S.ID] = true
		}
	}
	u.rows = nil
	var trs []table.Row
	for i := range s.Rows {
		r := &s.Rows[i]
		start := r.S.Start.Local().Format("2006-01-02 15:04")
		task, ids := s.Task(r.S.ID)
		if q != "" && !inPrompts[r.S.ID] && !strings.Contains(strings.ToLower(r.S.Title+" "+r.S.Project+" "+start+" "+r.MainModel()+" "+harness.Of(r.S)+" "+harness.Label(r.S)+" "+r.S.Machine+" "+strings.Join(r.S.Skills, " ")+" "+task+" task:"+strings.Join(ids, " task:")), q) {
			continue
		}
		u.rows = append(u.rows, r)
		title := r.S.Title
		if r.S.Archived {
			title += " [archived]"
		}
		if !s.Shows("sessions.task") {
			task = ""
		}
		trs = append(trs, table.Row{start, base(r.S.Project), title, task, modelCol(s, r), fmtDur(r.Duration), fmt.Sprintf("$%.2f", r.Cost),
			fmt.Sprint(r.ToolCount), fmt.Sprint(len(s.Links[r.S.ID].All()))})
	}
	u.table.SetRows(trs)
	u.status = fmt.Sprintf("%d sessions%s, %d imported, %d archived, loaded in %s", len(s.Rows), u.rangeNote(), s.Sync.Parsed, s.Sync.Archived, s.Took.Round(time.Millisecond))
	if len(s.Warnings) > 0 {
		u.status += "  ⚠ " + strings.Join(s.Warnings, "; ")
	}
}

// rangeNote describes the applied dates for the status line, "" when there are none.
func (u *ui) rangeNote() string {
	f, t := u.applied[0], u.applied[1]
	switch {
	case f == "" && t == "":
		return ""
	case t == "":
		return " since " + f
	case f == "":
		return " until " + t
	}
	return " from " + f + " to " + t
}

// modelCol is the session's main model for the list, blank when Settings hides it.
func modelCol(s *model.Snap, r *stats.Row) string {
	if !s.Shows("sessions.model") {
		return ""
	}
	return strings.TrimPrefix(r.MainModel(), "claude-")
}

func (u *ui) setContent() {
	s := u.snap()
	var c string
	switch u.tab {
	case 1:
		c = u.renderSession(u.m.Snap()) // a session opened is shown whatever the dates
	case 2:
		c = renderCost(s)
	case 3:
		c = renderTools(s)
	case liveTab:
		c = u.renderLive()
	}
	u.setLines(c)
	u.vp.GotoTop()
}

// setLines puts c in the viewport, noting the table header lines head marked.
func (u *ui) setLines(c string) {
	u.lines, u.heads = strings.Split(c, "\n"), nil
	for i, l := range u.lines {
		if rest, ok := strings.CutPrefix(l, headMark); ok {
			u.lines[i], u.heads = rest, append(u.heads, i)
		}
	}
	u.vp.SetContent(strings.Join(u.lines, "\n"))
}

// headMark starts a table's header line in viewport content (head); setContent takes it out.
const headMark = "\x1f"

func head(s string) string { return headMark + boldT.Render(s) }

// sticky is the viewport with the header of the table its top line is in pinned over that line,
// once the header has scrolled off. A blank line ends a table.
func (u *ui) sticky() string {
	v, top, h := u.vp.View(), u.vp.YOffset, -1
	for _, i := range u.heads {
		if i < top {
			h = i
		}
	}
	if h < 0 {
		return v
	}
	for _, l := range u.lines[h+1 : min(top+1, len(u.lines))] {
		if strings.TrimSpace(l) == "" {
			return v
		}
	}
	_, rest, _ := strings.Cut(v, "\n")
	return u.lines[h] + "\n" + rest
}

func (u *ui) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		u.table.SetColumns(columns(msg.Width))
		u.table.SetHeight(max(5, msg.Height-12)) // tabs 1 + heatmap 7 + filter 1 + status 1 + header 2
		u.vp.Width, u.vp.Height = msg.Width, msg.Height-2
		u.setContent()
		return u, nil
	case refreshed:
		if msg.err != nil {
			u.status = "refresh failed: " + msg.err.Error()
		} else {
			u.reload()
			u.setContent()
		}
		return u, nil
	case edited:
		u.status = msg.status
		return u, func() tea.Msg { return refreshed{u.m.Refresh()} }
	case asked:
		u.status = "back from Claude"
		if msg.err != nil {
			u.status = "ask failed: " + msg.err.Error()
		}
		return u, nil
	case resumed:
		u.status = "back from the resumed session"
		if msg.err != nil {
			u.status = "resume failed: " + msg.err.Error()
		}
		return u, nil
	case liveTick:
		if u.tab != liveTab {
			return u, nil
		}
		y := u.vp.YOffset
		u.setContent()
		u.vp.SetYOffset(y)
		return u, tickLive()
	case tea.KeyMsg:
		k := msg.String()
		if u.from.Focused() {
			return u, u.dateKey(&u.from, msg)
		}
		if u.to.Focused() {
			return u, u.dateKey(&u.to, msg)
		}
		if u.proj.Focused() {
			return u, u.projKey(msg)
		}
		if u.filter.Focused() {
			if k == "enter" || k == "esc" {
				u.filter.Blur()
				return u, nil
			}
			var cmd tea.Cmd
			u.filter, cmd = u.filter.Update(msg)
			u.reload()
			return u, cmd
		}
		// ponytail: one letter per type, so past 25 types the later ones show as symbols; page it if that happens
		if u.picking { // a: back to the rules, b on: the types in file order; anything else cancels
			u.picking = false
			s := u.m.Snap()
			i := int(k[0]) - 'b'
			if len(k) != 1 || i < -1 || i >= len(s.TaskSet.Types) {
				u.setContent()
				return u, nil
			}
			typ := ""
			if i >= 0 {
				typ = s.TaskSet.Types[i].ID
			}
			if err := task.SetOverride(model.TasksPath(u.m.ConfigPath), u.curID, typ, nil); err != nil {
				u.status = "type not saved: " + err.Error()
				u.setContent()
				return u, nil
			}
			u.status = "task type saved"
			return u, func() tea.Msg { return refreshed{u.m.Refresh()} }
		}
		switch {
		case k == "t" && u.tab == 1 && u.m.Snap().Shows("sessions.task") && u.m.ConfigPath != "":
			u.picking = true
			u.setContent()
			return u, nil
		case k == "P" && u.tab == 1 && u.m.ConfigPath != "":
			if r, ok := u.m.Snap().ByID[u.curID]; ok {
				u.proj.SetValue(r.S.Project)
				u.proj.CursorEnd()
				u.proj.Focus()
				u.setContent()
			}
			return u, textinput.Blink
		case k == "E" && u.m.ConfigPath != "":
			return u, editTasks(model.TasksPath(u.m.ConfigPath))
		case k == "q" || k == "ctrl+c":
			return u, tea.Quit
		case k == "tab" || k == "shift+tab":
			d := 1
			if k == "shift+tab" {
				d = len(tabNames) - 1
			}
			u.tab = (u.tab + d) % len(tabNames)
			for s := u.m.Snap(); !s.Shows(tabFeature[u.tab]); { // skip views Settings hides
				u.tab = (u.tab + d) % len(tabNames)
			}
			u.setContent()
			if u.tab == liveTab {
				return u, tickLive()
			}
			return u, nil
		case k == "r":
			u.status = "importing new sessions…"
			return u, func() tea.Msg { return refreshed{u.m.Refresh()} }
		case k == "F" || k == "T":
			in := &u.from
			if k == "T" {
				in = &u.to
			}
			in.Focus()
			in.CursorEnd()
			return u, textinput.Blink
		case k == "D" && u.m.Snap().Shows("range.presets"): // quick ranges, one per press
			p := presets[u.preset%len(presets)]
			u.preset++
			d := time.Now().AddDate(0, 0, 1-p.days)
			if p.days == 0 {
				d = d.AddDate(0, 0, 1-d.Day()) // this month
			}
			u.from.SetValue(d.Format("2006-01-02"))
			u.to.SetValue("")
			u.applied = [2]string{u.from.Value(), ""}
			u.status = "dates: " + p.name
			u.reload()
			u.setContent()
			return u, nil
		case k == "x": // clear filters: dates and the Sessions filter
			u.from.SetValue("")
			u.to.SetValue("")
			u.filter.SetValue("")
			u.applied = [2]string{}
			u.reload()
			u.setContent()
			return u, nil
		case k == "/" && u.tab == 0:
			u.filter.Focus()
			return u, textinput.Blink
		case k == "enter" && u.tab == 0 && len(u.rows) > 0:
			u.curID, u.tab = u.rows[u.table.Cursor()].S.ID, 1
			u.setContent()
			return u, nil
		case k == "R" && u.tab == 1:
			r, ok := u.m.Snap().ByID[u.curID]
			if !ok {
				return u, nil
			}
			name, args := harness.ResumeArgs(r.S)
			c := exec.Command(name, args...)
			c.Dir = r.S.Dir()
			return u, tea.ExecProcess(c, func(err error) tea.Msg { return resumed{err} })
		case k == "A": // Claude Code on this view's data: Session, Cost, Tools; the rest ask about Insights
			area, id := "insights", ""
			switch tabNames[u.tab] {
			case "Session":
				area, id = "session", u.curID
			case "Cost":
				area = "cost"
			case "Tools":
				area = "tools"
			}
			argv, dir, err := web.Ask(u.m, area, id)
			if err != nil {
				u.status = "ask: " + err.Error()
				return u, nil
			}
			c := exec.Command(argv[0], argv[1:]...)
			c.Dir = dir
			return u, tea.ExecProcess(c, func(err error) tea.Msg { return asked{err} })
		case k == "N" && u.tab == 1:
			if path, err := u.m.SaveSessionNote(u.curID, ""); err != nil {
				u.status = "note not saved: " + err.Error()
			} else {
				u.status = "saved " + path
			}
			return u, nil
		case k == "esc" && u.tab == 1:
			u.tab = 0
			return u, nil
		case u.tab == 1 && len(k) == 1 && k[0] >= '1' && k[0] <= '9':
			if i := int(k[0] - '1'); i < len(u.notes) {
				n := u.notes[i]
				if err := u.m.OpenNote(n.Vault, n.Note); err != nil {
					u.status = "could not open note: " + err.Error()
				}
			}
			return u, nil
		}
	}
	var cmd tea.Cmd
	if u.tab == 0 {
		u.table, cmd = u.table.Update(msg)
	} else {
		u.vp, cmd = u.vp.Update(msg)
	}
	return u, cmd
}

func (u *ui) View() string {
	var tabs []string
	snap := u.snap()
	for i, n := range tabNames {
		if !snap.Shows(tabFeature[i]) {
			continue
		}
		st := tabT
		if i == u.tab {
			st = activeT
		}
		tabs = append(tabs, st.Render(n))
	}
	if u.tab != 1 && u.tab != liveTab { // the dates don't apply to Session and Live
		keys := "  x clear"
		if snap.Shows("range.presets") {
			keys += "  D 7/30/90 days, month"
		}
		tabs = append(tabs, dimT.Render("   F from ")+u.from.View()+dimT.Render("  T to ")+u.to.View()+dimT.Render(keys))
	}
	body := u.sticky()
	if u.tab == 0 {
		body = u.filter.View() + "\n" + u.table.View()
		if snap.Shows("sessions.heatmap") {
			body = heatmap(snap) + body
		}
	}
	help := "tab: switch  /: filter (3+ letters search prompts too)  F/T: from/to date  D: quick ranges  x: clear filters  enter: open  esc: back  1-9: open note  R: resume in its harness  N: save as a vault note  A: ask Claude about this view  t: set task type  P: correct project  E: edit task types  r: refresh  q: quit"
	return lipgloss.JoinHorizontal(lipgloss.Top, tabs...) + "\n" + body + "\n" + dimT.Render(u.status+"   "+help)
}

func heatmap(s *model.Snap) string {
	counts, mx := map[string]int{}, 1
	for _, d := range s.ByDay {
		counts[d.Key] = d.Sessions
		mx = max(mx, d.Sessions)
	}
	today := time.Now()
	start := today.AddDate(0, 0, -7*25-int(today.Weekday()))
	var b strings.Builder
	for dow, name := range []string{"Su", "Mo", "Tu", "We", "Th", "Fr", "Sa"} {
		b.WriteString(dimT.Render(name) + " ")
		for wk := 0; wk < 26; wk++ {
			d := start.AddDate(0, 0, wk*7+dow)
			if d.After(today) {
				break
			}
			n, lvl := counts[d.Format("2006-01-02")], 0
			if n > 0 {
				lvl = (4*n + mx - 1) / mx
			}
			b.WriteString(heat[lvl] + " ")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (u *ui) renderSession(s *model.Snap) string {
	r, ok := s.ByID[u.curID]
	if !ok {
		return "Pick a session on the Sessions tab and press enter."
	}
	u.notes = s.Links[u.curID].All()
	var b strings.Builder
	machine := ""
	if r.S.Machine != "" {
		machine = "@" + r.S.Machine + "   "
	}
	fmt.Fprintf(&b, "%s\n%s\n\n", boldT.Render(r.S.Title), dimT.Render(fmt.Sprintf("%s%s   %s   %s   %s   $%.2f   %s tokens   %.0f%% cache hits",
		machine, harness.Label(r.S), r.S.Project, r.S.Start.Local().Format("2006-01-02 15:04"), fmtDur(r.Duration), r.Cost, fmtTok(r.Usage.Total()), r.CacheHit*100)))
	switch {
	case u.proj.Focused():
		b.WriteString(boldT.Render("Project ") + u.proj.View() + dimT.Render("   enter: save (empty: the folder it ran in)   esc: cancel") + "\n")
	case r.S.Cwd != "":
		b.WriteString(boldT.Render("Project") + " " + r.S.Project + dimT.Render(" set by hand; ran in "+r.S.Cwd+"   P: change") + "\n")
	default:
		b.WriteString(dimT.Render("P: correct the project") + "\n")
	}
	if tr := s.Tasks[u.curID]; s.Shows("sessions.task") {
		if tr.Primary == "" {
			b.WriteString(boldT.Render("Task") + dimT.Render(" none matched") + "\n")
		} else {
			b.WriteString(boldT.Render("Task") + " " + s.TaskSet.Label(tr.Primary) + dimT.Render(" ("+strings.Join(tr.Why, ", ")+")") + "\n")
		}
		if tr.ByHand {
			auto := "no type"
			if tr.Auto != "" {
				auto = s.TaskSet.Label(tr.Auto) + " (" + strings.Join(tr.AutoWhy, ", ") + ")"
			}
			b.WriteString(dimT.Render("  the rules said: "+auto) + "\n")
		}
		if u.picking {
			opts := []string{"a by the rules"}
			for i, t := range s.TaskSet.Types {
				opts = append(opts, fmt.Sprintf("%c %s", 'b'+i, s.TaskSet.Label(t.ID)))
			}
			b.WriteString(boldT.Render("  Set the type: ") + strings.Join(opts, "   ") + dimT.Render("   (other key: cancel)") + "\n")
		} else {
			b.WriteString(dimT.Render("  t: set the type by hand   E: edit the task types") + "\n")
		}
	}
	b.WriteString(boldT.Render("Vault notes") + "\n")
	if len(u.notes) == 0 {
		b.WriteString(dimT.Render("  none linked") + "\n")
	}
	for i, n := range u.notes {
		fmt.Fprintf(&b, "  %d %s %s\n", i+1, n.Note.Title, dimT.Render("("+n.Kind+") "+n.Vault.Name+"/"+n.Note.Rel))
	}
	if t := s.Topics(u.curID); len(t) > 0 && s.Shows("session.related") {
		b.WriteString(boldT.Render("Topics") + " " + strings.Join(t, " ") + "\n")
	}
	if rel := s.RelatedSessions(u.curID, 5); len(rel) > 0 && s.Shows("session.related") {
		b.WriteString(boldT.Render("Related sessions") + "\n")
		for _, x := range rel {
			fmt.Fprintf(&b, "  %s %s\n", x.S.Start.Local().Format("01-02"), x.S.Title)
		}
	}
	b.WriteString("\n" + boldT.Render("Timeline") + "\n")
	var pc []float64
	if s.Shows("session.cost") {
		pc = stats.PromptCosts(r.S, s.Prices)
	}
	timeline(&b, r.S, "", pc)
	return b.String()
}

type event struct {
	t    time.Time
	line string
	sub  *parse.Session
}

// timeline prints prompts, tool calls and subagents in time order; pc is each prompt's cost (nil hides it).
func timeline(b *strings.Builder, s *parse.Session, indent string, pc []float64) {
	var evs []event
	for i, p := range s.Prompts {
		l := boldT.Render("▶ " + parse.Truncate(p.Text, 110))
		if pc != nil {
			l += dimT.Render(fmt.Sprintf("  $%.2f", pc[i]))
		}
		evs = append(evs, event{t: p.Time, line: l})
	}
	for _, t := range s.Tools {
		l := fmt.Sprintf("  %s %s %s", t.Name, dimT.Render(fmtDur(t.Duration)), parse.Truncate(t.Summary, 90))
		if t.IsError {
			l = errT.Render(l + " ✗ " + parse.Truncate(cmp.Or(t.Error, "failed"), 80))
		}
		evs = append(evs, event{t: t.Start, line: l})
	}
	for _, sub := range s.Subagents {
		evs = append(evs, event{t: sub.Start, sub: sub})
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].t.Before(evs[j].t) })
	for _, e := range evs {
		ts := dimT.Render(e.t.Local().Format("15:04:05"))
		if e.sub != nil {
			fmt.Fprintf(b, "%s%s ┌ subagent: %s\n", indent, ts, e.sub.Title)
			timeline(b, e.sub, indent+"│ ", nil)
			continue
		}
		fmt.Fprintf(b, "%s%s %s\n", indent, ts, e.line)
	}
}

// renderLive lists sessions written to in the last 30 minutes; the Live tab redraws every 2 s.
func (u *ui) renderLive() string {
	rows, err := u.m.Live(30 * time.Minute)
	if err != nil {
		return errT.Render(err.Error())
	}
	var b strings.Builder
	b.WriteString(boldT.Render("Live: sessions written to in the last 30 minutes") + "\n\n")
	if len(rows) == 0 {
		b.WriteString(dimT.Render("No session is running. Start Claude Code and it shows up here within a few seconds.") + "\n")
	}
	for _, r := range rows {
		idle := time.Since(r.Active)
		state := dimT.Render(fmt.Sprintf("idle %s", fmtDur(idle.Round(time.Second))))
		if idle < 90*time.Second {
			state = boldT.Render("● working")
		}
		fmt.Fprintf(&b, "%s  %s  %s\n", state, boldT.Render(r.S.Title), dimT.Render(base(r.S.Project)))
		burn := ""
		if sn := u.m.Peek(); sn == nil || sn.Shows("live.burn") {
			if h := time.Since(r.S.Start).Hours(); h > 0.05 && r.Cost > 0 {
				burn = fmt.Sprintf("   $%.2f/hour", r.Cost/h)
			}
		}
		fmt.Fprintf(&b, "  $%.2f   %s tokens   %d turns   %d tool calls   started %s%s\n", r.Cost, fmtTok(r.Usage.Total()), len(r.S.Turns), r.ToolCount, r.S.Start.Local().Format("15:04"), burn)
		if p := r.S.Prompts; len(p) > 0 {
			fmt.Fprintf(&b, "  ▶ %s\n", parse.Truncate(p[len(p)-1].Text, 110))
		}
		b.WriteString("\n")
	}
	b.WriteString(dimT.Render("Press r to import these into the Sessions list."))
	return b.String()
}

func renderCost(s *model.Snap) string {
	var b strings.Builder
	var total float64
	var u parse.Usage
	for _, d := range s.ByDay {
		total += d.Cost
		u.Add(d.Usage)
	}
	fmt.Fprintf(&b, "%s $%.2f   output %s tokens   %.0f%% of input served from cache\n", boldT.Render("Total"), total, fmtTok(u.Output), stats.CacheHit(u)*100)
	days := s.ByDay[max(0, len(s.ByDay)-30):]
	section := func(id, title string) bool {
		if !s.Shows(id) {
			return false
		}
		b.WriteString("\n" + boldT.Render(title) + "\n")
		return true
	}
	bars := func(rows []stats.Agg, label func(stats.Agg) string, val func(stats.Agg) float64, f string) {
		mx := 0.0
		for _, r := range rows {
			mx = max(mx, val(r))
		}
		for _, r := range rows {
			fmt.Fprintf(&b, "  %-24s %-30s "+f+"\n", parse.Truncate(label(r), 24), bar(val(r), mx, 30), val(r))
		}
	}
	if section("cost.day", "Cost per day, last 30 days with sessions") {
		bars(days, func(d stats.Agg) string { return d.Key[5:] }, func(d stats.Agg) float64 { return d.Cost }, "$%.2f")
	}
	if section("cost.cache", "Input served from cache, per day") {
		bars(days, func(d stats.Agg) string { return d.Key[5:] }, func(d stats.Agg) float64 { return stats.CacheHit(d.Usage) * 100 }, "%.0f%%")
	}
	if section("cost.project", "Cost per project") {
		projs := slices.Clone(s.ByProject)
		sort.Slice(projs, func(i, j int) bool { return projs[i].Cost > projs[j].Cost })
		bars(projs, func(p stats.Agg) string { return base(p.Key) }, func(p stats.Agg) float64 { return p.Cost }, "$%.2f")
	}
	if section("cost.model", "Cost per model") {
		bars(s.ByModel, func(m stats.Agg) string {
			return fmt.Sprintf("%s · %d", strings.TrimPrefix(m.Key, "claude-"), m.Sessions)
		}, func(m stats.Agg) float64 { return m.Cost }, "$%.2f")
	}
	if section("cost.prompts", "Most expensive prompts (each covers every turn until your next prompt)") {
		for _, p := range s.TopPrompts[:min(10, len(s.TopPrompts))] {
			fmt.Fprintf(&b, "  $%7.2f  %s  %s\n", p.Cost, p.Time[5:10], parse.Truncate(strings.Join(strings.Fields(p.Text), " "), 90))
		}
	}
	if section("cost.top", "Most expensive sessions") {
		for _, r := range stats.TopByCost(s.Rows, 10) {
			fmt.Fprintf(&b, "  $%7.2f  %s  %s\n", r.Cost, r.S.Start.Local().Format("01-02"), r.S.Title)
		}
	}
	if len(s.Unpriced) > 0 {
		b.WriteString("\n" + dimT.Render("No price for "+strings.Join(s.Unpriced, ", ")+"; counted as $0. Add them under [pricing] in config.toml.") + "\n")
	}
	return b.String()
}

func renderTools(s *model.Snap) string {
	var b strings.Builder
	b.WriteString(head(fmt.Sprintf("  %-32s %7s %10s %8s", "Tool", "Calls", "Failed", "Median")) + "\n")
	for _, t := range s.Tools {
		errs := fmt.Sprintf("%10d", t.Errors)
		if t.Errors > 0 {
			errs = errT.Render(fmt.Sprintf("%5d %3.0f%%", t.Errors, 100*float64(t.Errors)/float64(t.Calls)))
		}
		fmt.Fprintf(&b, "  %-32s %7d %s %8s\n", parse.Truncate(t.Name, 32), t.Calls, errs, fmtDur(t.Median))
	}
	if s.Shows("tools.flow") && len(s.Flow) > 0 {
		b.WriteString("\n" + boldT.Render("Tool flow: which tool follows which") + "\n")
		for _, f := range s.Flow[:min(15, len(s.Flow))] {
			fmt.Fprintf(&b, "  %6d  %s → %s\n", f.N, f.From, f.To)
		}
	}
	if s.Shows("tools.skills") && len(s.Skills) > 0 {
		b.WriteString("\n" + head(fmt.Sprintf("  %-32s %8s %10s  %s", "Skill", "Sessions", "Cost", "Last run")) + "\n")
		for _, k := range s.Skills {
			fmt.Fprintf(&b, "  %-32s %8d %10s  %s\n", parse.Truncate("/"+k.Name, 32), k.Sessions, fmt.Sprintf("$%.2f", k.Cost), k.Last)
		}
	}
	if s.Shows("tools.bash") {
		for _, sec := range []struct {
			title string
			c     []stats.Count
		}{{"Most-run shell commands", s.Bash}, {"Most-touched files", s.Files}} {
			b.WriteString("\n" + boldT.Render(sec.title) + "\n")
			for _, c := range sec.c {
				fmt.Fprintf(&b, "  %5d  %s\n", c.N, c.Key)
			}
		}
	}
	if s.Shows("view.insights") {
		if w := s.WeekTotal; s.Shows("insights.trends") && w.Sessions+w.PrevSessions > 0 {
			fmt.Fprintf(&b, "\n%s %s\n", boldT.Render("This week against last week"), dimT.Render(fmt.Sprintf("7 days to %s vs the 7 before; cache hits %.0f%% (%.0f%%)", s.WeekEnd.Local().Format("2006-01-02"), 100*w.CacheHit, 100*w.PrevCacheHit)))
			line := func(kind string, x stats.Trend) {
				fmt.Fprintf(&b, "  %4d (%4d)  $%8.2f ($%8.2f) %+9.2f  %s %s\n", x.Sessions, x.PrevSessions, x.Cost, x.PrevCost, x.Cost-x.PrevCost, dimT.Render(kind), parse.Truncate(x.Key, 30))
			}
			line("all", w)
			for _, x := range s.WeekTasks[:min(8, len(s.WeekTasks))] {
				line("task", x)
			}
			for _, x := range s.WeekProject[:min(8, len(s.WeekProject))] {
				line("project", x)
			}
		}
		if s.Shows("insights.tasks") && s.TaskSet != nil {
			n := len(s.Rows) - len(s.Unclassified)
			fmt.Fprintf(&b, "\n%s %s\n", boldT.Render("Task types"), dimT.Render(fmt.Sprintf("%d of %d sessions typed; filter with task:<id>", n, len(s.Rows))))
			for _, x := range s.TaskStats {
				status := ""
				if !x.Certified {
					status = dimT.Render(" draft")
				}
				fmt.Fprintf(&b, "  %5d  $%8.2f  %-24s%s\n", x.Sessions, x.Cost, parse.Truncate(x.Label+" ("+x.ID+")", 24), status)
			}
			for _, r := range s.Unclassified[:min(10, len(s.Unclassified))] {
				fmt.Fprintf(&b, "  %s %s %s\n", dimT.Render("untyped"), r.S.Start.Local().Format("01-02"), r.S.Title)
			}
		}
		if s.Shows("insights.failures") && len(s.Failures) > 0 {
			b.WriteString("\n" + boldT.Render("Failing tool calls") + "\n")
			for _, f := range s.Failures[:min(15, len(s.Failures))] {
				fmt.Fprintf(&b, "  %5d  %-24s %s\n", f.N, parse.Truncate(f.Tool+" "+f.Key, 24), dimT.Render(parse.Truncate(f.Error, 80)))
			}
		}
		if s.Shows("insights.allow") && len(s.Allow) > 0 {
			b.WriteString("\n" + boldT.Render("Read-only commands not in ~/.claude/settings.json permissions.allow") + "\n")
			for _, a := range s.Allow {
				fmt.Fprintf(&b, "  %5d  %s\n", a.N, a.Rule)
			}
		}
		if s.Shows("insights.repeats") && len(s.Repeats) > 0 {
			b.WriteString("\n" + boldT.Render("Prompts worth a skill (same opening, 3+ times)") + "\n")
			for _, r := range s.Repeats {
				fmt.Fprintf(&b, "  %5d  %s…\n", r.N, r.Key)
			}
		}
	}
	return b.String()
}

func bar(v, mx float64, w int) string {
	if mx <= 0 {
		return ""
	}
	return strings.Repeat("█", int(v/mx*float64(w)))
}

func base(p string) string {
	if i := strings.LastIndexByte(strings.TrimRight(p, "/"), '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

func fmtDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%.1fh", d.Hours())
	}
}

func fmtTok(n int64) string {
	switch {
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprint(n)
}

type edited struct{ status string }

// editTasks opens tasks.toml in $VISUAL or $EDITOR (the defaults first, when there is no file).
// An edit that no longer loads is undone: the previous file comes back and the edit is kept as
// tasks.toml.rejected. A good edit keeps the previous file as tasks.toml.bak.
func editTasks(path string) tea.Cmd {
	if _, err := os.Stat(path); err != nil {
		if err := task.Save(path, task.Default().Types, nil); err != nil {
			return func() tea.Msg { return edited{"could not create " + path + ": " + err.Error()} }
		}
	}
	prev, err := os.ReadFile(path)
	if err != nil {
		return func() tea.Msg { return edited{err.Error()} }
	}
	ed := strings.Fields(cmp.Or(os.Getenv("VISUAL"), os.Getenv("EDITOR"), map[bool]string{true: "notepad", false: "vi"}[runtime.GOOS == "windows"]))
	return tea.ExecProcess(exec.Command(ed[0], append(ed[1:], path)...), func(err error) tea.Msg {
		if err != nil {
			return edited{"editor: " + err.Error()}
		}
		return edited{checkEdit(path, prev)}
	})
}

// checkEdit keeps a tasks.toml edit that loads (prev goes to .bak) and undoes one that doesn't.
func checkEdit(path string, prev []byte) string {
	now, _ := os.ReadFile(path)
	if string(now) == string(prev) {
		return "task types unchanged"
	}
	if _, err := task.Load(path); err != nil {
		os.WriteFile(path+".rejected", now, 0o644)
		os.WriteFile(path, prev, 0o644)
		return err.Error() + "; previous file restored, your edit is in tasks.toml.rejected"
	}
	os.WriteFile(path+".bak", prev, 0o644)
	return "task types saved"
}
