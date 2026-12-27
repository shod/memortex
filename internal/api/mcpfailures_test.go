package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// fakeMCPFailures is an MCPFailureRecorder that records every call.
//
// @created-by T050
type fakeMCPFailures struct {
	mu    sync.Mutex
	err   error
	calls []apiproto.MCPFailureReport
}

func (f *fakeMCPFailures) RecordMCPFailure(_ context.Context, report apiproto.MCPFailureReport) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, report)

	return f.err
}

// callList returns a copy of the reports that RecordMCPFailure received.
func (f *fakeMCPFailures) callList() []apiproto.MCPFailureReport {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

// validFailureJSON is the request example of the contract.
const validFailureJSON = `{"tool":"search_context","at":"2026-11-11T10:15:00Z","error":"invalid limit: must be 1-50"}`

// newFailureHandler builds a server. A nil rec leaves Deps.MCPFailures unset.
func newFailureHandler(rec *fakeMCPFailures) http.Handler {
	deps := Deps{Pauser: &fakePauser{}}
	if rec != nil {
		deps.MCPFailures = rec
	}

	return New(deps, testOptions()...).Handler()
}

// @created-by T050
// @spec FR-052
func TestMCPFailuresStored(t *testing.T) {
	rec := &fakeMCPFailures{}
	h := newFailureHandler(rec)

	got := doBody(t, h, http.MethodPost, "/mcp/failures", strings.NewReader(validFailureJSON))

	if got.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", got.Code, got.Body.String())
	}
	calls := rec.callList()
	if len(calls) != 1 {
		t.Fatalf("recorder calls = %d, want 1", len(calls))
	}
	want := time.Date(2026, 11, 11, 10, 15, 0, 0, time.UTC)
	if calls[0].Tool != "search_context" || calls[0].Error != "invalid limit: must be 1-50" || !calls[0].At.Equal(want) {
		t.Fatalf("report = %+v, want search_context, the contract error and at %v", calls[0], want)
	}
}

// @created-by T050
// @spec FR-052
func TestMCPFailuresBadBodyIs400(t *testing.T) {
	cases := map[string]string{
		"empty tool":  `{"tool":"","at":"2026-11-11T10:15:00Z","error":"boom"}`,
		"empty error": `{"tool":"search_context","at":"2026-11-11T10:15:00Z","error":""}`,
		"bad at":      `{"tool":"search_context","at":"yesterday","error":"boom"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			rec := &fakeMCPFailures{}
			h := newFailureHandler(rec)

			got := doBody(t, h, http.MethodPost, "/mcp/failures", strings.NewReader(body))

			wantErrorCode(t, got, http.StatusBadRequest, apiproto.CodeBadRequest)
			if n := len(rec.callList()); n != 0 {
				t.Fatalf("recorder calls = %d, want 0 for a bad body", n)
			}
		})
	}
}

// @created-by T050
// @spec FR-052
func TestMCPFailuresWithoutRecorderIs503(t *testing.T) {
	h := newFailureHandler(nil)

	got := doBody(t, h, http.MethodPost, "/mcp/failures", strings.NewReader(validFailureJSON))

	wantErrorCode(t, got, http.StatusServiceUnavailable, apiproto.CodeUnavailable)
}

// @created-by T050
// @spec FR-052
func TestMCPFailuresWithoutTokenIs401(t *testing.T) {
	rec := &fakeMCPFailures{}
	h := newFailureHandler(rec)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp/failures", strings.NewReader(validFailureJSON))
	req.Host = testHost()
	req.Header.Set("Content-Type", "application/json")
	got := httptest.NewRecorder()

	h.ServeHTTP(got, req)

	wantErrorCode(t, got, http.StatusUnauthorized, apiproto.CodeUnauthorized)
	if n := len(rec.callList()); n != 0 {
		t.Fatalf("recorder calls = %d, want 0 without the token", n)
	}
}

// @created-by T050
// @spec FR-052
func TestStatusHasMCPFailures(t *testing.T) {
	at := apiproto.Time{Time: time.Date(2026, 11, 11, 10, 15, 0, 0, time.UTC)}
	status := apiproto.Status{
		State: "running",
		MCPFailures: apiproto.MCPFailures{
			Count24h: 2,
			Last:     &apiproto.MCPFailureReport{Tool: "search_context", At: at, Error: "invalid limit: must be 1-50"},
		},
	}
	h := New(Deps{Status: fakeStatus{status: status}, Pauser: &fakePauser{}}, testOptions()...).Handler()

	got := do(t, h, http.MethodGet, "/status")

	if got.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", got.Code, got.Body.String())
	}
	body := got.Body.String()
	for _, want := range []string{
		`"mcp_failures":{"count_24h":2,"last":{"tool":"search_context","at":"2026-11-11T10:15:00Z","error":"invalid limit: must be 1-50"}}`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body %q does not contain %s", body, want)
		}
	}
}

// @created-by T050
// @spec FR-052
func TestStatusMCPFailuresWithoutRowsHasNoLast(t *testing.T) {
	h := New(Deps{Status: fakeStatus{status: apiproto.Status{State: "running"}}, Pauser: &fakePauser{}}, testOptions()...).Handler()

	got := do(t, h, http.MethodGet, "/status")

	if !strings.Contains(got.Body.String(), `"mcp_failures":{"count_24h":0}`) {
		t.Fatalf("body %q, want mcp_failures with count_24h 0 and no last", got.Body.String())
	}
}
