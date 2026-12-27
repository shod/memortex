package api

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

const mwPort = 47821

// mwToken builds a 43-character base64url token at run time from a seeded
// generator. It is never a string literal, so no secret scanner sees it.
func mwToken(seed uint64) string {
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], seed)
	rng := rand.New(rand.NewChaCha8(key))
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(rng.IntN(256))
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// logCapture is an in-memory slog handler that keeps every record.
type logCapture struct {
	mu      sync.Mutex
	records []slog.Record
}

func (c *logCapture) Enabled(context.Context, slog.Level) bool { return true }

func (c *logCapture) Handle(_ context.Context, r slog.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.records = append(c.records, r.Clone())
	return nil
}

func (c *logCapture) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *logCapture) WithGroup(string) slog.Handler      { return c }

// byLevel returns the records of one level.
func (c *logCapture) byLevel(level slog.Level) []slog.Record {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []slog.Record
	for _, r := range c.records {
		if r.Level == level {
			out = append(out, r)
		}
	}
	return out
}

// dump flattens every record (message, keys and values) into one string.
func (c *logCapture) dump() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var b strings.Builder
	for _, r := range c.records {
		b.WriteString(r.Message)
		r.Attrs(func(a slog.Attr) bool {
			fmt.Fprintf(&b, " %s=%v", a.Key, a.Value.Any())
			return true
		})
		b.WriteByte('\n')
	}
	return b.String()
}

// attr returns the value of the attribute key in r.
func attr(r slog.Record, key string) (slog.Value, bool) {
	var (
		v     slog.Value
		found bool
	)
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			v, found = a.Value, true
			return false
		}
		return true
	})
	return v, found
}

// fakeClock is a clock the test moves by hand.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

// mwRig is a middleware in front of a small mux. reached counts the requests
// that got past the checks.
type mwRig struct {
	handler http.Handler
	token   string
	logs    *logCapture
	clock   *fakeClock
	reached *int
}

func newMWRig(t *testing.T) *mwRig {
	t.Helper()
	token := mwToken(1)
	logs := &logCapture{}
	clock := &fakeClock{now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	reached := new(int)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		*reached++
		_, _ = io.WriteString(w, "ok")
	})
	mux.HandleFunc("POST /sync", func(w http.ResponseWriter, r *http.Request) {
		*reached++
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, "ok")
	})

	h := newMiddleware(middlewareConfig{
		Token:  token,
		Port:   mwPort,
		Logger: slog.New(logs),
		Now:    clock.Now,
	})(mux)
	return &mwRig{handler: h, token: token, logs: logs, clock: clock, reached: reached}
}

// req describes one request. Empty fields get the good default; the auth
// value "-" removes the Authorization header.
type req struct {
	method, target string
	host           string
	origin         string // "" means no Origin header
	auth           string // "" means the good token; "-" means no header
	body           string
	header         map[string]string
}

func (rig *mwRig) send(t *testing.T, q req) *httptest.ResponseRecorder {
	t.Helper()
	if q.method == "" {
		q.method = http.MethodGet
	}
	if q.target == "" {
		q.target = "/status"
	}
	var body io.Reader = http.NoBody
	if q.body != "" {
		body = strings.NewReader(q.body)
	}
	r := httptest.NewRequestWithContext(t.Context(), q.method, q.target, body)
	r.Host = fmt.Sprintf("127.0.0.1:%d", mwPort)
	if q.host != "" {
		r.Host = q.host
	}
	if q.origin != "" {
		r.Header.Set("Origin", q.origin)
	}
	switch q.auth {
	case "":
		r.Header.Set("Authorization", "Bearer "+rig.token)
	case "-":
	default:
		r.Header.Set("Authorization", q.auth)
	}
	for k, v := range q.header {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	rig.handler.ServeHTTP(rec, r)
	return rec
}

// wantReject checks status, error code and the headers of a failed check.
func wantReject(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
	if e := decodeError(t, rec); e.Code != code || e.Message == "" {
		t.Fatalf("error = %+v, want code %q with a message", e, code)
	}
	got := rec.Header().Get("WWW-Authenticate")
	if code == apiproto.CodeUnauthorized && got != "Bearer" {
		t.Fatalf("WWW-Authenticate = %q, want Bearer", got)
	}
	if code != apiproto.CodeUnauthorized && got != "" {
		t.Fatalf("WWW-Authenticate = %q for code %q, want none", got, code)
	}
	for k := range rec.Header() {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Fatalf("header %q must never be written", k)
		}
	}
	if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
		t.Fatalf("Content-Type = %q, want %q", ct, jsonContentType)
	}
}

// @created-by T008
// @spec FR-001
func TestMiddlewareCorrectTokenPasses(t *testing.T) {
	for _, host := range []string{"127.0.0.1:47821", "localhost:47821"} {
		rig := newMWRig(t)
		rec := rig.send(t, req{host: host})
		if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
			t.Fatalf("host %q: got %d %q, want 200 ok", host, rec.Code, rec.Body.String())
		}
		if *rig.reached != 1 {
			t.Fatalf("host %q: handler reached %d times, want 1", host, *rig.reached)
		}
	}
}

// @created-by T008
// @spec FR-007
func TestMiddlewareHostCheck(t *testing.T) {
	for _, host := range []string{
		"", "127.0.0.1", "localhost", "127.0.0.1:1", "localhost:80",
		"evil.example:47821", "127.0.0.1.evil.example:47821", "[::1]:47821", "0.0.0.0:47821",
	} {
		t.Run(host, func(t *testing.T) {
			rig := newMWRig(t)
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/status", http.NoBody)
			r.Host = host
			r.Header.Set("Authorization", "Bearer "+rig.token)
			rec := httptest.NewRecorder()
			rig.handler.ServeHTTP(rec, r)
			wantReject(t, rec, http.StatusMisdirectedRequest, apiproto.CodeMisdirectedHost)
			if *rig.reached != 0 {
				t.Fatal("handler must not run")
			}
		})
	}
}

// @created-by T008
// @spec FR-005
func TestMiddlewareOriginCheck(t *testing.T) {
	for _, origin := range []string{"http://localhost:47821", "https://evil.example", "null"} {
		rig := newMWRig(t)
		rec := rig.send(t, req{origin: origin})
		wantReject(t, rec, http.StatusForbidden, apiproto.CodeForbiddenOrigin)
		if *rig.reached != 0 {
			t.Fatal("handler must not run")
		}
	}
}

// @created-by T008
// @spec FR-004
func TestMiddlewareTokenCheck(t *testing.T) {
	good := mwToken(1)
	cases := map[string]string{
		"missing":           "-",
		"empty value":       "Bearer ",
		"no value":          "Bearer",
		"wrong scheme":      "Basic " + good,
		"raw token":         good,
		"two parts":         "Bearer " + good + " extra",
		"wrong length":      "Bearer " + good[:len(good)-1],
		"longer than token": "Bearer " + good + "A",
		"wrong token":       "Bearer " + mwToken(2),
	}
	for name, auth := range cases {
		t.Run(name, func(t *testing.T) {
			rig := newMWRig(t)
			rec := rig.send(t, req{auth: auth})
			wantReject(t, rec, http.StatusUnauthorized, apiproto.CodeUnauthorized)
			if *rig.reached != 0 {
				t.Fatal("handler must not run")
			}
		})
	}
}

// @created-by T008
// @spec FR-004
func TestMiddlewareCheckOrder(t *testing.T) {
	cases := []struct {
		name   string
		q      req
		status int
		code   string
	}{
		{
			"host before origin and token",
			req{host: "evil.example:47821", origin: "https://evil.example", auth: "-"},
			http.StatusMisdirectedRequest, apiproto.CodeMisdirectedHost,
		},
		{
			"host before origin with good token",
			req{host: "evil.example:47821", origin: "https://evil.example"},
			http.StatusMisdirectedRequest, apiproto.CodeMisdirectedHost,
		},
		{
			"origin before token",
			req{origin: "https://evil.example", auth: "-"},
			http.StatusForbidden, apiproto.CodeForbiddenOrigin,
		},
		{
			"origin with good token",
			req{origin: "https://evil.example"},
			http.StatusForbidden, apiproto.CodeForbiddenOrigin,
		},
		{
			"token before body size",
			req{method: http.MethodPost, target: "/sync", auth: "-", body: strings.Repeat("a", maxBodyBytes+1)},
			http.StatusUnauthorized, apiproto.CodeUnauthorized,
		},
		{
			"token before url size",
			req{target: "/status?q=" + strings.Repeat("a", maxURLBytes), auth: "-"},
			http.StatusUnauthorized, apiproto.CodeUnauthorized,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := newMWRig(t)
			wantReject(t, rig.send(t, c.q), c.status, c.code)
			if *rig.reached != 0 {
				t.Fatal("handler must not run")
			}
		})
	}
}

// @created-by T008
// @spec FR-006
func TestMiddlewareBodyLimit(t *testing.T) {
	rig := newMWRig(t)

	rec := rig.send(t, req{method: http.MethodPost, target: "/sync", body: strings.Repeat("a", maxBodyBytes+1)})
	wantReject(t, rec, http.StatusRequestEntityTooLarge, apiproto.CodeTooLarge)
	if *rig.reached != 0 {
		t.Fatal("handler must not run for a body over the limit")
	}

	rec = rig.send(t, req{method: http.MethodPost, target: "/sync", body: strings.Repeat("a", maxBodyBytes)})
	if rec.Code != http.StatusOK {
		t.Fatalf("body of exactly %d bytes: status = %d, want 200", maxBodyBytes, rec.Code)
	}
}

// @created-by T008
// @spec FR-006
func TestMiddlewareURLLimit(t *testing.T) {
	rig := newMWRig(t)

	long := "/status?q=" + strings.Repeat("a", maxURLBytes)
	wantReject(t, rig.send(t, req{target: long}), http.StatusRequestEntityTooLarge, apiproto.CodeTooLarge)
	if *rig.reached != 0 {
		t.Fatal("handler must not run for a URL over the limit")
	}

	const prefix = "/status?q="
	exact := prefix + strings.Repeat("a", maxURLBytes-len(prefix)) // exactly the limit
	if rec := rig.send(t, req{target: exact}); rec.Code != http.StatusOK {
		t.Fatalf("URL of exactly %d bytes: status = %d, want 200", maxURLBytes, rec.Code)
	}
}

// @created-by T008
// @spec FR-006
func TestMiddlewareFailedChecksReturnOnlyErrorBody(t *testing.T) {
	rig := newMWRig(t)
	rec := rig.send(t, req{auth: "-"})
	wantReject(t, rec, http.StatusUnauthorized, apiproto.CodeUnauthorized)
	if strings.Contains(rec.Body.String(), "ok") && !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("body %q holds data", rec.Body.String())
	}
	// decodeError already rejects unknown fields; the body must be one object.
	if strings.Count(strings.TrimSpace(rec.Body.String()), "\n") != 0 {
		t.Fatalf("body %q is not one JSON object", rec.Body.String())
	}
}

// @created-by T008
// @spec FR-006
func TestMiddlewareDebugLinePerRequest(t *testing.T) {
	rig := newMWRig(t)
	rig.send(t, req{})
	rig.send(t, req{method: http.MethodPost, target: "/sync", body: "x"})
	rig.send(t, req{auth: "-"})

	debug := rig.logs.byLevel(slog.LevelDebug)
	if len(debug) != 3 {
		t.Fatalf("debug lines = %d, want 3 (one per request)\n%s", len(debug), rig.logs.dump())
	}
	want := []struct {
		method, route string
		status        int64
	}{
		{"GET", "GET /status", 200},
		{"POST", "POST /sync", 200},
		{"GET", "", 401},
	}
	for i, w := range want {
		r := debug[i]
		if v, ok := attr(r, "method"); !ok || v.String() != w.method {
			t.Errorf("line %d: method = %v (found %v), want %q", i, v, ok, w.method)
		}
		if v, ok := attr(r, "route"); !ok || (w.route != "" && v.String() != w.route) {
			t.Errorf("line %d: route = %v (found %v), want %q", i, v, ok, w.route)
		}
		if v, ok := attr(r, "status"); !ok || v.Int64() != w.status {
			t.Errorf("line %d: status = %v (found %v), want %d", i, v, ok, w.status)
		}
		if _, ok := attr(r, "duration_ms"); !ok {
			t.Errorf("line %d: no duration_ms attribute", i)
		}
	}
}

// @created-by T008
// @spec FR-006
func TestMiddlewareLogsNeverHoldSecrets(t *testing.T) {
	rig := newMWRig(t)
	querySecret := "q-" + mwToken(7)
	bodySecret := "b-" + mwToken(8)
	headerSecret := "h-" + mwToken(9)
	badToken := mwToken(10)

	rig.send(t, req{
		target: "/status?q=" + querySecret,
		header: map[string]string{"X-Custom": headerSecret},
	})
	rig.send(t, req{method: http.MethodPost, target: "/sync", body: bodySecret})
	rig.send(t, req{
		target: "/status?q=" + querySecret,
		auth:   "Bearer " + badToken,
		header: map[string]string{"X-Custom": headerSecret},
	})
	rig.send(t, req{origin: "https://" + headerSecret + ".example"})
	rig.send(t, req{host: headerSecret + ".example:47821"})

	out := rig.logs.dump()
	if out == "" {
		t.Fatal("no log lines at all")
	}
	for name, secret := range map[string]string{
		"good token": rig.token, "bad token": badToken, "query": querySecret,
		"body": bodySecret, "header value": headerSecret,
	} {
		if strings.Contains(out, secret) {
			t.Errorf("log holds the %s:\n%s", name, out)
		}
	}
	if strings.Contains(out, "Bearer") {
		t.Errorf("log holds the Authorization scheme:\n%s", out)
	}
}

// @created-by T008
// @spec FR-006
func TestMiddlewareWarnsOncePerCodePerMinute(t *testing.T) {
	rig := newMWRig(t)
	warns := func() int { return len(rig.logs.byLevel(slog.LevelWarn)) }

	// 401: many failures inside one minute give one warn line.
	for range 5 {
		rig.send(t, req{auth: "-"})
		rig.clock.Advance(5 * time.Second)
	}
	if got := warns(); got != 1 {
		t.Fatalf("after 5 x 401 in 25 s: warn lines = %d, want 1", got)
	}

	// 403 and 421 have their own budget.
	rig.send(t, req{origin: "https://evil.example"})
	rig.send(t, req{origin: "https://evil.example"})
	rig.send(t, req{host: "evil.example:47821"})
	rig.send(t, req{host: "evil.example:47821"})
	if got := warns(); got != 3 {
		t.Fatalf("after one 403 and one 421 burst: warn lines = %d, want 3", got)
	}

	// 55 s after the first 401 warn: still inside the minute, no new line.
	rig.clock.Advance(30 * time.Second)
	rig.send(t, req{auth: "-"})
	if got := warns(); got != 3 {
		t.Fatalf("401 again inside one minute: warn lines = %d, want 3", got)
	}

	// More than a minute after the first 401 warn: the next failure warns again.
	rig.clock.Advance(10 * time.Second)
	rig.send(t, req{auth: "-"})
	if got := warns(); got != 4 {
		t.Fatalf("401 after the minute: warn lines = %d, want 4", got)
	}

	// Successful requests never warn.
	before := warns()
	rig.clock.Advance(time.Hour)
	rig.send(t, req{})
	if warns() != before {
		t.Fatal("a successful request must not warn")
	}
}
