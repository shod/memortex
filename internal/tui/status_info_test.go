package tui

import (
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T012
//
// Tests of the info block on the status screen (spec US2, FR-012, FR-014 to
// FR-016, contracts/ui-info.md). The tests use only the model and its view, so
// they check the behavior that T015 adds.

// infoAnswer is a status answer with the info object of a daemon that runs
// with the exchange on.
//
// @created-by T012
func infoAnswer() apiproto.Status {
	a := statusAnswer()
	a.Info = &apiproto.DaemonInfo{
		ConfigPath:   "/home/u/.config/memortex/config.toml",
		ConfigExists: true,
		DataDir:      "/home/u/.local/share/memortex",
		LogPath:      "/home/u/.local/share/memortex/daemon.log",
		TokenPath:    "/home/u/.local/share/memortex/api.token",
		APIPort:      47821,
		InstanceName: "laptop",
		SyncDir:      "/home/u/sync",
	}
	return a
}

// infoScreen opens the status screen and presses key i.
//
// @created-by T012
func infoScreen(t *testing.T, a apiproto.Status) Model {
	t.Helper()
	m := statusScreenModel(t, statusBackend(&a))
	m, _ = send(m, key("i"))
	return m
}

// TestInfoKeyTogglesTheBlock is FR-012: key i opens and closes the block.
//
// @spec FR-012
func TestInfoKeyTogglesTheBlock(t *testing.T) {
	a := infoAnswer()
	m := statusScreenModel(t, statusBackend(&a))
	if v := viewText(m); strings.Contains(v, "config:") {
		t.Fatalf("the info block is open before the key:\n%s", v)
	}
	m, _ = send(m, key("i"))
	wantView(t, m, "config:   /home/u/.config/memortex/config.toml")
	if v := viewText(m); strings.Contains(v, "Warnings ") {
		t.Fatalf("the info block must replace the warnings area:\n%s", v)
	}
	m, _ = send(m, key("i"))
	if v := viewText(m); strings.Contains(v, "config:") {
		t.Fatalf("the second i did not close the block:\n%s", v)
	}
	wantView(t, m, "Warnings 1")
}

// TestInfoBlockLines checks every line of the contract with the exchange on.
//
// @spec FR-012
// @spec FR-014
func TestInfoBlockLines(t *testing.T) {
	m := infoScreen(t, infoAnswer())
	wantView(t, m,
		"config:   /home/u/.config/memortex/config.toml",
		"data:     /home/u/.local/share/memortex",
		"log:      /home/u/.local/share/memortex/daemon.log",
		"token:    /home/u/.local/share/memortex/api.token",
		"api port: 47821  on",
		"instance: laptop",
		"exchange: on, folder /home/u/sync",
	)
	if v := viewText(m); strings.Contains(v, "(not found)") {
		t.Fatalf("an existing config must not be marked not found:\n%s", v)
	}
}

// TestInfoBlockMarksMissingConfig checks the "(not found)" suffix.
//
// @spec FR-012
func TestInfoBlockMarksMissingConfig(t *testing.T) {
	a := infoAnswer()
	a.Info.ConfigExists = false
	m := infoScreen(t, a)
	wantView(t, m, "config:   /home/u/.config/memortex/config.toml (not found)")
}

// TestInfoBlockExchangeOffNamesTheSetting is FR-016.
//
// @spec FR-016
func TestInfoBlockExchangeOffNamesTheSetting(t *testing.T) {
	a := infoAnswer()
	a.Info.SyncDir = ""
	m := infoScreen(t, a)
	wantView(t, m, "exchange: off — set [sync] dir in the config file")
	if v := viewText(m); strings.Contains(v, "exchange: on") {
		t.Fatalf("exchange shown as on:\n%s", v)
	}
}

// TestInfoBlockAPIPortShowsStateAndReason checks the api port line.
//
// @spec FR-012
func TestInfoBlockAPIPortShowsStateAndReason(t *testing.T) {
	a := infoAnswer()
	a.API = apiproto.APIStatus{State: apiproto.APIFailed, Reason: "port_in_use"}
	m := infoScreen(t, a)
	wantView(t, m, "api port: 47821  failed  (port_in_use)")
}

// TestInfoBlockWithoutInfoObject is the old-daemon case of the contract.
//
// @spec FR-014
func TestInfoBlockWithoutInfoObject(t *testing.T) {
	a := statusAnswer()
	m := infoScreen(t, a)
	wantView(t, m, "info: not available (update the daemon)")
}

// TestInfoBlockLinesAreCutToTheWidth checks that a long path never makes a
// line wider than the screen.
//
// @spec FR-012
func TestInfoBlockLinesAreCutToTheWidth(t *testing.T) {
	a := infoAnswer()
	a.Info.ConfigPath = "/" + strings.Repeat("deep/", 60) + "config.toml"
	m := infoScreen(t, a)
	wantView(t, m, "config:   /deep/")
	for _, l := range strings.Split(viewText(m), "\n") {
		if n := len([]rune(l)); n > m.width {
			t.Fatalf("line of %d columns is wider than the screen (%d): %q", n, m.width, l)
		}
	}
}

// TestInfoBlockRemovesControlCharacters checks the sanitizers (contract "Both").
//
// @spec FR-014
func TestInfoBlockRemovesControlCharacters(t *testing.T) {
	a := infoAnswer()
	a.Info.InstanceName = "lap\atop\x00x"
	a.Info.DataDir = "/data\rX"
	m := infoScreen(t, a)
	wantView(t, m, "instance: laptopx")
	v := viewText(m)
	for _, bad := range []string{"\a", "\x00", "\r"} {
		if strings.Contains(v, bad) {
			t.Fatalf("view holds the control character %q:\n%s", bad, v)
		}
	}
}

// TestInfoKeyIsListedInTheBottomLine checks the "i info" key help.
//
// @spec FR-012
func TestInfoKeyIsListedInTheBottomLine(t *testing.T) {
	a := infoAnswer()
	m := statusScreenModel(t, statusBackend(&a))
	lines := strings.Split(viewText(m), "\n")
	if b := lines[len(lines)-1]; !strings.Contains(b, "i info") {
		t.Fatalf("bottom line = %q, want it to contain %q", b, "i info")
	}
}

// TestInfoBlockHiddenWhenStale checks that the open info block disappears when
// the daemon connection drops: the screen shows the normal stale view.
//
// @created-by review-024-phase-4
// @spec FR-012
func TestInfoBlockHiddenWhenStale(t *testing.T) {
	m := infoScreen(t, infoAnswer())
	wantView(t, m, "config:   /home/u/.config/memortex/config.toml")
	m, _ = send(m, statusRefreshMsg{err: apiclient.ErrNotRunning})
	if !m.stale {
		t.Fatal("setup: the model is not stale")
	}
	v := viewText(m)
	for _, s := range []string{"config:", "data:     ", "token:    ", "instance: "} {
		if strings.Contains(v, s) {
			t.Fatalf("the info block stays on a stale screen (%q):\n%s", s, v)
		}
	}
}
