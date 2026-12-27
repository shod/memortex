package tui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// Status screen (spec US4, FR-030 to FR-032, research R6).

// statusState is the status screen state (data-model.md, "StatusState").
//
// @created-by T029
// @modified-by T031
// @spec FR-030
type statusState struct {
	last    apiproto.Status // the latest Status answer
	updated time.Time       // when that answer arrived; shown as "updated 3 s ago"
	syncing map[string]bool // sources between sync.started and sync.finished
	// showInfo tells that the info block replaces the warnings area. Key i toggles it.
	//
	// @created-by T015
	// @spec FR-012
	showInfo bool
}

// syncData is the data of a sync.started and a sync.finished event.
//
// @created-by T031
// @spec FR-031
type syncData struct {
	Source string `json:"source"`
}

// maxSyncing bounds the syncing set, so a stream of started events without a
// finished one cannot grow it without end.
//
// @created-by T031
const maxSyncing = 32

// applyStatus keeps a Status answer and the time it arrived.
//
// @created-by T031
// @spec FR-030
func (m *Model) applyStatus(st apiproto.Status) {
	m.status.last = st
	m.status.updated = m.now()
}

// onSyncEvent moves a source into or out of the syncing set at once, without a
// Status call (US4 scenario 2). The event is already sanitized.
//
// @created-by T031
// @spec FR-031
func (m *Model) onSyncEvent(ev apiproto.Event) {
	var d syncData
	if err := json.Unmarshal(ev.Data, &d); err != nil || d.Source == "" {
		return
	}
	switch ev.Name {
	case apiproto.EventSyncStarted:
		if m.status.syncing == nil {
			m.status.syncing = map[string]bool{}
		}
		if len(m.status.syncing) < maxSyncing {
			m.status.syncing[d.Source] = true
		}
	case apiproto.EventSyncFinished:
		delete(m.status.syncing, d.Source)
	}
}

// clearSyncing forgets the syncing set. It runs when events may have been lost
// (a closed stream, a "dropped" event), so a source never stays "syncing" after
// a missed sync.finished.
//
// @created-by T031
// @spec FR-031
func (m *Model) clearSyncing() { m.status.syncing = nil }

// reloadStatus asks for the status again; the answer arrives as statusRefreshMsg.
//
// @created-by T031
// @spec FR-008
func (m *Model) reloadStatus() tea.Cmd { return refreshStatusCmd(m.backend) }

// Layout of the status text (contracts/ui-visual.md, Status): the label column
// is 15 cells wide after a two-cell indent, so the values start at column 17.
//
// @created-by T025
const (
	statusIndent  = 2
	statusLabelW  = 15
	statusValueAt = statusIndent + statusLabelW
	statusGroup   = "   " // the gap between the queue groups
)

// statusRows returns the rows of one status line: the dim label in its column,
// then the first value; later values continue under the first one.
//
// @created-by T025
// @spec FR-027
func (m Model) statusRows(label string, values []string) []string {
	if len(values) == 0 {
		values = []string{""}
	}
	rows := make([]string, len(values))
	for i, v := range values {
		lead := strings.Repeat(" ", statusValueAt)
		if i == 0 {
			lead = strings.Repeat(" ", statusIndent) + m.theme.dim.Render(fitLine(label, statusLabelW))
		}
		rows[i] = m.cardRow(lead + v)
	}
	return rows
}

// statusBody draws the status screen (contracts/ui-visual.md, Status): the
// state line, then the sections Pipeline, Interfaces and Warnings N (or Info
// when the info block is on). Every row is cut to the frame width. The screen
// has no keys of its own and calls no control method (FR-032). The "updated N s
// ago" text moves because the 500 ms status tick makes Bubble Tea draw the view
// again, also on a connected model.
//
// @created-by T031
// @modified-by T056
// @modified-by T058
// @modified-by T025
// @modified-by T050
// @modified-by T023
// @spec FR-030 FR-031 FR-032 FR-027 FR-028 FR-029 FR-009
func (m Model) statusBody() string {
	if m.status.updated.IsZero() {
		return "Loading status…"
	}
	th, st := m.theme, m.status.last
	cw := m.cardWidth()
	vw := max(1, cw-statusValueAt)
	local := func(t apiproto.Time) string { return t.In(m.loc).Format("2006-01-02 15:04") }
	var lines []string
	section := func(title string) {
		lines = append(lines, rowMark, m.cardRow(sectionTitle(title, cw, th)))
	}
	plain := func(label, text string, s lipgloss.Style) {
		lines = append(lines, m.statusRows(label, styleLines(wrapPlain(text, vw), s))...)
	}

	// State line: the state, version, start time and the age of the answer.
	stateSt := th.warn
	switch st.State {
	case "running":
		stateSt = th.ok
	case "failed", "error":
		stateSt = th.bad
	}
	head := stateSt.Inherit(th.title).Render(th.glyphs.on + " " + oneLine(st.State))
	info := ""
	// The short edition (CE or EE) follows the version; an old daemon or an
	// unknown value shows nothing.
	// @modified-by T003
	ver := ""
	if v := oneLine(st.Version); v != "" {
		ver = "v" + v
	}
	if ed := apiproto.EditionShort(st.Edition); ed != "" {
		if ver != "" {
			ver += " "
		}
		ver += ed
	}
	if ver != "" {
		info += "   " + ver
	}
	info += "   up since " + local(st.StartedAt) + m.staleMark()
	age := max(0, int(m.now().Sub(m.status.updated)/time.Second))
	lines = append(lines, m.cardRow(rightAlign(head+th.dim.Render(info), th.dim.Render(fmt.Sprintf("updated %d s ago", age)), cw)))

	// Pipeline: cards, queue meters, carder, user pause flag, running syncs and
	// the collectors that are off.
	section("Pipeline")
	plain("cards", strconv.Itoa(st.CardsTotal), th.fg)
	group := func(n int, word string, s lipgloss.Style) string {
		text := fmt.Sprintf("%d %s", n, word)
		if cells := filledBoxes(n, meterCells, s, th.glyphs); cells != "" {
			return cells + " " + text
		}
		return text
	}
	queue := strings.Join([]string{
		group(st.Queue.Pending, "pending", th.warn),
		group(st.Queue.Processing, "processing", th.accent),
		group(st.Queue.Failed, "failed", th.bad),
	}, statusGroup)
	lines = append(lines, m.statusRows("queue", []string{queue})...)
	lines = append(lines, m.statusRows("carder", []string{m.carderText(st.Carder, local)})...)
	paused := "no"
	if st.Paused {
		paused = th.warn.Render("yes")
	}
	lines = append(lines, m.statusRows("paused", []string{paused})...)
	if names := m.syncingNames(); len(names) > 0 {
		plain("syncing", strings.Join(names, ", "), th.accent)
	}
	lines = append(lines, m.collectorOffRows(st.CollectorsOff, cw)...)

	// Interfaces: the API, the MCP failures and the exchange block.
	section("Interfaces")
	lines = append(lines, m.statusRows("api", []string{m.apiText(st.API)})...)
	lines = append(lines, m.statusRows("mcp", m.mcpText(st.MCPFailures, local, vw))...)
	if st.Quality != nil { // an old daemon sends no quality object
		style := th.fg
		if st.Quality.Status == "failed" {
			style = th.warn
		}
		plain("quality", qualityText(st.Quality, m.now()), style)
	}
	for i, l := range exchangeLines(st.Exchange, local) {
		l = strings.TrimSpace(l)
		if i == 0 {
			plain("exchange", strings.TrimPrefix(l, "exchange: "), th.fg)
			continue
		}
		// The details sit one level under the label, so a long count line fits.
		style := th.dim
		if strings.HasPrefix(l, "warning:") {
			style = th.warn
		}
		for _, w := range wrapPlain(l, max(1, cw-2*statusIndent)) {
			lines = append(lines, m.cardRow(strings.Repeat(" ", 2*statusIndent)+style.Render(w)))
		}
	}

	// The info block is hidden while the daemon is unavailable (stale screen).
	// @modified-by T015 @modified-by review-024-phase-4 @spec FR-012
	if m.status.showInfo && !m.stale {
		section("Info")
		lines = append(lines, m.infoRows(infoLines(st.Info, st.API))...)
	} else {
		lines = append(lines, m.warningRows(max(1, m.height-2-len(lines)-2), cw)...)
	}
	return strings.Join(lines, "\n")
}

// collectorOffRows returns one row per collector that is off in the config, with
// its stored counts (contracts/outputs.md of feature 042, TUI). The row is dim,
// because an off collector is not a failure. A row wider than the frame wraps,
// so no count is lost. Without entries it returns no row.
//
// @created-by T023
// @spec FR-009
func (m Model) collectorOffRows(off []apiproto.CollectorOff, cw int) []string {
	indent := strings.Repeat(" ", statusIndent)
	var rows []string
	for _, c := range off {
		text := fmt.Sprintf("%s  disabled (config) · %d sessions · %d cards · %d waiting",
			oneLine(c.Kind), c.Sessions, c.Cards, c.Waiting)
		for _, l := range wrapPlain(text, max(1, cw-statusIndent)) {
			rows = append(rows, m.cardRow(indent+m.theme.dim.Render(l)))
		}
	}
	return rows
}

// carderText returns the carder value: a paused carder as "◇ paused · reason"
// (the mark in warn), then the resume time in dim; other states as they are.
//
// @created-by T025
// @spec FR-028
func (m Model) carderText(c apiproto.CarderStatus, local func(apiproto.Time) string) string {
	th := m.theme
	text := oneLine(c.State)
	if reason, ok := strings.CutPrefix(text, "paused_"); ok {
		text = th.warn.Render(th.glyphs.paused+" paused") + th.dim.Render(" · ") + reason
	}
	if c.ResumeAt != nil {
		text += th.dim.Render(" — resumes " + local(*c.ResumeAt))
	}
	return text
}

// apiText returns the api value: a state glyph (ok when on, bad when failed),
// the state, and the address or the reason.
//
// @created-by T025
// @spec FR-029
func (m Model) apiText(a apiproto.APIStatus) string {
	th := m.theme
	glyph := th.dim
	switch a.State {
	case apiproto.APIOn:
		glyph = th.ok
	case apiproto.APIFailed:
		glyph = th.bad
	}
	text := glyph.Render(th.glyphs.on) + " " + oneLine(a.State)
	switch {
	case a.State == apiproto.APIOn && a.Addr != "":
		text += "  " + oneLine(a.Addr)
	case a.Reason != "":
		text += " (" + oneLine(a.Reason) + ")"
	}
	return text
}

// mcpText returns the mcp value: "● N failures in 24 h" (bad bold above zero,
// ok at zero), then the last failure in dim, wrapped to vw cells per row.
//
// @created-by T025
// @spec FR-029
func (m Model) mcpText(f apiproto.MCPFailures, local func(apiproto.Time) string, vw int) []string {
	th := m.theme
	count, last := mcpFailuresText(f, local)
	style := th.ok
	if f.Count24h > 0 {
		style = th.bad.Inherit(th.title)
	}
	values := []string{style.Render(th.glyphs.on + " " + count)}
	if last != "" {
		// The last failure wraps onto continuation rows, so no text is lost.
		values = append(values, styleLines(wrapPlain(last, vw), th.dim)...)
	}
	return values
}

// qualityAgo returns the age of a build as short relative text. The wording
// matches the CLI status line.
//
// @created-by T050
// @spec FR-008
func qualityAgo(builtAt, now time.Time) string {
	d := now.Sub(builtAt)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min ago"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h ago"
	default:
		return strconv.Itoa(int(d/(24*time.Hour))) + " d ago"
	}
}

// qualityText describes the card quality for the quality row. The wording
// matches the CLI status line: a failure shows its error class, and the counts
// of the last good build follow it when a build exists.
//
// @created-by T050
// @spec FR-008
func qualityText(q *apiproto.QualityStatus, now time.Time) string {
	counts := func() string {
		text := fmt.Sprintf("thin %d%% · dup groups %d · unused %d · wrong %d", q.ThinPct, q.DupGroups, q.Unused, q.Wrong)
		if q.BuiltAt != nil {
			text += " · built " + qualityAgo(q.BuiltAt.Time, now)
		}
		return text
	}
	failed := "last build failed"
	if class := oneLine(q.ErrorClass); class != "" {
		failed += " (" + class + ")"
	}
	switch {
	case q.Status == "failed" && q.BuiltAt != nil:
		return failed + " · " + counts()
	case q.Status == "failed":
		return failed
	case q.Status == "never" || q.BuiltAt == nil:
		return "not built yet"
	default:
		return counts()
	}
}

// infoRows returns the rows of the Info section. Each info line keeps its text
// (features 024 and 025 check it); the label before the first colon is dim.
//
// @created-by T025
// @spec FR-029
func (m Model) infoRows(infos []string) []string {
	rows := make([]string, len(infos))
	for i, l := range infos {
		if label, rest, ok := strings.Cut(l, ":"); ok {
			l = m.theme.dim.Render(label+":") + rest
		}
		rows[i] = m.cardRow(strings.Repeat(" ", statusIndent) + l)
	}
	return rows
}

// mcpFailuresText describes the MCP failures for the status screen: the count
// in 24 h, and the last failure (tool, local time, error) when the count is
// above 0, else "". The wording of the last failure matches the CLI status line.
//
// @created-by T056
// @modified-by T025
// @spec FR-052
func mcpFailuresText(f apiproto.MCPFailures, local func(apiproto.Time) string) (count, last string) {
	noun := "failures"
	if f.Count24h == 1 {
		noun = "failure"
	}
	count = fmt.Sprintf("%d %s in 24 h", f.Count24h, noun)
	if f.Count24h > 0 && f.Last != nil {
		last = "last: " + oneLine(f.Last.Tool) + " at " + local(f.Last.At) + " — " + oneLine(f.Last.Error)
	}
	return count, last
}

// exchangeLines returns the exchange block of the status screen: the header
// line, and when the exchange is on, the last run, the counts and one line per
// warning. It returns nothing when the daemon sends no exchange object. The
// wording matches the status command.
//
// @created-by T058
// @spec FR-017
func exchangeLines(ex *apiproto.ExchangeStatus, local func(apiproto.Time) string) []string {
	if ex == nil {
		return nil
	}
	if !ex.Enabled {
		return []string{"exchange: off (sync.dir is not set)"}
	}
	head := "exchange: on"
	if in := ex.Instance; in != nil {
		id := []rune(oneLine(in.ID))
		short := ""
		if len(id) > 0 {
			short = ", " + string(id[:min(8, len(id))]) + "…"
		}
		head += " (" + oneLine(in.Name) + short + ")"
	}
	out := []string{head, "  " + exportFilterText(ex.ExportProjects)} // @modified-by T021 @spec FR-011
	if lr := ex.LastRun; lr != nil {
		out = append(out,
			"  last run: "+local(lr.FinishedAt)+" ("+oneLine(lr.Trigger)+"), "+oneLine(lr.Status),
			fmt.Sprintf("  export: written %d, updated %d, tombstones %d", lr.Export.Written, lr.Export.Updated, lr.Export.Tombstones),
			fmt.Sprintf("  import: imported %d, updated %d, deleted %d, unchanged %d, skipped %d, failed %d",
				lr.Import.Imported, lr.Import.Updated, lr.Import.Deleted, lr.Import.Unchanged, lr.Import.Skipped, lr.Import.Failed))
	}
	for _, w := range ex.Warnings {
		out = append(out, "  warning: "+oneLine(w.Location())+": "+oneLine(w.Message))
	}
	if n := ex.MoreWarnings(); n > 0 {
		out = append(out, fmt.Sprintf("  ... and %d more warnings", n))
	}
	return out
}

// exportFilterText returns the export filter line: the sanitized slugs joined
// by a comma, or "all projects" for an empty list.
//
// @created-by T021
// @spec FR-011
func exportFilterText(slugs []string) string {
	if len(slugs) == 0 {
		return "Export filter: all projects"
	}
	clean := make([]string, len(slugs))
	for i, s := range slugs {
		clean[i] = oneLine(s)
	}
	return "Export filter: " + strings.Join(clean, ", ")
}

// syncingNames returns the sorted, sanitized names of the syncing sources.
//
// @created-by T031
func (m Model) syncingNames() []string {
	names := make([]string, 0, len(m.status.syncing))
	for s := range m.status.syncing {
		names = append(names, oneLine(s)) // @modified-by review-phase-6
	}
	sort.Strings(names)
	return names
}

// warningRows returns the Warnings N section: the title (in warn when there
// are warnings), then one "▲ source kind: message" row per warning that fits in
// room rows; the rest becomes "… and N more". Without warnings it shows "none".
//
// @created-by T031
// @modified-by T025
// @spec FR-030 FR-029
func (m Model) warningRows(room, cw int) []string {
	th := m.theme
	ws := m.status.last.Warnings
	titleTheme := th
	if len(ws) > 0 {
		titleTheme.sectionTitle = th.warn.Inherit(th.title)
	}
	indent := strings.Repeat(" ", statusIndent)
	out := []string{rowMark, m.cardRow(sectionTitle(fmt.Sprintf("Warnings %d", len(ws)), cw, titleTheme))}
	if len(ws) == 0 {
		return append(out, m.cardRow(indent+th.dim.Render("none")))
	}
	shown := len(ws)
	if shown > room {
		shown = max(0, room-1)
	}
	for _, w := range ws[:shown] {
		out = append(out, m.cardRow(indent+th.warn.Render(th.glyphs.warning)+
			" "+oneLine(w.Source)+" "+oneLine(w.Kind)+": "+oneLine(w.Message)))
	}
	if shown < len(ws) {
		out = append(out, m.cardRow(indent+th.dim.Render(fmt.Sprintf("… and %d more", len(ws)-shown))))
	}
	return out
}

// infoLines returns the info block of the status screen (contracts/ui-info.md):
// the files and locations of the daemon, with the same wording as the panel.
// Without an info object (an old daemon) it returns one "not available" line.
// All values pass oneLine, so control characters are removed.
//
// @created-by T015
// @spec FR-012 FR-014 FR-016
func infoLines(info *apiproto.DaemonInfo, api apiproto.APIStatus) []string {
	if info == nil {
		return []string{"info: not available (update the daemon)"}
	}
	cfg := oneLine(info.ConfigPath)
	if !info.ConfigExists {
		cfg += " (not found)"
	}
	port := "api port: " + strconv.Itoa(info.APIPort) + "  " + oneLine(api.State)
	if api.State == apiproto.APIFailed && api.Reason != "" {
		port += "  (" + oneLine(api.Reason) + ")"
	}
	exchange := "exchange: off — set [sync] dir in the config file"
	if info.SyncDir != "" {
		exchange = "exchange: on, folder " + oneLine(info.SyncDir)
	}
	return []string{
		"config:   " + cfg,
		"data:     " + oneLine(info.DataDir),
		"log:      " + oneLine(info.LogPath),
		"token:    " + oneLine(info.TokenPath),
		port,
		"instance: " + oneLine(info.InstanceName),
		exchange,
	}
}

// oneLine sanitizes API text and joins it into one line.
//
// @created-by T031
func oneLine(s string) string { return strings.Join(strings.Fields(sanitize(s)), " ") }
