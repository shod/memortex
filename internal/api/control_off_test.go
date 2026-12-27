package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// TestSyncOneOffSourceAnswers202WithOff: a request for one source whose
// collector is off answers 202 with an empty started list and the name in off.
//
// @created-by T012
// @spec FR-008
func TestSyncOneOffSourceAnswers202WithOff(t *testing.T) {
	e := newControlEnv(t)
	e.syncer.off = []string{"codex"}

	rec := e.send(t, http.MethodPost, "/sync", `{"source":"codex"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body %q)", rec.Code, rec.Body.String())
	}
	for _, want := range []string{`"started":[]`, `"busy":[]`, `"off":["codex"]`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("body = %q, want it to hold %s", rec.Body.String(), want)
		}
	}
	if calls := e.syncer.callList(); !slices.Equal(calls, []string{"codex"}) {
		t.Fatalf("Sync calls = %q, want [codex]", calls)
	}
}

// TestSyncAllListsOffAndStartsOthers: a sync of all sources starts the other
// sources and lists the off source.
//
// @created-by T012
// @spec FR-008
func TestSyncAllListsOffAndStartsOthers(t *testing.T) {
	e := newControlEnv(t)
	e.syncer.started = []string{"claude-code", "notes"}
	e.syncer.off = []string{"codex"}

	rec := e.send(t, http.MethodPost, "/sync", `{}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.SyncAnswer](t, rec)
	if !slices.Equal(got.Started, []string{"claude-code", "notes"}) || !slices.Equal(got.Off, []string{"codex"}) {
		t.Fatalf("answer = %+v, want started [claude-code notes], off [codex]", got)
	}
}

// TestSyncWithoutOffSourceLeavesOffOut: with no off source the JSON has no off
// field, so the answer is the same as before the collector switches.
//
// @created-by T012
// @spec SC-005
func TestSyncWithoutOffSourceLeavesOffOut(t *testing.T) {
	for name, off := range map[string][]string{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			e := newControlEnv(t)
			e.syncer.started = []string{"claude-code"}
			e.syncer.off = off

			for _, path := range []string{"/sync", "/sync/pause", "/sync/resume"} {
				rec := e.send(t, http.MethodPost, path, "")
				if strings.Contains(rec.Body.String(), `"off"`) {
					t.Errorf("POST %s body = %q, want no off field", path, rec.Body.String())
				}
			}
		})
	}
}

// TestSyncOffSourceWhilePausedStays409: the user pause is checked first, also
// when the requested source is off.
//
// @created-by T012
// @spec FR-008
func TestSyncOffSourceWhilePausedStays409(t *testing.T) {
	e := newControlEnv(t)
	e.pauser.paused = true
	e.syncer.off = []string{"codex"}

	rec := e.send(t, http.MethodPost, "/sync", `{"source":"codex"}`)
	wantErrorCode(t, rec, http.StatusConflict, apiproto.CodePaused)
	if calls := e.syncer.callList(); len(calls) != 0 {
		t.Fatalf("Sync calls = %q, want none while paused", calls)
	}
}
