package panel

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Tests of the request guards: Host, session, Origin and security headers
// (contracts/routes.md Guards, research R4).
//
// @created-by T010
// @spec FR-008, FR-009, FR-010

// guardedPaths are the session routes that must refuse a request without a cookie.
var guardedPaths = []string{"/", "/search", "/cards/1", "/feed", "/sources", "/queue", "/settings", "/live"}

// wantHeaders are the headers every answer must carry.
var wantHeaders = map[string]string{
	"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self'; frame-ancestors 'none'",
	"X-Content-Type-Options":  "nosniff",
	"Referrer-Policy":         "no-referrer",
	"Cache-Control":           "no-store",
}

// send sends a request with an optional Host override and headers.
func send(t *testing.T, client *http.Client, method, target, host string, hdr map[string]string) (reply, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{StatusCode: resp.StatusCode, Header: resp.Header, Cookies: resp.Cookies()}, string(b)
}

// portOf returns the port of a test server.
func portOf(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Port()
}

// checkHeaders fails the test when a security header is missing or wrong.
// Static files answer with Cache-Control max-age=86400 (contracts/routes.md),
// so they are checked with checkStaticHeaders instead.
func checkHeaders(t *testing.T, r reply, what string) {
	t.Helper()
	checkHeadersExcept(t, r, what, "")
}

// checkStaticHeaders checks a /static answer: every header of wantHeaders but
// Cache-Control, which must be max-age=86400.
func checkStaticHeaders(t *testing.T, r reply, what string) {
	t.Helper()
	checkHeadersExcept(t, r, what, "Cache-Control")
	if got := r.Header.Get("Cache-Control"); got != "max-age=86400" {
		t.Errorf("%s: header Cache-Control = %q, want max-age=86400", what, got)
	}
}

// checkHeadersExcept checks the security headers and skips one name.
func checkHeadersExcept(t *testing.T, r reply, what, skip string) {
	t.Helper()
	for k, want := range wantHeaders {
		if k == skip {
			continue
		}
		if got := r.Header.Get(k); got != want {
			t.Errorf("%s: header %s = %q, want %q", what, k, got, want)
		}
	}
}

func TestGuardHostCheck(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	login(t, srv, client)
	port := portOf(t, srv)

	r, _ := send(t, client, http.MethodGet, srv.URL+"/", "evil.example:"+port, nil)
	if r.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("foreign Host: status %d, want 421", r.StatusCode)
	}
	checkHeaders(t, r, "421 answer")

	r, _ = send(t, client, http.MethodGet, srv.URL+"/static/htmx.min.js", "evil.example:"+port, nil)
	if r.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("foreign Host on open route: status %d, want 421", r.StatusCode)
	}

	for _, host := range []string{"localhost:" + port, "127.0.0.1:" + port} {
		r, _ = send(t, client, http.MethodGet, srv.URL+"/", host, nil)
		if r.StatusCode == http.StatusMisdirectedRequest {
			t.Errorf("Host %s: refused with 421", host)
		}
	}
}

func TestGuardNoBackendCallOnForeignHost(t *testing.T) {
	fb := newFakeBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	port := portOf(t, srv)
	for _, p := range guardedPaths {
		if p == "/live" {
			continue
		}
		_, _ = send(t, client, http.MethodGet, srv.URL+p, "evil.example:"+port, nil)
	}
	if calls := fb.Calls(); len(calls) != 0 {
		t.Errorf("foreign Host reached the backend: %v", calls)
	}
}

func TestGuardRequiresSession(t *testing.T) {
	for _, p := range guardedPaths {
		t.Run(p, func(t *testing.T) {
			fb := newFakeBackend()
			srv, client := newTestPanel(t, fb)
			r, body := get(t, client, srv.URL+p, nil)
			if r.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status %d, want 401", r.StatusCode)
			}
			if !strings.Contains(body, openFromTray) {
				t.Errorf("body lacks %q: %q", openFromTray, body)
			}
			if r.Header.Get("Content-Type") == "text/event-stream" {
				t.Error("401 answer is a stream")
			}
			if calls := fb.Calls(); len(calls) != 0 {
				t.Errorf("no cookie but backend called: %v", calls)
			}
			checkHeaders(t, r, "401 answer")
		})
	}
}

func TestGuardOpenRoutesNeedNoCookie(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())

	r, _ := get(t, client, srv.URL+"/static/htmx.min.js", nil)
	if r.StatusCode != http.StatusOK {
		t.Errorf("/static/htmx.min.js: status %d, want 200", r.StatusCode)
	}
	checkStaticHeaders(t, r, "static answer")

	// A wrong code gets the login answer (401 page), not the guard's.
	r, body := get(t, client, srv.URL+"/login?c=wrong", nil)
	if r.StatusCode != http.StatusUnauthorized {
		t.Errorf("/login wrong code: status %d, want 401", r.StatusCode)
	}
	if !strings.Contains(body, invalidLinkText) {
		t.Errorf("/login wrong code: body %q lacks %q", body, invalidLinkText)
	}
	checkHeaders(t, r, "login answer")
}

func TestGuardOrigin(t *testing.T) {
	cases := []struct {
		name    string
		hdr     func(port string) map[string]string
		allowed bool
	}{
		{"evil origin", func(string) map[string]string { return map[string]string{"Origin": "http://evil.example"} }, false},
		{"cross-site without origin", func(string) map[string]string { return map[string]string{"Sec-Fetch-Site": "cross-site"} }, false},
		{"no origin and no fetch site", func(string) map[string]string { return nil }, false},
		{"panel origin 127.0.0.1", func(p string) map[string]string { return map[string]string{"Origin": "http://127.0.0.1:" + p} }, true},
		{"panel origin localhost", func(p string) map[string]string { return map[string]string{"Origin": "http://localhost:" + p} }, true},
		{"same-origin without origin", func(string) map[string]string { return map[string]string{"Sec-Fetch-Site": "same-origin"} }, true},
		{"null origin from a same-origin form", func(string) map[string]string {
			return map[string]string{"Origin": "null", "Sec-Fetch-Site": "same-origin"}
		}, true},
		{"null origin from a sandboxed foreign frame", func(string) map[string]string {
			return map[string]string{"Origin": "null", "Sec-Fetch-Site": "cross-site"}
		}, false},
		{"null origin without fetch site", func(string) map[string]string { return map[string]string{"Origin": "null"} }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fb := newFakeBackend()
			srv, client := newTestPanel(t, fb)
			login(t, srv, client)
			hdr := tc.hdr(portOf(t, srv))
			r, _ := send(t, client, http.MethodPost, srv.URL+"/pause", "", hdr)
			if tc.allowed {
				if r.StatusCode == http.StatusForbidden {
					t.Error("status 403, the guard must allow this POST")
				}
				return
			}
			if r.StatusCode != http.StatusForbidden {
				t.Errorf("status %d, want 403", r.StatusCode)
			}
			if calls := fb.Calls(); len(calls) != 0 {
				t.Errorf("refused POST reached the backend: %v", calls)
			}
			checkHeaders(t, r, "403 answer")
		})
	}
}

func TestGuardOriginDoesNotApplyToGet(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	login(t, srv, client)
	r, _ := get(t, client, srv.URL+"/", map[string]string{"Origin": "http://evil.example"})
	if r.StatusCode == http.StatusForbidden {
		t.Error("GET refused by the Origin check; only non-GET is checked")
	}
}

func TestGuardHeadersOnEveryAnswer(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	login(t, srv, client)
	for _, p := range []string{"/", "/sources", "/no-such-page"} {
		r, _ := get(t, client, srv.URL+p, nil)
		checkHeaders(t, r, "GET "+p)
	}
	r, _ := get(t, client, srv.URL+"/static/htmx.min.js", nil)
	checkStaticHeaders(t, r, "GET /static/htmx.min.js")
}
