package apiclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the exported generic request Client.Do.
//
// @created-by T035
// @spec FR-002

// doSeen keeps what the test server received.
type doSeen struct {
	method, path, query, auth, contentType, body string
}

// doServer starts a server that records the request and answers with status and body.
func doServer(t *testing.T, status int, body string, seen *doSeen) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(strings.Builder)
		raw := make([]byte, 4096)
		for {
			n, err := r.Body.Read(raw)
			buf.Write(raw[:n])
			if err != nil {
				break
			}
		}
		if seen != nil {
			*seen = doSeen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), buf.String()}
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return New(Endpoint{Addr: srv.Listener.Addr().String(), Token: testToken(35)})
}

func TestDoSendsTokenAndBody(t *testing.T) {
	var seen doSeen
	c := doServer(t, http.StatusOK, `{"n":7,"extra":"ignored"}`, &seen)

	var out struct {
		N int `json:"n"`
	}
	in := map[string]string{"a": "b"}
	q := url.Values{"x": {"1"}}
	if err := c.Do(t.Context(), http.MethodPost, "/m/thing", q, in, &out); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if seen.method != http.MethodPost || seen.path != "/m/thing" || seen.query != "x=1" {
		t.Errorf("request = %+v", seen)
	}
	if seen.auth != "Bearer "+testToken(35) {
		t.Errorf("Authorization = %q", seen.auth)
	}
	if seen.contentType != "application/json" || seen.body != `{"a":"b"}` {
		t.Errorf("content type %q, body %q", seen.contentType, seen.body)
	}
	if out.N != 7 {
		t.Errorf("out.N = %d, want 7", out.N)
	}
}

func TestDoNilInSendsNoBody(t *testing.T) {
	var seen doSeen
	c := doServer(t, http.StatusOK, `{}`, &seen)

	if err := c.Do(t.Context(), http.MethodGet, "/m/thing", nil, nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if seen.body != "" || seen.contentType != "" {
		t.Errorf("body %q, content type %q; want both empty", seen.body, seen.contentType)
	}
}

func TestDoNilOutDropsBody(t *testing.T) {
	c := doServer(t, http.StatusOK, `not json at all`, nil)

	if err := c.Do(t.Context(), http.MethodGet, "/m/thing", nil, nil, nil); err != nil {
		t.Errorf("Do with nil out: %v, want nil", err)
	}
}

func TestDoUnauthorized(t *testing.T) {
	c := doServer(t, http.StatusUnauthorized, `{}`, nil)

	err := c.Do(t.Context(), http.MethodGet, "/m/thing", nil, nil, nil)
	if !errors.Is(err, ErrUnauthorized) {
		t.Errorf("err = %v, want ErrUnauthorized", err)
	}
}

func TestDoErrorEnvelope(t *testing.T) {
	body := `{"error":{"code":"bad_request","message":"bad input","fields":[{"name":"title","problem":"required"}]}}`
	c := doServer(t, http.StatusBadRequest, body, nil)

	err := c.Do(t.Context(), http.MethodPost, "/m/thing", nil, map[string]string{}, nil)
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *apiproto.APIError", err)
	}
	if apiErr.Code != "bad_request" || apiErr.Message != "bad input" || len(apiErr.Fields) != 1 || apiErr.Fields[0] != (apiproto.FieldProblem{Name: "title", Problem: "required"}) {
		t.Errorf("APIError = %+v", apiErr)
	}
}

// TestDoKeepsReceivedStatusOfModuleCode checks that a code unknown to the core map
// keeps the real HTTP status of the answer.
func TestDoKeepsReceivedStatusOfModuleCode(t *testing.T) {
	body := `{"error":{"code":"module_code","message":"module refused"}}`
	c := doServer(t, http.StatusConflict, body, nil)

	err := c.Do(t.Context(), http.MethodPost, "/m/thing", nil, map[string]string{}, nil)
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *apiproto.APIError", err)
	}
	if apiErr.HTTPStatus() != http.StatusConflict {
		t.Errorf("HTTPStatus() = %d, want %d", apiErr.HTTPStatus(), http.StatusConflict)
	}
}

func TestDoOtherStatus(t *testing.T) {
	c := doServer(t, http.StatusBadGateway, `<html>oops</html>`, nil)

	err := c.Do(t.Context(), http.MethodGet, "/m/thing", nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("err = %v, want an error with status 502", err)
	}
	var apiErr *apiproto.APIError
	if errors.As(err, &apiErr) {
		t.Errorf("err = %v, must not be an APIError", err)
	}
}

func TestDoDialErrorIsNotRunning(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	c := New(Endpoint{Addr: addr, Token: testToken(36)})

	err = c.Do(t.Context(), http.MethodGet, "/m/thing", nil, nil, nil)
	if !errors.Is(err, ErrNotRunning) {
		t.Errorf("err = %v, want ErrNotRunning", err)
	}
}

func TestDoRefusesAnswerAboveLimit(t *testing.T) {
	big := `"` + strings.Repeat("a", maxBodyBytes) + `"`
	c := doServer(t, http.StatusOK, big, nil)

	var out string
	err := c.Do(t.Context(), http.MethodGet, "/m/thing", nil, nil, &out)
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("err = %v, want a size error", err)
	}
	if out != "" {
		t.Errorf("out has %d bytes, want it untouched", len(out))
	}
}

// TestClientWithTimeoutCopies checks that WithTimeout returns a copy with the new timeout and
// leaves the receiver as it was.
func TestClientWithTimeoutCopies(t *testing.T) {
	c := New(Endpoint{Addr: "127.0.0.1:1"})
	if c.Timeout() != defaultTimeout {
		t.Fatalf("default timeout = %v, want %v", c.Timeout(), defaultTimeout)
	}
	long := c.WithTimeout(30 * time.Second)
	if long.Timeout() != 30*time.Second {
		t.Errorf("copy timeout = %v, want 30s", long.Timeout())
	}
	if c.Timeout() != defaultTimeout {
		t.Errorf("receiver timeout changed to %v", c.Timeout())
	}
}

// TestWriteTimeoutFor checks the timeout choice of the write calls.
//
// @created-by T006
func TestWriteTimeoutFor(t *testing.T) {
	cases := []struct {
		name         string
		client, want time.Duration
	}{
		{"default", defaultTimeout, 20 * time.Second},
		{"no timeout", 0, 0},
		{"longer client timeout", time.Minute, time.Minute},
		{"short client timeout", 50 * time.Millisecond, 20 * time.Second},
	}
	for _, tc := range cases {
		if got := writeTimeoutFor(tc.client); got != tc.want {
			t.Errorf("%s: writeTimeoutFor(%v) = %v, want %v", tc.name, tc.client, got, tc.want)
		}
	}
}

// TestWriteCallsOutliveClientTimeout checks that RecordNote and RecordOutcome wait longer than
// the client timeout, and that other calls keep it.
//
// @created-by T006
func TestWriteCallsOutliveClientTimeout(t *testing.T) {
	const delay = 150 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	c := New(Endpoint{Addr: srv.Listener.Addr().String(), Token: testToken(6)}, WithTimeout(50*time.Millisecond))

	if _, err := c.RecordNote(t.Context(), apiproto.NoteRequest{}); err != nil {
		t.Errorf("RecordNote: %v, want success", err)
	}
	if _, err := c.RecordOutcome(t.Context(), apiproto.OutcomeRequest{}); err != nil {
		t.Errorf("RecordOutcome: %v, want success", err)
	}
	if _, err := c.Status(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Status: %v, want a deadline error", err)
	}
	if c.Timeout() != 50*time.Millisecond {
		t.Errorf("client timeout changed to %v", c.Timeout())
	}
}
