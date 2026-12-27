package tray

import (
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T011
// @spec FR-011
// @spec FR-012
// @spec FR-014

// utf16Len counts UTF-16 units, the unit of the Windows tooltip limit (R15).
func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// connectedState returns a connected state with some counts.
func connectedState() State {
	return State{
		Conn:         Conn{Phase: ConnConnected},
		CardsTotal:   1312,
		QueuePending: 3,
		TodayUSD:     0.07,
		CarderState:  "idle",
		Busy:         BusyNone,
	}
}

func TestViewIcon(t *testing.T) {
	warn := []Warning{{Source: "claude-code", Message: "bad line"}}
	running := map[string]bool{"claude-code": true}

	tests := []struct {
		name  string
		build func() State
		want  IconState
	}{
		{"idle", connectedState, IconIdle},
		{"syncing", func() State { s := connectedState(); s.Running = running; return s }, IconSyncing},
		{"warning", func() State { s := connectedState(); s.Warnings = warn; return s }, IconWarning},
		{"paused_budget is warning", func() State { s := connectedState(); s.CarderState = "paused_budget"; return s }, IconWarning},
		{"paused_limit is warning", func() State { s := connectedState(); s.CarderState = "paused_limit"; return s }, IconWarning},
		{"stopped is warning", func() State { s := connectedState(); s.CarderState = apiproto.CarderStopped; return s }, IconWarning},
		{"paused_user is not warning", func() State { s := connectedState(); s.CarderState = "paused_user"; return s }, IconIdle},
		{"paused", func() State { s := connectedState(); s.Paused = true; return s }, IconPaused},
		{"paused beats syncing", func() State { s := connectedState(); s.Paused, s.Running = true, running; return s }, IconPaused},
		{"warning beats syncing", func() State {
			s := connectedState()
			s.Warnings, s.Running = warn, running
			return s
		}, IconWarning},
		{"not_available beats warning", func() State {
			s := connectedState()
			s.Conn.Phase, s.Warnings, s.Running = ConnNotRunning, warn, running
			return s
		}, IconNotAvailable},
		{"connecting", func() State { s := connectedState(); s.Conn.Phase = ConnConnecting; return s }, IconNotAvailable},
		{"refused", func() State { s := connectedState(); s.Conn.Phase = ConnRefused; return s }, IconNotAvailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, _, _ := View(tc.build())
			if got != tc.want {
				t.Errorf("icon = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestViewTooltip(t *testing.T) {
	t0 := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	withWarn := func(ws ...Warning) State {
		s := connectedState()
		s.Warnings = ws
		return s
	}
	tests := []struct {
		name  string
		state State
		want  string
	}{
		{
			"idle", connectedState(),
			"memortex: idle\ncards 1312 · queue 3 · today $0.07",
		},
		{
			"syncing", func() State { s := connectedState(); s.Running = map[string]bool{"x": true}; return s }(),
			"memortex: syncing\ncards 1312 · queue 3 · today $0.07",
		},
		{
			"idle paused", func() State { s := connectedState(); s.Paused = true; return s }(),
			"memortex: idle (paused)\ncards 1312 · queue 3 · today $0.07",
		},
		{
			"money has two decimals", func() State { s := connectedState(); s.TodayUSD = 1; return s }(),
			"memortex: idle\ncards 1312 · queue 3 · today $1.00",
		},
		{
			"carder stopped", func() State { s := connectedState(); s.CarderState = apiproto.CarderStopped; return s }(),
			"memortex: warning\ncard maker stopped, restart the daemon\ncards 1312 · queue 3 · today $0.07",
		},
		{
			"one warning", withWarn(Warning{Source: "claude-code", Message: "unknown line format", RaisedAt: t0}),
			"memortex: warning\nclaude-code: unknown line format\ncards 1312 · queue 3 · today $0.07",
		},
		{
			"newest warning and more", func() State {
				s := withWarn(
					Warning{Source: "old", Message: "first", RaisedAt: t0},
					Warning{Source: "claude-code", Message: "unknown line format", RaisedAt: t0.Add(time.Minute)},
				)
				s.Paused, s.QueuePending, s.TodayUSD = true, 0, 1
				return s
			}(),
			"memortex: warning (paused)\nclaude-code: unknown line format +1 more\ncards 1312 · queue 0 · today $1.00",
		},
		{
			"newest is not the last in the list", withWarn(
				Warning{Source: "new", Message: "second", RaisedAt: t0.Add(time.Hour)},
				Warning{Source: "old", Message: "first", RaisedAt: t0},
				Warning{Source: "mid", Message: "third", RaisedAt: t0.Add(time.Minute)},
			),
			"memortex: warning\nnew: second +2 more\ncards 1312 · queue 3 · today $0.07",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, got, _ := View(tc.state)
			if got != tc.want {
				t.Errorf("tooltip = %q\nwant      %q", got, tc.want)
			}
		})
	}
}

func TestViewTooltipNotAvailable(t *testing.T) {
	tests := []struct {
		phase ConnPhase
		cause string
	}{
		{ConnNotRunning, "daemon is not running"},
		{ConnRefused, "access refused, check the token file"},
		{ConnConnecting, "connecting…"},
	}
	for _, tc := range tests {
		t.Run(string(tc.phase), func(t *testing.T) {
			s := connectedState()
			s.Conn.Phase = tc.phase
			icon, tip, _ := View(s)
			if icon != IconNotAvailable {
				t.Errorf("icon = %q", icon)
			}
			lines := strings.Split(tip, "\n")
			if lines[0] != "memortex: daemon not available" {
				t.Errorf("line 1 = %q", lines[0])
			}
			if len(lines) < 2 || lines[1] != tc.cause {
				t.Errorf("cause line: tooltip = %q, want %q on line 2", tip, tc.cause)
			}
		})
	}
}

func TestViewTooltipLimit(t *testing.T) {
	s := connectedState()
	s.Paused = true
	s.Warnings = []Warning{{
		Source:  "claude-code",
		Message: strings.Repeat("unknown line format ", 12),
	}}
	_, tip, _ := View(s)

	if n := utf16Len(tip); n > 127 || n == 0 {
		t.Errorf("tooltip is %d UTF-16 units, want 1..127: %q", n, tip)
	}
	lines := strings.Split(tip, "\n")
	if lines[0] != "memortex: warning (paused)" {
		t.Errorf("line 1 lost: %q", lines[0])
	}
	if !strings.Contains(tip, "…") {
		t.Errorf("a cut cause must end with an ellipsis: %q", tip)
	}
	if len(lines) > 1 && !strings.HasPrefix(lines[1], "claude-code: unknown") {
		t.Errorf("cause line = %q", lines[1])
	}
}

func TestViewTooltipLimitAstral(t *testing.T) {
	// Characters outside the BMP take two UTF-16 units each.
	s := connectedState()
	s.Warnings = []Warning{{Source: "src", Message: strings.Repeat("😀", 100)}}
	_, tip, _ := View(s)
	if n := utf16Len(tip); n > 127 {
		t.Errorf("tooltip is %d UTF-16 units, want <= 127", n)
	}
	if !strings.HasPrefix(tip, "memortex: warning") {
		t.Errorf("line 1 lost: %q", tip)
	}
}

func TestViewTooltipNeverHoldsToken(t *testing.T) {
	token := secretToken(43, secAlnum+"_-")
	for _, phase := range []ConnPhase{ConnRefused, ConnNotRunning, ConnConnecting, ConnConnected} {
		t.Run(string(phase), func(t *testing.T) {
			s := connectedState()
			s.Conn = Conn{Phase: phase, LastError: "401 unauthorized: bearer " + token + " rejected"}
			_, tip, m := View(s)
			if tip == "" {
				t.Error("tooltip is empty")
			}
			if strings.Contains(tip, token) {
				t.Errorf("tooltip holds the token: %q", tip)
			}
			for _, it := range m.Items {
				if strings.Contains(it.Text, token) {
					t.Errorf("menu item %q holds the token", it.ID)
				}
			}
		})
	}
}

func menuItem(t *testing.T, m Menu, id MenuItemID) MenuItem {
	t.Helper()
	for _, it := range m.Items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("menu has no item %q: %+v", id, m.Items)
	return MenuItem{}
}

func TestViewMenuOrder(t *testing.T) {
	_, _, m := View(connectedState())
	want := []MenuItemID{MenuVersion, MenuMCPFailures, MenuSync, MenuPause, MenuOpenUI, MenuLogs, MenuDaemon, MenuExit}
	if len(m.Items) != len(want) {
		t.Fatalf("menu has %d items, want %d: %+v", len(m.Items), len(want), m.Items)
	}
	for i, id := range want {
		if m.Items[i].ID != id {
			t.Errorf("item %d = %q, want %q", i, m.Items[i].ID, id)
		}
	}
}

func TestViewMenuRules(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*State)
		sync   bool
		pause  bool
		pText  string
		daemon bool
		dText  string
	}{
		{"connected", func(*State) {}, true, true, "Pause", true, "Restart daemon"},
		{"paused", func(s *State) { s.Paused = true }, false, true, "Resume", true, "Restart daemon"},
		{"restarting", func(s *State) { s.Busy = BusyRestarting }, false, false, "Pause", false, "Restart daemon"},
		{"starting while connected", func(s *State) { s.Busy = BusyStarting }, false, false, "Pause", false, "Restart daemon"},
		{"not running", func(s *State) { s.Conn.Phase = ConnNotRunning }, false, false, "Pause", true, "Start daemon"},
		{"refused", func(s *State) { s.Conn.Phase = ConnRefused }, false, false, "Pause", true, "Start daemon"},
		{"connecting", func(s *State) { s.Conn.Phase = ConnConnecting }, false, false, "Pause", true, "Start daemon"},
		{"not running and starting", func(s *State) { s.Conn.Phase, s.Busy = ConnNotRunning, BusyStarting }, false, false, "Pause", false, "Start daemon"},
		{"not running and paused flag", func(s *State) { s.Conn.Phase, s.Paused = ConnNotRunning, true }, false, false, "Resume", true, "Start daemon"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := connectedState()
			tc.mutate(&s)
			_, _, m := View(s)

			if it := menuItem(t, m, MenuSync); it.Text != "Sync now" || it.Enabled != tc.sync {
				t.Errorf("sync = %+v, want enabled=%v", it, tc.sync)
			}
			if it := menuItem(t, m, MenuPause); it.Text != tc.pText || it.Enabled != tc.pause {
				t.Errorf("pause = %+v, want %q enabled=%v", it, tc.pText, tc.pause)
			}
			if it := menuItem(t, m, MenuDaemon); it.Text != tc.dText || it.Enabled != tc.daemon {
				t.Errorf("daemon = %+v, want %q enabled=%v", it, tc.dText, tc.daemon)
			}
			// These three do not depend on the state.
			if it := menuItem(t, m, MenuOpenUI); it.Text != "Open interface" || !it.Enabled {
				t.Errorf("open_ui = %+v", it)
			}
			if it := menuItem(t, m, MenuLogs); it.Text != "Open logs" || !it.Enabled {
				t.Errorf("logs = %+v", it)
			}
			if it := menuItem(t, m, MenuExit); it.Text != "Exit" || !it.Enabled {
				t.Errorf("exit = %+v", it)
			}
		})
	}
}

// TestViewMenuMCPFailures checks the disabled MCP failures item against the
// status fixtures (T057). A status without mcp_failures shows count 0.
//
// @created-by T057
// @spec FR-052
func TestViewMenuMCPFailures(t *testing.T) {
	at := time.Date(2026, 11, 8, 10, 15, 0, 0, time.UTC).Local().Format("2006-01-02 15:04")
	tests := []struct {
		name    string
		fixture string
		mutate  func(*State)
		want    string
	}{
		{"no field in fixture", "status_idle.json", nil, "MCP failures (24 h): 0"},
		{
			"failures with last", "status_mcp_failures.json", nil,
			"MCP failures (24 h): 3 · last: brain_search at " + at + " — daemon returned 503",
		},
		{
			"not connected", "status_mcp_failures.json",
			func(s *State) { s.Conn.Phase = ConnNotRunning }, "MCP failures (24 h): n/a",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var st apiproto.Status
			loadJSON(t, tc.fixture, &st)
			s, _ := Reduce(connectedState(), StatusRead{Status: st})
			if tc.mutate != nil {
				tc.mutate(&s)
			}
			_, _, m := View(s)
			it := menuItem(t, m, MenuMCPFailures)
			if it.Enabled {
				t.Errorf("item is enabled: %+v", it)
			}
			if it.Text != tc.want {
				t.Errorf("text = %q, want %q", it.Text, tc.want)
			}
		})
	}
}

func TestViewMenuMCPFailuresCut(t *testing.T) {
	s := connectedState()
	s.MCPFailures = apiproto.MCPFailures{Count24h: 1, Last: &apiproto.MCPFailureReport{
		Tool: "t", Error: strings.Repeat("x", 300),
	}}
	_, _, m := View(s)
	it := menuItem(t, m, MenuMCPFailures)
	if n := len([]rune(it.Text)); n != mcpLineLimit || !strings.HasSuffix(it.Text, ellipsis) {
		t.Errorf("text has %d runes, want %d and an ellipsis: %q", n, mcpLineLimit, it.Text)
	}
}

// TestViewMenuVersion checks the disabled first item with the daemon version and edition.
//
// @created-by T004
func TestViewMenuVersion(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*State)
		want   string
	}{
		{"enterprise", func(s *State) { s.Version, s.Edition = "9bd91e7", apiproto.EditionEnterprise }, "Daemon 9bd91e7 · EE"},
		{"community", func(s *State) { s.Version, s.Edition = "9bd91e7", apiproto.EditionCommunity }, "Daemon 9bd91e7 · CE"},
		{"old daemon without edition", func(s *State) { s.Version = "9bd91e7" }, "Daemon 9bd91e7"},
		{"unknown edition", func(s *State) { s.Version, s.Edition = "9bd91e7", "other" }, "Daemon 9bd91e7"},
		{"edition without version", func(s *State) { s.Edition = apiproto.EditionEnterprise }, "Daemon EE"},
		{"nothing known", func(s *State) {}, "Daemon"},
		{"new lines collapsed", func(s *State) { s.Version = "a\nb\r\n\tc" }, "Daemon a b c"},
		{
			"not connected", func(s *State) {
				s.Version, s.Edition = "9bd91e7", apiproto.EditionEnterprise
				s.Conn.Phase = ConnNotRunning
			}, "Daemon: not available",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := connectedState()
			s.Version, s.Edition = "", ""
			tc.mutate(&s)
			_, _, m := View(s)
			if m.Items[0].ID != MenuVersion {
				t.Fatalf("first item = %q, want %q", m.Items[0].ID, MenuVersion)
			}
			it := menuItem(t, m, MenuVersion)
			if it.Enabled {
				t.Errorf("item is enabled: %+v", it)
			}
			if it.Text != tc.want {
				t.Errorf("text = %q, want %q", it.Text, tc.want)
			}
		})
	}
}

func TestViewMenuVersionCut(t *testing.T) {
	s := connectedState()
	s.Version, s.Edition = strings.Repeat("v", 300), apiproto.EditionEnterprise
	_, _, m := View(s)
	it := menuItem(t, m, MenuVersion)
	if n := len([]rune(it.Text)); n != versionLineLimit || !strings.HasSuffix(it.Text, ellipsis) {
		t.Errorf("text has %d runes, want %d and an ellipsis: %q", n, versionLineLimit, it.Text)
	}
}

// scopeLine returns the first tooltip line that holds "Scope:", or "".
func scopeLine(tip string) string {
	for _, l := range strings.Split(tip, "\n") {
		if strings.Contains(l, "Scope:") {
			return l
		}
	}
	return ""
}

// TestViewTooltipScope checks the scope tooltip line and the icon over the scope status values.
//
// @created-by T042
// @spec FR-031
// @spec FR-032
// @spec FR-033
func TestViewTooltipScope(t *testing.T) {
	// The read time is built in the local zone: the tooltip prints HH:MM in local time.
	// TestViewTooltipScopeLocalZone covers a zone that is not UTC.
	readAt := &apiproto.Time{Time: time.Date(2026, 11, 20, 14, 2, 0, 0, time.Local)}
	// Cards differ from Items on purpose: the line must use Items (the counts agents see).
	scopeOf := func(state, mode string) *apiproto.ScopeStatus {
		return &apiproto.ScopeStatus{
			BundleState:  state,
			Mode:         mode,
			LastOKReadAt: readAt,
			Items:        apiproto.ScopeCards{Team: 412, Personal: 7},
			Cards:        apiproto.ScopeCards{Team: 999, Personal: 888},
		}
	}
	tests := []struct {
		name     string
		scope    *apiproto.ScopeStatus
		wantLine string // the exact scope line; "" means no scope line
		wantIcon IconState
	}{
		{
			"ok", scopeOf("ok", "normal"),
			"Scope: team 412 · personal 7 · allowlist ok (read 14:02)", IconIdle,
		},
		{
			"invalid", scopeOf("invalid", "normal"),
			"Scope: team 412 · personal 7 · allowlist invalid", IconWarning,
		},
		// In team-only mode an allowlist is required, so state none means the file is missing.
		{
			"missing", scopeOf("none", "team-only"),
			"Team-only. Scope: team 412 · personal 7 · allowlist missing", IconWarning,
		},
		{"none", scopeOf("none", "normal"), "", IconIdle},
		{"no scope block", nil, "", IconIdle},
		{
			"team-only ok", scopeOf("ok", "team-only"),
			"Team-only. Scope: team 412 · personal 7 · allowlist ok (read 14:02)", IconIdle,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := connectedState()
			s.Scope = tc.scope
			icon, tip, _ := View(s)
			if got := scopeLine(tip); got != tc.wantLine {
				t.Errorf("scope line = %q, want %q\ntooltip = %q", got, tc.wantLine, tip)
			}
			if icon != tc.wantIcon {
				t.Errorf("icon = %q, want %q", icon, tc.wantIcon)
			}
			if n := utf16Len(tip); n > tooltipLimit {
				t.Errorf("tooltip is %d UTF-16 units, want <= %d", n, tooltipLimit)
			}
			if lines := strings.Split(tip, "\n"); !strings.HasPrefix(lines[0], "memortex: ") {
				t.Errorf("line 1 lost: %q", lines[0])
			}
		})
	}
}

// TestViewTooltipScopeNotAvailable checks that no scope line shows without a daemon:
// the old counts are not true any more.
//
// @created-by T042
// @spec FR-031
func TestViewTooltipScopeNotAvailable(t *testing.T) {
	s := connectedState()
	s.Conn.Phase = ConnNotRunning
	s.Scope = &apiproto.ScopeStatus{
		BundleState: "ok",
		Mode:        "team-only",
		Items:       apiproto.ScopeCards{Team: 412, Personal: 7},
	}
	icon, tip, _ := View(s)
	if icon != IconNotAvailable {
		t.Errorf("icon = %q, want %q", icon, IconNotAvailable)
	}
	for _, bad := range []string{"Scope:", "Team-only", "412"} {
		if strings.Contains(tip, bad) {
			t.Errorf("tooltip %q must not hold %q without a daemon", tip, bad)
		}
	}
}

// TestViewTooltipScopeMissingCause checks that team-only mode without an allowlist shows the
// warning icon and the cause line "allowlist missing" (FR-032); normal mode without an allowlist
// does not.
//
// @created-by T049
// @spec FR-032
func TestViewTooltipScopeMissingCause(t *testing.T) {
	s := connectedState()
	s.Scope = &apiproto.ScopeStatus{BundleState: "none", Mode: "team-only"}
	icon, tip, _ := View(s)
	lines := strings.Split(tip, "\n")
	if icon != IconWarning || len(lines) < 2 || lines[1] != "allowlist missing" {
		t.Errorf("team-only none: icon = %q, tooltip = %q; want warning and the cause line", icon, tip)
	}
	s.Scope.Mode = "normal"
	if icon, tip, _ := View(s); icon != IconIdle || strings.Contains(tip, "allowlist missing") {
		t.Errorf("normal none: icon = %q, tooltip = %q; want idle and no cause", icon, tip)
	}
}

// TestViewTooltipScopeLocalZone checks that the read time is printed as HH:MM in the local
// time zone: the read time is in UTC and the zone is fixed to UTC+3. The test changes the global
// time.Local, so it does not run in parallel.
//
// @created-by T049
// @spec FR-031
func TestViewTooltipScopeLocalZone(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("T", 3*3600)
	t.Cleanup(func() { time.Local = old })

	s := connectedState()
	s.Scope = &apiproto.ScopeStatus{
		BundleState:  "ok",
		Mode:         "normal",
		LastOKReadAt: &apiproto.Time{Time: time.Date(2026, 11, 20, 11, 2, 0, 0, time.UTC)},
	}
	_, tip, _ := View(s)
	if want := "allowlist ok (read 14:02)"; !strings.Contains(scopeLine(tip), want) {
		t.Errorf("scope line = %q, want it to hold %q", scopeLine(tip), want)
	}
}
