package apiclient

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the Settings, UpdateSettings, Sync, Pause and Resume calls.
//
// They use a hand-written httptest server (apiclient cannot import
// internal/api) that records the request and answers with JSON shaped like the
// real handlers.
//
// @created-by T058
// @spec FR-020, FR-021, FR-022, FR-023, FR-043

const settingsJSON = `{"settings":[` +
	`{"key":"daily_usd","type":"number","value":1.5,"default":1,"min":0,"max":100,"label":"Daily USD"},` +
	`{"key":"mode","type":"enum","value":"a","default":"a","values":["a","b"],"label":"Mode"}]}`

// controlAPI records the last request.
type controlAPI struct {
	srv *httptest.Server

	mu          sync.Mutex
	method      string
	path        string
	body        string
	auth        string
	contentType string
	origin      string
}

func newControlAPI(t *testing.T, code int, body string) *controlAPI {
	t.Helper()
	f := &controlAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.method, f.path, f.body = r.Method, r.URL.Path, string(raw)
		f.auth = r.Header.Get("Authorization")
		f.contentType = r.Header.Get("Content-Type")
		f.origin = r.Header.Get("Origin")
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *controlAPI) client(token string) *Client {
	return New(Endpoint{Addr: strings.TrimPrefix(f.srv.URL, "http://"), Token: token})
}

// check verifies the recorded request and the common headers.
func (f *controlAPI) check(t *testing.T, token, method, path, body string, wantJSON bool) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.method != method || f.path != path {
		t.Errorf("request = %s %s, want %s %s", f.method, f.path, method, path)
	}
	if f.body != body {
		t.Errorf("body = %q, want %q", f.body, body)
	}
	if f.auth != "Bearer "+token {
		t.Error("Authorization header is not the Bearer token")
	}
	if f.origin != "" {
		t.Errorf("Origin = %q, want none", f.origin)
	}
	wantCT := ""
	if wantJSON {
		wantCT = "application/json"
	}
	if f.contentType != wantCT {
		t.Errorf("Content-Type = %q, want %q", f.contentType, wantCT)
	}
}

func TestSettingsDecodes(t *testing.T) {
	tok := testToken(51)
	api := newControlAPI(t, http.StatusOK, settingsJSON)

	got, err := api.client(tok).Settings(t.Context())
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	api.check(t, tok, "GET", "/settings", "", false)
	if len(got) != 2 || got[0].Key != "daily_usd" || got[0].Type != "number" ||
		got[0].Value != 1.5 || got[0].Label != "Daily USD" {
		t.Fatalf("settings = %+v", got)
	}
	if len(got[1].Values) != 2 || got[1].Value != "a" {
		t.Errorf("enum setting = %+v", got[1])
	}
}

func TestUpdateSettingsSendsObject(t *testing.T) {
	tok := testToken(52)
	api := newControlAPI(t, http.StatusOK, settingsJSON)

	got, err := api.client(tok).UpdateSettings(t.Context(), map[string]any{"daily_usd": 2.5})
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	api.check(t, tok, "PATCH", "/settings", `{"daily_usd":2.5}`, true)
	if len(got) != 2 {
		t.Errorf("settings = %d, want the full list of 2", len(got))
	}
}

func TestUpdateSettingsInvalidHasFields(t *testing.T) {
	api := newControlAPI(t, http.StatusUnprocessableEntity,
		`{"error":{"code":"invalid_settings","message":"bad","fields":`+
			`[{"name":"daily_usd","problem":"must be at most 100"}]}}`)

	got, err := api.client(testToken(53)).UpdateSettings(t.Context(), map[string]any{"daily_usd": 999})
	if got != nil {
		t.Errorf("settings = %+v, want nil", got)
	}
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *apiproto.APIError", err)
	}
	if apiErr.Code != apiproto.CodeInvalidSettings || len(apiErr.Fields) != 1 ||
		apiErr.Fields[0].Name != "daily_usd" || apiErr.Fields[0].Problem != "must be at most 100" {
		t.Errorf("api error = %+v", apiErr)
	}
}

func TestSyncAll(t *testing.T) {
	tok := testToken(54)
	api := newControlAPI(t, http.StatusAccepted, `{"started":["claude-code"],"busy":["other"],"paused":false}`)

	got, err := api.client(tok).Sync(t.Context(), "")
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	api.check(t, tok, "POST", "/sync", `{}`, true)
	if len(got.Started) != 1 || got.Started[0] != "claude-code" ||
		len(got.Busy) != 1 || got.Busy[0] != "other" || got.Paused {
		t.Errorf("answer = %+v", got)
	}
}

func TestSyncOneSource(t *testing.T) {
	tok := testToken(55)
	api := newControlAPI(t, http.StatusAccepted, `{"started":["x"],"busy":[],"paused":false}`)

	if _, err := api.client(tok).Sync(t.Context(), "x"); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	api.check(t, tok, "POST", "/sync", `{"source":"x"}`, true)
}

func TestSyncPausedIsAPIError(t *testing.T) {
	api := newControlAPI(t, http.StatusConflict,
		`{"error":{"code":"paused","message":"sync is paused"}}`)

	_, err := api.client(testToken(56)).Sync(t.Context(), "")
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != apiproto.CodePaused {
		t.Fatalf("err = %v, want APIError with code paused", err)
	}
}

func TestSyncUnknownSourceIsNotFound(t *testing.T) {
	api := newControlAPI(t, http.StatusNotFound,
		`{"error":{"code":"not_found","message":"unknown source"}}`)

	_, err := api.client(testToken(57)).Sync(t.Context(), "nope")
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != apiproto.CodeNotFound {
		t.Fatalf("err = %v, want APIError with code not_found", err)
	}
}

func TestPauseAndResume(t *testing.T) {
	tok := testToken(58)

	api := newControlAPI(t, http.StatusOK, `{"started":[],"busy":[],"paused":true}`)
	got, err := api.client(tok).Pause(t.Context())
	if err != nil {
		t.Fatalf("Pause: %v", err)
	}
	api.check(t, tok, "POST", "/sync/pause", "", false)
	if !got.Paused {
		t.Errorf("pause answer = %+v, want paused", got)
	}

	api = newControlAPI(t, http.StatusOK, `{"started":[],"busy":[],"paused":false}`)
	got, err = api.client(tok).Resume(t.Context())
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	api.check(t, tok, "POST", "/sync/resume", "", false)
	if got.Paused {
		t.Errorf("resume answer = %+v, want not paused", got)
	}
}

// controlCalls lists every call of this task, reduced to its error.
func controlCalls() []overviewCall {
	ctx := context.Background()
	return []overviewCall{
		{"Settings", "/settings", func(c *Client) error { _, err := c.Settings(ctx); return err }},
		{"UpdateSettings", "/settings", func(c *Client) error {
			_, err := c.UpdateSettings(ctx, map[string]any{"k": 1})
			return err
		}},
		{"Sync", "/sync", func(c *Client) error { _, err := c.Sync(ctx, ""); return err }},
		{"Pause", "/sync/pause", func(c *Client) error { _, err := c.Pause(ctx); return err }},
		{"Resume", "/sync/resume", func(c *Client) error { _, err := c.Resume(ctx); return err }},
	}
}

func TestControlUnauthorizedIsErrUnauthorized(t *testing.T) {
	api := newControlAPI(t, http.StatusUnauthorized,
		`{"error":{"code":"unauthorized","message":"bad token"}}`)
	c := api.client(testToken(59))

	for _, tc := range controlCalls() {
		if err := tc.call(c); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("%s: err = %v, want ErrUnauthorized", tc.name, err)
		}
	}
}

func TestControlRefusedIsErrNotRunning(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	c := New(Endpoint{Addr: addr, Token: testToken(60)})

	for _, tc := range controlCalls() {
		if err := tc.call(c); !errors.Is(err, ErrNotRunning) {
			t.Errorf("%s: err = %v, want ErrNotRunning", tc.name, err)
		}
	}
}

// Tests for the Shutdown call.
//
// @created-by T022
// @spec FR-025

func TestShutdownSendsPostAndDecodes(t *testing.T) {
	tok := testToken(61)
	api := newControlAPI(t, http.StatusAccepted, `{"stopping":true}`)

	got, err := api.client(tok).Shutdown(t.Context())
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	api.check(t, tok, "POST", "/shutdown", "", false)
	if !got.Stopping {
		t.Errorf("answer = %+v, want stopping", got)
	}
}

func TestShutdownUnavailableIsAPIError(t *testing.T) {
	api := newControlAPI(t, http.StatusServiceUnavailable,
		`{"error":{"code":"unavailable","message":"no stopper"}}`)

	_, err := api.client(testToken(62)).Shutdown(t.Context())
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != apiproto.CodeUnavailable {
		t.Fatalf("err = %v, want APIError with code unavailable", err)
	}
}

func TestShutdownRefusedIsErrNotRunning(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}

	_, err = New(Endpoint{Addr: addr, Token: testToken(63)}).Shutdown(t.Context())
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("err = %v, want ErrNotRunning", err)
	}
}

// @created-by T013
// @spec FR-060
func TestDoctorProbeDecodesAnswer(t *testing.T) {
	tok := testToken(13)
	api := newControlAPI(t, http.StatusOK, `{"ok":false,"failed_step":"insert","error":"attempt to write a readonly database"}`)

	got, err := api.client(tok).DoctorProbe(t.Context())
	if err != nil {
		t.Fatalf("DoctorProbe: %v", err)
	}
	api.check(t, tok, http.MethodPost, "/doctor/probe", "", false)
	if got.OK || got.FailedStep != "insert" || got.Error != "attempt to write a readonly database" {
		t.Errorf("answer = %+v", got)
	}
}
