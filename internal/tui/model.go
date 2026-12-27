package tui

import (
	"context"
	"errors"
	"os"
	"sort"
	"time"

	keybind "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Window limits (research R10) and call limits.
//
// @created-by T010
const (
	minWidth    = 80
	minHeight   = 24
	callTimeout = 10 * time.Second
)

// screen identifies the visible screen (data-model.md, "Root model").
//
// @created-by T009
type screen int

// The screens of the TUI.
//
// @created-by T009
const (
	screenSearch screen = iota
	screenCard
	screenFeed
	screenStatus
)

// connPhase is the phase of the connection state machine (research R5).
//
// @created-by T009
type connPhase int

// The connection phases.
//
// @created-by T009
const (
	phaseConnecting connPhase = iota
	phaseConnected
	phaseNotRunning
	phaseRefused
	phaseError
)

// connState is the connection state (data-model.md, "ConnState"). It never
// holds the token.
//
// @created-by T009
// @modified-by T010
// @modified-by T021
// @modified-by T023
type connState struct {
	phase   connPhase
	addr    string // the API address from Status, when connected
	errCode string // the API error code, when phase is phaseError

	// The fields below are declared by the T021 stub; T023 gives them behavior.
	attempt   int       // failed tries since the last success; picks the retry interval (R5)
	nextRetry time.Time // time of the next automatic retry, shown in the header

	// @created-by T023
	setup     bool // the daemon files are missing: show the "not set up" message (FR-004)
	authTried bool // one 401 was already answered with a Rediscover and a new try
}

// searchState is the search screen state (data-model.md, "SearchState").
//
// @created-by T009
//
// @modified-by T015
// @modified-by T018
type searchState struct {
	input textinput.Model // the query text

	// The fields below are declared by the T015 stub; T018 gives them behavior.
	project   string               // project filter, "" means all projects (FR-010)
	typ       string               // card type filter, "" means all types (FR-010)
	limit     int                  // result limit: 8, then 20, then 50 (FR-012)
	seq       int                  // number of the latest search (R7)
	searching bool                 // true while the latest search runs
	hits      []apiproto.SearchHit // hits of the latest answer
	selected  int                  // index in hits
	offset    int                  // first visible hit; follows the selection (review-phase-3)
	picker    *pickerState         // the open filter picker, or nil

	// @created-by T018
	searched bool                  // true once an answer was applied; an empty list then means "no cards found" (FR-013)
	last     apiproto.SearchParams // the query and filters of the latest search
	cancel   context.CancelFunc    // cancels the request of the latest search (R7)
}

// Model is the root Bubble Tea model (data-model.md, "Root model").
//
// Later tasks add the screens and their messages. Model is a value type;
// Update returns a new Model.
//
// @created-by T008
// @modified-by T009
// @modified-by T010
// @modified-by review-phase-4
// @modified-by T026
// @modified-by T029
type Model struct {
	backend Backend
	now     func() time.Time
	loc     *time.Location

	width, height int

	screen   screen
	conn     connState
	search   searchState
	card     cardState   // the card screen, added by T016
	feed     feedState   // the recent feed, declared by T026
	status   statusState // the status screen, declared by T029
	projects []string    // sorted project slugs seen in any answer (R8)
	stream   EventStream
	showHelp bool // the full key help is open

	// statusDirty is set by events that change the status; a 500 ms tick then
	// reloads it (R6).
	//
	// @created-by T011
	statusDirty bool

	// tickOn is set once the 500 ms status tick loop runs, so a reconnect does
	// not start a second loop.
	//
	// @created-by T012
	tickOn bool

	// tick schedules msg after d. Every timer of the model goes through it (the
	// retry, redraw, status and reopen ticks), so tests can record the delay and
	// fire the message by hand and never start a real timer. newModel sets the
	// default (tea.Tick).
	//
	// @created-by T021
	// @modified-by review-phase-4
	tick func(d time.Duration, msg tea.Msg) tea.Cmd

	// redrawOn is set while the 1 s redraw loop runs, so the header countdown
	// moves; the loop stops once the connection is up.
	//
	// @created-by T023
	redrawOn bool

	// stale is true while the connection is not up and data of an earlier
	// connection is on screen (FR-008). onConnLost sets it; reconnected clears it.
	//
	// @created-by T022
	// @modified-by T024
	stale bool

	// reopens counts the quick stream closes in a row (a stream that lived less
	// than streamHealthyAfter and delivered no event). It picks the reopen delay;
	// an event, a healthy stream or a lost connection resets it. streamAt is the
	// time the current stream was opened.
	//
	// @created-by review-phase-4
	reopens  int
	streamAt time.Time

	// wait returns the command that waits for the next event of a stream. The
	// default is waitEvent; tests replace it with a wait that never blocks.
	//
	// @created-by review-phase-4
	wait func(EventStream) tea.Cmd

	keys  keyMap
	theme theme

	// ascii selects the ASCII glyph set; Main sets it from the environment.
	//
	// @created-by T008
	// @spec FR-002
	ascii bool

	// noColor keeps the NoTTY theme and ignores the terminal color profile;
	// Main sets it when NO_COLOR is set and not empty.
	//
	// @created-by T019
	// @spec FR-005
	noColor bool
}

// newModel builds the root model with plain (no color) styles; Main switches
// the color on for a real terminal. The backend, the clock and the location
// are injected so tests can fix all three (R9).
//
// @created-by T008
// @modified-by T009
// @modified-by T010
// @modified-by T023
// @modified-by review-phase-4
// @modified-by T007
// @modified-by T008
func newModel(b Backend, now func() time.Time, loc *time.Location) Model {
	return Model{
		backend: b, now: now, loc: loc,
		tick: func(d time.Duration, msg tea.Msg) tea.Cmd {
			return tea.Tick(d, func(time.Time) tea.Msg { return msg })
		},
		wait:   waitEvent,
		screen: screenSearch,
		conn:   connState{phase: phaseConnecting},
		search: searchState{input: textinput.New(), limit: defaultLimit},
		keys:   defaultKeys(),
		theme:  newTheme(colorprofile.NoTTY, false),
	}
}

// statusMsg is the answer of the connect command.
//
// @created-by T010
type statusMsg struct {
	status apiproto.Status
	err    error
}

// projectsMsg is the answer of the Projects call that fills the project list.
//
// @created-by T013
// @modified-by T014
// @spec FR-004
type projectsMsg struct {
	list apiproto.ProjectList
	err  error
}

// connectCmd calls Rediscover and then Status (research R5).
//
// @created-by T010
func connectCmd(b Backend) tea.Cmd {
	return func() tea.Msg {
		if err := b.Rediscover(); err != nil {
			return statusMsg{err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		st, err := b.Status(ctx)
		return statusMsg{status: st, err: err}
	}
}

// projectsCmd loads the complete project list with the Projects call.
//
// @created-by T014
// @spec FR-004
func projectsCmd(b Backend) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		list, err := b.Projects(ctx)
		return projectsMsg{list: list, err: err}
	}
}

// eventsCmd opens the event stream. The stream outlives the call, so its
// context is not canceled here; the stream's own Close ends it.
//
// @created-by T010
// @modified-by T012
func eventsCmd(b Backend) tea.Cmd {
	return func() tea.Msg {
		st, err := b.Events(context.Background())
		return streamOpenedMsg{stream: st, err: err}
	}
}

// classify maps a backend error to a connection phase and an API error code.
// The error text is never used, because it could hold a secret.
//
// @created-by T010
// @modified-by T023
func classify(err error) (connPhase, string) {
	var apiErr *apiproto.APIError
	switch {
	case errors.Is(err, apiclient.ErrNotRunning):
		return phaseNotRunning, ""
	case errors.Is(err, os.ErrNotExist):
		// A missing run.json or token file that Rediscover could not read.
		return phaseNotRunning, ""
	case errors.Is(err, apiclient.ErrUnauthorized):
		return phaseRefused, ""
	case errors.As(err, &apiErr):
		return phaseError, sanitize(apiErr.Code)
	}
	return phaseError, ""
}

// addProjects merges project slugs into the sorted, unique list (R8).
//
// @created-by T010
func (m *Model) addProjects(cards []apiproto.ShortCard) {
	seen := make(map[string]bool, len(m.projects))
	for _, p := range m.projects {
		seen[p] = true
	}
	for _, c := range cards {
		if c.Project != "" && !seen[c.Project] {
			seen[c.Project] = true
			m.projects = append(m.projects, c.Project)
		}
	}
	sort.Strings(m.projects)
}

// Init rediscovers the endpoint and then asks the status, in this order.
//
// @created-by T008
// @modified-by T010
func (m Model) Init() tea.Cmd { return connectCmd(m.backend) }

// Update handles the window size, the connection messages and the keys.
//
// @created-by T008
// @modified-by T010
// @modified-by T012
// @modified-by T018
// @modified-by T019
// @modified-by T023
// @modified-by review-phase-4
// @modified-by T028
// @modified-by T014
// @modified-by T019
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layoutCard()
	case tea.ColorProfileMsg:
		// T008, FR-002: the terminal reported its color profile; rebuild the
		// theme and lay the card out again, as it caches styled text.
		// T019, FR-005: with NO_COLOR the NoTTY theme stays.
		if m.noColor {
			return m, nil
		}
		m.theme = newTheme(msg.Profile, m.ascii)
		m.layoutCard()
	case statusMsg:
		return m.onStatus(msg)
	case searchMsg:
		return m.onSearchMsg(msg)
	case cardMsg:
		return m.onCardMsg(msg)
	case feedMsg:
		return m.onFeedMsg(msg)
	case projectsMsg:
		if msg.err != nil {
			if phase, _ := classify(msg.err); phase != phaseError {
				cmd := m.onConnLost(msg.err)
				return m, cmd
			}
			return m, nil // keep the list we have
		}
		// A sorted copy without empty slugs; the answer slice is not aliased.
		list := make([]string, 0, len(msg.list.Projects))
		for _, p := range msg.list.Projects {
			if p != "" {
				list = append(list, p)
			}
		}
		sort.Strings(list)
		m.projects = list
	case streamOpenedMsg:
		return m.onStreamOpened(msg)
	case eventMsg:
		return m.onEvent(msg)
	case streamClosedMsg:
		return m.onStreamClosed(msg)
	case retryTickMsg:
		return m.onRetryTick(msg)
	case reopenTickMsg:
		return m.onReopenTick(msg)
	case redrawMsg:
		return m.onRedraw()
	case statusTickMsg:
		return m.onStatusTick()
	case statusRefreshMsg:
		return m.onStatusRefresh(msg)
	case tea.KeyPressMsg:
		return m.onKey(msg)
	}
	return m, nil
}

// onStatus applies the answer of the connect command. After a reconnect it
// also reloads the open screen.
//
// @created-by T010
// @modified-by T012
// @modified-by T024
// @modified-by review-phase-4
// @modified-by T031
// @modified-by T014
func (m Model) onStatus(msg statusMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		cmd := m.onConnLost(msg.err)
		return m, cmd
	}
	m.conn = connState{phase: phaseConnected, addr: msg.status.API.Addr}
	m.applyStatus(msg.status) // @modified-by T031
	cmds := []tea.Cmd{projectsCmd(m.backend), eventsCmd(m.backend)}
	if !m.tickOn {
		m.tickOn = true
		cmds = append(cmds, m.statusTick())
	}
	cmds = append(cmds, m.reconnected())
	return m, tea.Batch(cmds...)
}

// closeStream closes the event stream, if one is open.
//
// @created-by T010
func (m *Model) closeStream() {
	if m.stream != nil {
		m.stream.Close()
		m.stream = nil
		m.clearSyncing() // events may be lost now (T031)
	}
}

// quit closes the stream and ends the program.
//
// @created-by T010
func (m Model) quit() (tea.Model, tea.Cmd) {
	m.closeStream()
	return m, tea.Quit
}

// onKey handles a key press. With the query field focused only ctrl+c and esc
// are global; every other key goes to the text.
//
// @created-by T010
// @modified-by T018
// @modified-by T019
// @modified-by T023
// @modified-by T028
func (m Model) onKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.search.input.Focused() {
		switch {
		case keybind.Matches(msg, forceQuit):
			return m.quit()
		case msg.String() == "esc", msg.String() == "tab":
			m.search.input.Blur()
			return m, nil
		case msg.String() == "enter":
			return m.runSearch()
		}
		var cmd tea.Cmd
		m.search.input, cmd = m.search.input.Update(msg)
		return m, cmd
	}
	if (m.screen == screenSearch || m.screen == screenFeed) && m.card.notFound { // @modified-by review-phase-5
		m.card.notFound = false // any key dismisses the "Card not found." message
	}
	if m.screen == screenCard && !m.showHelp {
		if next, cmd, ok := m.onCardKey(msg); ok {
			return next, cmd
		}
	}
	if m.screen == screenFeed && !m.showHelp {
		if m.feed.picker != nil {
			return m.onFeedPickerKey(msg)
		}
		if next, cmd, ok := m.onFeedKey(msg); ok {
			return next, cmd
		}
	}
	if m.screen == screenSearch && !m.showHelp {
		if m.search.picker != nil {
			return m.onPickerKey(msg)
		}
		if next, cmd, ok := m.onSearchKey(msg); ok {
			return next, cmd
		}
	}
	if m.screen == screenStatus && !m.showHelp && keybind.Matches(msg, m.keys.Info) {
		m.status.showInfo = !m.status.showInfo // @modified-by T015 @spec FR-012
		return m, nil
	}
	switch {
	case keybind.Matches(msg, m.keys.Quit):
		return m.quit()
	case keybind.Matches(msg, m.keys.Help):
		m.showHelp = !m.showHelp
	case msg.String() == "esc" && m.showHelp:
		m.showHelp = false
	case keybind.Matches(msg, m.keys.Search):
		m.screen = screenSearch
	case keybind.Matches(msg, focusSearch):
		m.screen = screenSearch
		return m, m.search.input.Focus()
	case keybind.Matches(msg, m.keys.Feed):
		return m.openFeed()
	case keybind.Matches(msg, m.keys.Status):
		m.screen = screenStatus
	case keybind.Matches(msg, m.keys.Retry):
		if m.conn.phase != phaseConnected {
			// attempt keeps rising, so a retry tick scheduled before r is stale.
			m.conn.phase, m.conn.errCode, m.conn.nextRetry = phaseConnecting, "", time.Time{}
			return m, connectCmd(m.backend)
		}
	}
	return m, nil
}

var _ tea.Model = Model{}
