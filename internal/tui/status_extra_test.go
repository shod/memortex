package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T031
//
// Tests of the parts of the status screen that go beyond T029: the syncing
// set after lost events, text from the API, many warnings, the stale mark.

// TestStatusSyncingClearedWhenEventsMayBeLost: a "dropped" event forgets the
// syncing set, so a lost sync.finished cannot leave a source "syncing".
func TestStatusSyncingClearedWhenEventsMayBeLost(t *testing.T) {
	answer := statusAnswer()
	m := statusScreenModel(t, statusBackend(&answer))
	m, _ = send(m, eventMsg{event: testEvent(1, apiproto.EventSyncStarted, `{"source":"claude"}`)})
	m, _ = send(m, eventMsg{event: testEvent(2, apiproto.EventDropped, `{}`)})
	if len(m.status.syncing) != 0 {
		t.Fatalf("syncing = %v after dropped, want empty", m.status.syncing)
	}
}

// TestStatusSyncEventWithoutSourceIsIgnored: bad event data changes nothing.
func TestStatusSyncEventWithoutSourceIsIgnored(t *testing.T) {
	answer := statusAnswer()
	m := statusScreenModel(t, statusBackend(&answer))
	m, _ = send(m, eventMsg{event: testEvent(1, apiproto.EventSyncStarted, `{}`)})
	m, _ = send(m, eventMsg{event: testEvent(2, apiproto.EventSyncStarted, `not json`)})
	if len(m.status.syncing) != 0 {
		t.Fatalf("syncing = %v, want empty", m.status.syncing)
	}
}

// TestStatusScreenSanitizesAPIText: control sequences in API text never reach
// the view.
func TestStatusScreenSanitizesAPIText(t *testing.T) {
	answer := statusAnswer()
	answer.API = apiproto.APIStatus{State: apiproto.APIFailed, Reason: "bad\x1b[31mred"}
	answer.Warnings = []apiproto.WarningDTO{{Source: "co\x1b]0;x\x07dex", Kind: "kind\none", Message: "line1\nline2\x1b[2J"}}
	m := statusScreenModel(t, statusBackend(&answer))
	v := viewText(m)
	if strings.ContainsRune(v, 0x1b) {
		t.Fatalf("view holds an escape character:\n%q", v)
	}
	wantView(t, m, "codex kind one: line1 line2")
}

// TestStatusScreenManyWarningsFit80x24: a long list is cut with a count and
// every line fits the window.
func TestStatusScreenManyWarningsFit80x24(t *testing.T) {
	answer := statusAnswer()
	answer.Warnings = nil
	for i := range 40 {
		answer.Warnings = append(answer.Warnings, apiproto.WarningDTO{
			Source: "claude", Kind: "format", Message: fmt.Sprintf("warning %d %s", i, strings.Repeat("long ", 30)),
		})
	}
	m := goldenWindow(statusScreenModel(t, statusBackend(&answer)))
	wantView(t, m, "Warnings 40", "more")
	lines := strings.Split(viewText(m), "\n")
	if len(lines) != 24 {
		t.Fatalf("view has %d lines, want 24", len(lines))
	}
	for i, l := range lines {
		if w := len([]rune(l)); w != 80 {
			t.Errorf("line %d is %d cells wide, want 80: %q", i, w, l)
		}
	}
}

// TestStatusScreenKeepsOldDataAsStale: the status stays on screen with the
// stale mark when the daemon goes away (FR-008), and is read again on reconnect.
func TestStatusScreenKeepsOldDataAsStale(t *testing.T) {
	answer := statusAnswer()
	fb := statusBackend(&answer)
	m := statusScreenModel(t, fb)
	m, _ = send(m, statusRefreshMsg{err: apiclient.ErrNotRunning})
	if !m.stale {
		t.Fatal("stale = false, want true with a status on screen")
	}
	wantView(t, m, "cards          128", "(stale)")
	before := len(fb.CallsOf("Status"))
	m, _ = send(m, statusMsg{status: answer})
	if m.stale {
		t.Fatal("stale = true after the reconnect")
	}
	if n := len(fb.CallsOf("Status")); n <= before {
		t.Fatalf("Status calls = %d, want more than %d (reload after reconnect)", n, before)
	}
}

// TestStatusAnswerOnOtherScreenIsNotStaleData: the status answer alone does
// not mark the other screens stale, so they keep the connection message.
func TestStatusAnswerOnOtherScreenIsNotStaleData(t *testing.T) {
	answer := statusAnswer()
	m := connectedModel(t, statusBackend(&answer))
	m, _ = send(m, statusRefreshMsg{err: apiclient.ErrNotRunning})
	if m.stale {
		t.Fatal("stale = true on the search screen with no hits")
	}
}
