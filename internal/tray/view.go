package tray

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/shod/memortex/pkg/apiproto"
)

// tooltipLimit is the Windows tooltip limit in UTF-16 units (R15).
//
// @created-by T015
const tooltipLimit = 127

// ellipsis marks a cut text.
//
// @created-by T015
const ellipsis = "…"

// View maps the state to the icon, the tooltip and the menu (data-model.md,
// IconState, Tooltip and Menu). It is pure. The tooltip and the menu never
// hold Conn.LastError: only fixed words are shown (FR-014).
//
// @created-by T011
// @modified-by T015
// @spec FR-011
// @spec FR-012
// @spec FR-014
func View(s State) (IconState, string, Menu) {
	icon := viewIcon(s)
	return icon, viewTooltip(s, icon), viewMenu(s)
}

// viewIcon picks the icon state (data-model.md, IconState).
//
// @created-by T015
// @modified-by T044
// @spec FR-010
// @spec FR-011
func viewIcon(s State) IconState {
	switch {
	case s.Conn.Phase != ConnConnected:
		return IconNotAvailable
	case len(s.Warnings) > 0,
		scopeInvalid(s), scopeMissing(s),
		s.CarderState == apiproto.CarderPausedBudget,
		s.CarderState == apiproto.CarderPausedLimit,
		s.CarderState == apiproto.CarderStopped:
		return IconWarning
	case s.Paused:
		return IconPaused
	case len(s.Running) > 0:
		return IconSyncing
	}
	return IconIdle
}

// viewTooltip builds the tooltip: lines in priority order, the last lines are
// dropped and a long cause is cut so that the text fits the limit (R15).
//
// @created-by T015
// @modified-by T044
// @spec FR-012
func viewTooltip(s State, icon IconState) string {
	word := string(icon)
	if icon == IconPaused {
		word = string(IconIdle) // the " (paused)" suffix below says the rest
	}
	if icon == IconNotAvailable {
		word = "daemon not available"
	}
	head := "memortex: " + word
	if s.Paused {
		head += " (paused)"
	}

	cause, more := tooltipCause(s, icon)
	lines := []string{head}
	if cause != "" {
		avail := tooltipLimit - utf16Units(head) - 1 // minus the newline
		lines = append(lines, fitCause(cause, more, avail))
	}
	if line := scopeTooltipLine(s); line != "" && icon != IconNotAvailable {
		lines = append(lines, line)
	}
	if icon != IconNotAvailable {
		lines = append(lines, fmt.Sprintf("cards %d · queue %d · today $%.2f",
			s.CardsTotal, s.QueuePending, s.TodayUSD))
	}

	// Drop lines from the end until the text fits (the first line stays).
	for len(lines) > 1 && utf16Units(strings.Join(lines, "\n")) > tooltipLimit {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// tooltipCause returns the cause text and the suffix kept when the text is cut.
//
// @created-by T015
// @modified-by T044
// @spec FR-012
func tooltipCause(s State, icon IconState) (cause, suffix string) {
	switch icon {
	case IconNotAvailable:
		switch s.Conn.Phase {
		case ConnRefused:
			return "access refused, check the token file", ""
		case ConnConnecting:
			return "connecting…", ""
		default:
			return "daemon is not running", ""
		}
	case IconWarning:
		if len(s.Warnings) == 0 {
			switch {
			case s.CarderState == apiproto.CarderPausedLimit:
				return "card limit reached", ""
			case s.CarderState == apiproto.CarderPausedBudget:
				return "budget limit reached", ""
			case s.CarderState == apiproto.CarderStopped:
				return "card maker stopped, restart the daemon", ""
			case scopeInvalid(s):
				return "allowlist invalid", ""
			case scopeMissing(s):
				return "allowlist missing", ""
			}
			return "", ""
		}
		// The newest warning wins; on a tie the later one in the list.
		newest := 0
		for i, w := range s.Warnings {
			if !w.RaisedAt.Before(s.Warnings[newest].RaisedAt) {
				newest = i
			}
		}
		w := s.Warnings[newest]
		cause = oneLine(w.Source + ": " + w.Message)
		if n := len(s.Warnings) - 1; n > 0 {
			suffix = fmt.Sprintf(" +%d more", n)
		}
		return cause, suffix
	}
	return "", ""
}

// scopeInvalid tells that the scope bundle (the allowlist) is invalid.
//
// @created-by T044
// @spec FR-032
func scopeInvalid(s State) bool {
	return s.Scope != nil && s.Scope.BundleState == "invalid"
}

// scopeMissing tells that the instance is in team-only mode and has no allowlist. The mode
// needs an allowlist, so the missing one is a failure (FR-032), not a normal state.
//
// @created-by T049
// @spec FR-032
func scopeMissing(s State) bool {
	return s.Scope != nil && s.Scope.Mode == "team-only" && s.Scope.BundleState == "none"
}

// scopeTooltipLine builds the scope tooltip line. It is empty when there is nothing to
// show: no scope block, or no allowlist in normal mode.
//
// @created-by T044
// @spec FR-031
// @spec FR-032
// @spec FR-033
func scopeTooltipLine(s State) string {
	sc := s.Scope
	if sc == nil {
		return ""
	}
	teamOnly := sc.Mode == "team-only"
	var list string
	switch sc.BundleState {
	case "ok":
		list = "allowlist ok"
		if sc.LastOKReadAt != nil {
			list += " (read " + sc.LastOKReadAt.Time.Local().Format("15:04") + ")"
		}
	case "invalid":
		list = "allowlist invalid"
	case "none":
		if !teamOnly {
			return ""
		}
		list = "allowlist missing" // team-only mode needs an allowlist
	default:
		return ""
	}
	line := fmt.Sprintf("Scope: team %d · personal %d · %s", sc.Items.Team, sc.Items.Personal, list)
	if teamOnly {
		line = "Team-only. " + line
	}
	return line
}

// fitCause joins the cause and the suffix. If the result is longer than avail
// UTF-16 units, the cause is cut and ends with an ellipsis; the suffix stays.
//
// @created-by T015
func fitCause(cause, suffix string, avail int) string {
	if utf16Units(cause)+utf16Units(suffix) <= avail {
		return cause + suffix
	}
	budget := avail - utf16Units(suffix) - utf16Units(ellipsis)
	if budget < 0 {
		budget = 0
	}
	var b strings.Builder
	used := 0
	for _, r := range cause {
		n := 1
		if r > 0xFFFF {
			n = 2 // a surrogate pair
		}
		if used+n > budget {
			break
		}
		b.WriteRune(r)
		used += n
	}
	return strings.TrimRight(b.String(), " ") + ellipsis + suffix
}

// oneLine collapses all white space (also new lines) into single spaces.
//
// @created-by T015
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// utf16Units counts UTF-16 units of the text.
//
// @created-by T015
func utf16Units(s string) int {
	return len(utf16.Encode([]rune(s)))
}

// viewMenu builds the menu with the enabled rules of data-model.md, Menu.
//
// @created-by T015
// @modified-by T057
// @modified-by T004
// @spec FR-020
// @spec FR-052
func viewMenu(s State) Menu {
	connected := s.Conn.Phase == ConnConnected
	idle := s.Busy == BusyNone || s.Busy == ""

	pauseText := "Pause"
	if s.Paused {
		pauseText = "Resume"
	}
	daemonText := "Start daemon"
	if connected {
		daemonText = "Restart daemon"
	}
	return Menu{Items: []MenuItem{
		{ID: MenuVersion, Text: versionText(s, connected), Enabled: false},
		{ID: MenuMCPFailures, Text: mcpFailuresText(s, connected), Enabled: false},
		{ID: MenuSync, Text: "Sync now", Enabled: connected && !s.Paused && idle},
		{ID: MenuPause, Text: pauseText, Enabled: connected && idle},
		{ID: MenuOpenUI, Text: "Open interface", Enabled: true},
		{ID: MenuLogs, Text: "Open logs", Enabled: true},
		{ID: MenuDaemon, Text: daemonText, Enabled: idle},
		{ID: MenuExit, Text: "Exit", Enabled: true},
	}}
}

// versionLineLimit is the longest version menu text in runes.
//
// @created-by T004
const versionLineLimit = 60

// versionText builds the text of the disabled version item: "Daemon <version> · <CE|EE>".
// An old daemon without an edition shows the version only. Without a daemon
// connection the version is unknown. A long text is cut and ends with an ellipsis.
//
// @created-by T004
func versionText(s State, connected bool) string {
	if !connected {
		return "Daemon: not available"
	}
	parts := []string{"Daemon"}
	if v := oneLine(s.Version); v != "" {
		parts = append(parts, v)
	}
	text := strings.Join(parts, " ")
	if short := apiproto.EditionShort(s.Edition); short != "" {
		if len(parts) > 1 {
			text += " · " + short
		} else {
			text += " " + short
		}
	}
	if r := []rune(text); len(r) > versionLineLimit {
		text = strings.TrimRight(string(r[:versionLineLimit-1]), " ") + ellipsis
	}
	return text
}

// mcpLineLimit is the longest MCP failures menu text in runes.
//
// @created-by T057
const mcpLineLimit = 100

// mcpFailuresText builds the text of the disabled MCP failures item. The
// wording matches the CLI and TUI status lines; a long text is cut and ends
// with an ellipsis. Without a daemon connection the count is unknown.
//
// @created-by T057
// @spec FR-052
func mcpFailuresText(s State, connected bool) string {
	const head = "MCP failures (24 h): "
	if !connected {
		return head + "n/a"
	}
	f := s.MCPFailures
	text := head + strconv.Itoa(f.Count24h)
	if f.Count24h > 0 && f.Last != nil {
		text += " · last: " + oneLine(f.Last.Tool) + " at " +
			f.Last.At.Local().Format("2006-01-02 15:04") + " — " + oneLine(f.Last.Error)
	}
	if r := []rune(text); len(r) > mcpLineLimit {
		text = strings.TrimRight(string(r[:mcpLineLimit-1]), " ") + ellipsis
	}
	return text
}
