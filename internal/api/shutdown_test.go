package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// fakeStopper is a Stopper that records the reasons and runs a hook at each call.
type fakeStopper struct {
	mu      sync.Mutex
	reasons []string
	onStop  func()
}

func (f *fakeStopper) RequestStop(reason string) {
	f.mu.Lock()
	f.reasons = append(f.reasons, reason)
	hook := f.onStop
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
}

func (f *fakeStopper) reasonList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.reasons...)
}

// shutdownHandler builds a server with the fake Stopper (nil means no stopper).
func shutdownHandler(s Stopper) http.Handler {
	return New(Deps{Stopper: s}, testOptions()...).Handler()
}

// @created-by T021
// @spec FR-025
func TestShutdownAnswers202AndStopsAfterTheAnswer(t *testing.T) {
	st := &fakeStopper{}
	h := shutdownHandler(st)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/shutdown", http.NoBody)
	req.Host = testHost()
	req.Header.Set("Authorization", "Bearer "+mwToken(1))
	rec := httptest.NewRecorder()

	// The hook reads the recorder at the moment of the stop call: the answer must
	// be written and flushed by then.
	var codeAtStop int
	var bodyAtStop string
	var flushedAtStop bool
	st.onStop = func() {
		codeAtStop = rec.Code
		bodyAtStop = rec.Body.String()
		flushedAtStop = rec.Flushed
	}
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.ShutdownAnswer](t, rec)
	if !got.Stopping {
		t.Fatalf("stopping = false, want true")
	}
	if reasons := st.reasonList(); len(reasons) != 1 || reasons[0] != "api" {
		t.Fatalf("RequestStop calls = %v, want [api]", reasons)
	}
	if codeAtStop != http.StatusAccepted || !strings.Contains(bodyAtStop, `"stopping":true`) {
		t.Fatalf("at the stop call the answer was code %d body %q, want 202 with the body", codeAtStop, bodyAtStop)
	}
	if !flushedAtStop {
		t.Fatalf("the answer was not flushed before RequestStop")
	}
}

// @created-by T021
// @spec FR-025
func TestShutdownWithoutTokenIs401AndDoesNotStop(t *testing.T) {
	st := &fakeStopper{}
	h := shutdownHandler(st)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/shutdown", http.NoBody)
	req.Host = testHost()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (body %q)", rec.Code, rec.Body.String())
	}
	if reasons := st.reasonList(); len(reasons) != 0 {
		t.Fatalf("RequestStop calls = %v, want none", reasons)
	}
}

// @created-by T021
// @spec FR-025
func TestShutdownGetIs405WithAllowPost(t *testing.T) {
	st := &fakeStopper{}
	rec := do(t, shutdownHandler(st), http.MethodGet, "/shutdown")

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); allow != http.MethodPost {
		t.Fatalf("Allow = %q, want %q", allow, http.MethodPost)
	}
	if reasons := st.reasonList(); len(reasons) != 0 {
		t.Fatalf("RequestStop calls = %v, want none", reasons)
	}
}

// @created-by T021
// @spec FR-025
func TestShutdownWithoutStopperIs503Unavailable(t *testing.T) {
	rec := do(t, shutdownHandler(nil), http.MethodPost, "/shutdown")

	wantErrorCode(t, rec, http.StatusServiceUnavailable, "unavailable")
}

// @created-by T021
// @spec FR-025
func TestShutdownTwiceAnswers202Twice(t *testing.T) {
	st := &fakeStopper{}
	h := shutdownHandler(st)

	for i := range 2 {
		rec := do(t, h, http.MethodPost, "/shutdown")
		if rec.Code != http.StatusAccepted {
			t.Fatalf("request %d: status = %d, want 202", i+1, rec.Code)
		}
	}
}
