package panel

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the side status block: views.sideStatus and the part side-status
// (feature 027, data-model SideStatus, research R5).
//
// @created-by T007
// @spec FR-012

// sideAddr is the panel listen address the tests pass to views.sideStatus.
const sideAddr = "127.0.0.1:47900"

func TestSideStatus(t *testing.T) {
	tests := []struct {
		name       string
		status     apiproto.Status
		err        error
		wantDaemon StateBadge
		wantSync   StateBadge
	}{
		{
			name:       "running",
			status:     apiproto.Status{State: "running"},
			wantDaemon: StateBadge{Kind: "ok", Word: "running"},
			wantSync:   StateBadge{Kind: "ok", Word: "running"},
		},
		{
			name:       "paused",
			status:     apiproto.Status{State: "running", Paused: true},
			wantDaemon: StateBadge{Kind: "ok", Word: "running"},
			wantSync:   StateBadge{Kind: "warn", Word: "paused"},
		},
		{
			name:       "daemon down, no cache",
			err:        apiclient.ErrNotRunning,
			wantDaemon: StateBadge{Kind: "fail", Word: "down"},
			wantSync:   StateBadge{Kind: "none", Word: "unknown"},
		},
		{
			name:       "daemon refused",
			err:        &apiproto.APIError{Code: apiproto.CodeInternal, Message: "boom"},
			wantDaemon: StateBadge{Kind: "fail", Word: "error"},
			wantSync:   StateBadge{Kind: "none", Word: "unknown"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fb := newFakeBackend()
			fb.OnStatus = answer[apiproto.Status]{V: tc.status, Err: tc.err}
			vs := newViews(fb, func() time.Time { return fixedNow })
			got := vs.sideStatus(t.Context(), sideAddr)
			if got.Daemon != tc.wantDaemon {
				t.Errorf("Daemon = %+v, want %+v", got.Daemon, tc.wantDaemon)
			}
			if got.Sync != tc.wantSync {
				t.Errorf("Sync = %+v, want %+v", got.Sync, tc.wantSync)
			}
			if got.Address != sideAddr {
				t.Errorf("Address = %q, want %q", got.Address, sideAddr)
			}
		})
	}
}

func TestSideStatusKeepsLastSyncWhenDown(t *testing.T) {
	// A down daemon after a good answer keeps the cached Sync badge (cache key "side").
	fb := newFakeBackend()
	fb.OnStatus.V = apiproto.Status{State: "running", Paused: true}
	vs := newViews(fb, func() time.Time { return fixedNow })
	vs.sideStatus(t.Context(), sideAddr)

	fb.OnStatus = answer[apiproto.Status]{Err: errors.New("connection refused")}
	got := vs.sideStatus(t.Context(), sideAddr)
	if want := (StateBadge{Kind: "fail", Word: "down"}); got.Daemon != want {
		t.Errorf("Daemon = %+v, want %+v", got.Daemon, want)
	}
	if want := (StateBadge{Kind: "warn", Word: "paused"}); got.Sync != want {
		t.Errorf("Sync = %+v, want %+v", got.Sync, want)
	}
}

func TestSideStatusPart(t *testing.T) {
	fb := newFakeBackend()
	fb.OnStatus.V = apiproto.Status{State: "running"}
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	code, body := getBody(t, srv, client, "/parts/side-status")
	if code != http.StatusOK {
		t.Fatalf("GET /parts/side-status: status %d, want 200", code)
	}
	mustContain(t, body,
		`id="side-status"`,
		`hx-get="/parts/side-status"`,
		"brain:daemon from:body",
		"brain:sync.started from:body",
		"brain:sync.finished from:body",
		"brain:reload from:body",
	)
}
