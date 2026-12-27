package panel

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Tests of the login code, the session cookie and the secret-guarded routes
// (research R3, data-model.md LoginCode and Session).
//
// @created-by T009
// @spec FR-091

const (
	invalidLinkText = "This link is no longer valid. Open the panel from the tray again."
	openFromTray    = "Open the panel from the tray"
)

// reply is a finished response: the body is already read and closed.
type reply struct {
	StatusCode int
	Header     http.Header
	Cookies    []*http.Cookie
}

// get sends a GET with optional headers and returns the reply and body.
func get(t *testing.T, client *http.Client, target string, hdr map[string]string) (reply, string) {
	t.Helper()
	return do(t, client, http.MethodGet, target, hdr)
}

// do sends a request and reads the whole body.
func do(t *testing.T, client *http.Client, method, target string, hdr map[string]string) (reply, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, target, nil)
	if err != nil {
		t.Fatal(err)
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

// loginURL builds the /login link for a code.
func loginURL(srv *httptest.Server, code string) string {
	return srv.URL + "/login?c=" + url.QueryEscape(code)
}

// bearer builds an Authorization header map.
func bearer(secret string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + secret}
}

func TestNewCodeShapeAndUniqueness(t *testing.T) {
	a := newAuthStore(func() time.Time { return fixedNow })
	seen := map[string]bool{}
	for range 10 {
		c := a.NewCode()
		raw, err := base64.RawURLEncoding.DecodeString(c)
		if err != nil || len(c) != 43 || len(raw) != 32 {
			t.Fatalf("code %q: len %d, decode err %v, bytes %d", c, len(c), err, len(raw))
		}
		if seen[c] {
			t.Fatalf("code %q repeated", c)
		}
		seen[c] = true
	}
}

func TestLoginSetsCookieAndRedirects(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	code := envOf(t, client).auth.NewCode()
	resp, _ := get(t, client, loginURL(srv, code), nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/" {
		t.Fatalf("Location = %q, want /", loc)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies {
		if c.Name == "brain_panel" {
			session = c
		}
	}
	if session == nil {
		t.Fatal("no brain_panel cookie")
	}
	if !session.HttpOnly || session.SameSite != http.SameSiteStrictMode || session.Path != "/" || session.Domain != "" {
		t.Fatalf("cookie attributes wrong: %+v", session)
	}
	if raw, err := base64.RawURLEncoding.DecodeString(session.Value); err != nil || len(raw) != 32 {
		t.Fatalf("session id %q is not 32 base64url bytes (err %v)", session.Value, err)
	}
}

func TestLoginCodeIsSingleUse(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	code := envOf(t, client).auth.NewCode()
	if resp, _ := get(t, client, loginURL(srv, code), nil); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("first use: status %d, want 303", resp.StatusCode)
	}
	resp, body := get(t, client, loginURL(srv, code), nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("second use: status %d, want 401", resp.StatusCode)
	}
	if !strings.Contains(body, invalidLinkText) {
		t.Fatalf("second use: body %q lacks %q", body, invalidLinkText)
	}
	for _, c := range resp.Cookies {
		if c.Name == "brain_panel" {
			t.Fatal("a refused login must not set the cookie")
		}
	}
}

func TestLoginRefusesUnknownAndMissingCode(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	for _, target := range []string{srv.URL + "/login", srv.URL + "/login?c=", loginURL(srv, testSecret(43))} {
		resp, body := get(t, client, target, nil)
		if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, invalidLinkText) {
			t.Fatalf("%s: status %d body %q", target, resp.StatusCode, body)
		}
	}
}

func TestLoginCodeExpiresAfter60Seconds(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	code := envOf(t, client).auth.NewCode()
	clockOf(t, client).Advance(61 * time.Second)
	resp, body := get(t, client, loginURL(srv, code), nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, invalidLinkText) {
		t.Fatalf("status %d body %q, want 401 with the invalid-link page", resp.StatusCode, body)
	}
}

func TestLoginCodeValidAtExactly60Seconds(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	code := envOf(t, client).auth.NewCode()
	clockOf(t, client).Advance(60 * time.Second)
	if resp, _ := get(t, client, loginURL(srv, code), nil); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status %d, want 303 (valid while now-created <= 60 s)", resp.StatusCode)
	}
}

func TestSeventeenthCodeDropsTheOldest(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	auth := envOf(t, client).auth
	codes := make([]string, 17)
	for i := range codes {
		codes[i] = auth.NewCode()
	}
	if resp, _ := get(t, client, loginURL(srv, codes[0]), nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("oldest code: status %d, want 401", resp.StatusCode)
	}
	for _, i := range []int{1, 16} {
		if resp, _ := get(t, client, loginURL(srv, codes[i]), nil); resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("code %d: status %d, want 303", i, resp.StatusCode)
		}
	}
}

func TestSessionEndsAfter12Hours(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	login(t, srv, client)
	clockOf(t, client).Advance(12*time.Hour + time.Second)
	resp, body := get(t, client, srv.URL+"/", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", resp.StatusCode)
	}
	if !strings.Contains(body, openFromTray) {
		t.Fatalf("body %q lacks the open-from-tray text", body)
	}
}

func TestPageWithoutSessionShowsOpenFromTray(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	resp, body := get(t, client, srv.URL+"/", nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, openFromTray) {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
}

func TestSecretRoutesNeedBearer(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	routes := []struct{ method, path string }{
		{http.MethodPost, "/_login-code"},
		{http.MethodGet, "/_ping"},
	}
	headers := map[string]map[string]string{
		"missing":      nil,
		"wrong":        bearer(testSecret(43)),
		"wrong-scheme": {"Authorization": "Basic " + testPanelSecret},
		"bare":         {"Authorization": testPanelSecret},
	}
	for _, r := range routes {
		for name, hdr := range headers {
			if resp, _ := do(t, client, r.method, srv.URL+r.path, hdr); resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s %s (%s): status %d, want 401", r.method, r.path, name, resp.StatusCode)
			}
		}
	}
}

func TestPingWithSecret(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	resp, _ := get(t, client, srv.URL+"/_ping", bearer(testPanelSecret))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d, want 204", resp.StatusCode)
	}
}

func TestLoginCodeRouteIssuesWorkingCode(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	resp, body := do(t, client, http.MethodPost, srv.URL+"/_login-code", bearer(testPanelSecret))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, want 200", resp.StatusCode)
	}
	const prefix, suffix = `{"code":"`, `"}`
	body = strings.TrimSpace(body)
	if !strings.HasPrefix(body, prefix) || !strings.HasSuffix(body, suffix) {
		t.Fatalf("body %q is not a code answer", body)
	}
	code := strings.TrimSuffix(strings.TrimPrefix(body, prefix), suffix)
	if len(code) != 43 {
		t.Fatalf("code length %d, want 43", len(code))
	}
	if resp, _ := get(t, client, loginURL(srv, code), nil); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login with issued code: status %d, want 303", resp.StatusCode)
	}
}
