package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// testOptions are the options that let a request with testHost and the
// test token pass the request checks.
func testOptions() []Option {
	return []Option{WithToken(mwToken(1)), WithPort(mwPort)}
}

// testHost is the Host header the request checks accept in tests.
func testHost() string { return fmt.Sprintf("127.0.0.1:%d", mwPort) }

// newTestHandler builds a server with a handler that panics on /boom.
func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	boom := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("secret internal detail")
	})
	return New(Deps{}, append(testOptions(), withExtraRoute("GET /boom", boom))...).Handler()
}

// do sends one request through the handler and returns the recorded answer.
func do(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody)
	req.Host = testHost()
	req.Header.Set("Authorization", "Bearer "+mwToken(1))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// decodeError decodes the error body and fails when it has the wrong shape.
func decodeError(t *testing.T, rec *httptest.ResponseRecorder) apiproto.APIError {
	t.Helper()
	var body apiproto.ErrorBody
	dec := json.NewDecoder(strings.NewReader(rec.Body.String()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		t.Fatalf("error body is not {\"error\":{...}}: %v (body %q)", err, rec.Body.String())
	}
	return body.Error
}

// @created-by T005
// @spec FR-024
func TestUnknownPathIs404NotFound(t *testing.T) {
	rec := do(t, newTestHandler(t), http.MethodGet, "/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if e := decodeError(t, rec); e.Code != apiproto.CodeNotFound || e.Message == "" {
		t.Fatalf("error = %+v, want code not_found with a message", e)
	}
}

// @created-by T005
// @spec FR-024
func TestWrongMethodIs405WithAllow(t *testing.T) {
	cases := []struct{ method, path string }{
		{http.MethodPost, "/status"},
		{http.MethodDelete, "/cards"},
		{http.MethodPut, "/settings"},
		{http.MethodGet, "/sync"},
	}
	h := newTestHandler(t)
	for _, c := range cases {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			rec := do(t, h, c.method, c.path)
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want 405", rec.Code)
			}
			if rec.Header().Get("Allow") == "" {
				t.Fatal("Allow header is empty")
			}
			if e := decodeError(t, rec); e.Code != apiproto.CodeMethodNotAllowed {
				t.Fatalf("code = %q, want method_not_allowed", e.Code)
			}
		})
	}
}

// @created-by T005
// @spec FR-024
func TestOptionsIs405(t *testing.T) {
	rec := do(t, newTestHandler(t), http.MethodOptions, "/status")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
	if e := decodeError(t, rec); e.Code != apiproto.CodeMethodNotAllowed {
		t.Fatalf("code = %q, want method_not_allowed", e.Code)
	}
}

// @created-by T005
// @spec FR-004
func TestNoAccessControlHeaders(t *testing.T) {
	h := newTestHandler(t)
	reqs := []struct{ method, path string }{
		{http.MethodGet, "/nope"},
		{http.MethodPost, "/status"},
		{http.MethodOptions, "/status"},
		{http.MethodGet, "/boom"},
	}
	for _, r := range reqs {
		rec := do(t, h, r.method, r.path)
		for name := range rec.Header() {
			if strings.HasPrefix(strings.ToLower(name), "access-control-") {
				t.Errorf("%s %s: unexpected header %s", r.method, r.path, name)
			}
		}
	}
}

// @created-by T005
// @spec FR-024
func TestJSONAnswersHaveCharset(t *testing.T) {
	const want = "application/json; charset=utf-8"
	h := newTestHandler(t)
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/nope"},
		{http.MethodPost, "/status"},
		{http.MethodGet, "/boom"},
	} {
		rec := do(t, h, r.method, r.path)
		if got := rec.Header().Get("Content-Type"); got != want {
			t.Errorf("%s %s: Content-Type = %q, want %q", r.method, r.path, got, want)
		}
	}
}

// @created-by T005
// @spec FR-040
func TestPanicIs500InternalFixedMessage(t *testing.T) {
	rec := do(t, newTestHandler(t), http.MethodGet, "/boom")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	e := decodeError(t, rec)
	if e.Code != apiproto.CodeInternal || e.Message == "" {
		t.Fatalf("error = %+v, want code internal with a message", e)
	}
	if strings.Contains(rec.Body.String(), "secret internal detail") {
		t.Fatal("panic value leaked into the answer")
	}
}

// @created-by T006
// @spec FR-008
func TestServeAndShutdownOnLoopback(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := New(Deps{}, WithToken(mwToken(1)), WithPort(ln.Addr().(*net.TCPAddr).Port))
	done := make(chan error, 1)
	go func() { done <- s.Serve(t.Context(), ln) }()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String()+"/nope", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+mwToken(1))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after Shutdown")
	}
}

// @created-by T006
// @spec FR-008
func TestServeStopsWhenContextEnds(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- New(Deps{}).Serve(ctx, ln) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return after the context ended")
	}
}
