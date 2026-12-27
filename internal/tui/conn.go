package tui

import (
	"errors"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shod/memortex/pkg/apiclient"
)

// Connection state machine and retries (research R5, FR-004…FR-008).

// retryInterval returns the wait before the retry that follows the given failed
// attempt (research R5): 1, 2, 4, 8 s, then 15 s.
//
// @created-by T021
// @modified-by T023
// @spec FR-005
func retryInterval(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return time.Second
	case attempt == 2:
		return 2 * time.Second
	case attempt == 3:
		return 4 * time.Second
	case attempt == 4:
		return 8 * time.Second
	}
	return 15 * time.Second
}

// retryTickMsg fires when the wait after a failed attempt ends. A tick whose
// attempt is not the current one is ignored.
//
// @created-by T021
// @spec FR-005
type retryTickMsg struct {
	attempt int
}

// redrawMsg fires every second while the connection is down, so the header
// countdown moves.
//
// @created-by T023
// @spec FR-005
type redrawMsg struct{}

// redrawEvery is the period of the redraw tick.
//
// @created-by T023
const redrawEvery = time.Second

// redrawCmd schedules the next redraw tick through the tick seam.
//
// @created-by T023
// @modified-by review-phase-4
func (m Model) redrawCmd() tea.Cmd {
	return m.tick(redrawEvery, redrawMsg{})
}

// isSetupProblem reports whether err means that the daemon files are missing
// (not the same as a daemon that is simply not running).
//
// @created-by T023
// @spec FR-004
func isSetupProblem(err error) bool {
	return !errors.Is(err, apiclient.ErrNotRunning) && errors.Is(err, os.ErrNotExist)
}

// onConnLost is the single place where a failed backend call leaves the
// connected phase (or fails a try). It closes the stream, records the failure
// and returns the command that retries: an immediate try after the first 401,
// otherwise a retry tick (and the redraw loop). Every failed call of the
// screens goes through it. When data of the lost connection is on screen, it
// is kept and marked stale (FR-008).
//
// @created-by T023
// @modified-by T024
// @modified-by review-phase-4
// @spec FR-004 FR-005 FR-006 FR-007 FR-008
func (m *Model) onConnLost(err error) tea.Cmd {
	m.closeStream()
	m.reopens = 0 // a reopen tick that waits is stale now
	if m.hasData() {
		m.stale = true
	}
	prev := m.conn
	phase, code := classify(err)

	// The daemon may have restarted with a new token: answer the first 401 with
	// a Rediscover and one more try, at once. A second 401 in a row is refused.
	if phase == phaseRefused && !prev.authTried {
		m.conn = connState{phase: phaseConnecting, addr: prev.addr, attempt: prev.attempt, authTried: true}
		return connectCmd(m.backend)
	}

	attempt := prev.attempt + 1
	delay := retryInterval(attempt)
	m.conn = connState{
		phase: phase, addr: prev.addr, errCode: code,
		attempt: attempt, nextRetry: m.now().Add(delay),
		setup:     phase == phaseNotRunning && isSetupProblem(err),
		authTried: phase == phaseRefused,
	}
	cmds := []tea.Cmd{m.tick(delay, retryTickMsg{attempt: attempt})}
	if !m.redrawOn {
		m.redrawOn = true
		cmds = append(cmds, m.redrawCmd())
	}
	return tea.Batch(cmds...)
}

// onRetryTick starts a try when the tick belongs to the current attempt and the
// connection is down. Other ticks (an older attempt, a connected model, a try
// already running) are ignored.
//
// @created-by T023
// @spec FR-005
func (m Model) onRetryTick(msg retryTickMsg) (tea.Model, tea.Cmd) {
	switch m.conn.phase {
	case phaseNotRunning, phaseRefused, phaseError:
	default:
		return m, nil
	}
	if msg.attempt != m.conn.attempt {
		return m, nil
	}
	m.conn.phase, m.conn.nextRetry = phaseConnecting, time.Time{}
	return m, connectCmd(m.backend)
}

// onRedraw re-arms the redraw tick while the connection is down.
//
// @created-by T023
// @spec FR-005
func (m Model) onRedraw() (tea.Model, tea.Cmd) {
	if m.conn.phase == phaseConnected {
		m.redrawOn = false
		return m, nil
	}
	return m, m.redrawCmd()
}

// hasData reports whether data of an earlier connection is on screen: search
// hits, an open card or feed cards.
//
// @created-by T024
// @modified-by T028
// @spec FR-008
// @modified-by T031
func (m Model) hasData() bool {
	// A status answer counts only on the status screen: the other screens do not
	// show it, and the connection message must stay visible there.
	if m.screen == screenStatus && !m.status.updated.IsZero() {
		return true
	}
	return len(m.search.hits) > 0 || m.card.card != nil || len(m.feed.cards) > 0
}

// reload asks again for the data of the open screen.
//
// @created-by T024
// @modified-by T028
// @modified-by T031
// @spec FR-008
func (m *Model) reload() tea.Cmd {
	switch m.screen {
	case screenSearch:
		return m.reloadSearch()
	case screenCard:
		return m.reloadCard()
	case screenFeed:
		return m.reloadFeed()
	case screenStatus:
		return m.reloadStatus()
	}
	return nil
}

// reconnected clears the stale mark when the connection is back and returns the
// reload of the open screen. It runs the reload once: after the first call
// stale is false, so a second reconnect path returns nil.
//
// @created-by T024
// @spec FR-008
func (m *Model) reconnected() tea.Cmd {
	if !m.stale {
		return nil
	}
	m.stale = false
	return m.reload()
}
