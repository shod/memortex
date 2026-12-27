package panel

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Limits of the login codes and the sessions (data-model.md LoginCode and Session).
const (
	codeTTL         = 60 * time.Second
	sessionTTL      = 12 * time.Hour
	maxOpenCodes    = 16
	maxSessions     = 32
	sweepEvery      = time.Minute
	sessionCookie   = "brain_panel"
	secretBytes     = 32
	invalidLinkPage = "This link is no longer valid. Open the panel from the tray again."
	openFromTrayMsg = "Open the panel from the tray or run <code>memortex-panel open</code>."
)

// loginCode is a one-time code that waits for /login.
//
// @created-by T011
type loginCode struct {
	value   string
	created time.Time
}

// session is one browser session. It has a fixed end time (no renewal).
//
// @created-by T011
type session struct {
	id      string
	expires time.Time
}

// authStore keeps the one-time login codes and the browser sessions in memory
// (research R3, data-model.md LoginCode and Session). A server stop ends all
// of them. Expired entries are swept on each new code and at most once a
// minute on any other access.
//
// @created-by T008
// @modified-by T011
// @spec FR-007, FR-008, FR-011
type authStore struct {
	now func() time.Time

	mu        sync.Mutex
	codes     []loginCode
	sessions  []session
	lastSweep time.Time
}

// newAuthStore builds an empty store that reads time from now.
//
// @created-by T008
func newAuthStore(now func() time.Time) *authStore {
	return &authStore{now: now, lastSweep: now()}
}

// randomToken returns 32 random bytes as 43 base64url characters.
//
// @created-by T011
func randomToken() string {
	var b [secretBytes]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read does not fail on supported platforms
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// sweepLocked drops expired codes and sessions. The caller holds a.mu.
func (a *authStore) sweepLocked(now time.Time) {
	codes := a.codes[:0]
	for _, c := range a.codes {
		if now.Sub(c.created) <= codeTTL {
			codes = append(codes, c)
		}
	}
	a.codes = codes
	sessions := a.sessions[:0]
	for _, s := range a.sessions {
		if !now.After(s.expires) {
			sessions = append(sessions, s)
		}
	}
	a.sessions = sessions
	a.lastSweep = now
}

// maybeSweepLocked sweeps when the last sweep is older than a minute.
func (a *authStore) maybeSweepLocked(now time.Time) {
	if now.Sub(a.lastSweep) >= sweepEvery {
		a.sweepLocked(now)
	}
}

// NewCode makes a one-time login code (43 base64url characters, valid 60 s).
// At most 16 codes stay open; the oldest is dropped when a 17th is made.
//
// @created-by T008
// @modified-by T011
func (a *authStore) NewCode() string {
	now := a.now()
	code := randomToken()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sweepLocked(now)
	a.codes = append(a.codes, loginCode{value: code, created: now})
	if len(a.codes) > maxOpenCodes {
		a.codes = append([]loginCode(nil), a.codes[len(a.codes)-maxOpenCodes:]...)
	}
	return code
}

// redeem burns a code. It returns true once for a known, fresh code. The
// compare is constant time and visits every stored code.
//
// @created-by T011
func (a *authStore) redeem(code string) bool {
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.maybeSweepLocked(now)
	found := -1
	for i, c := range a.codes {
		if subtle.ConstantTimeCompare([]byte(c.value), []byte(code)) == 1 && now.Sub(c.created) <= codeTTL {
			found = i
		}
	}
	if found < 0 {
		return false
	}
	a.codes = append(a.codes[:found], a.codes[found+1:]...)
	return true
}

// newSession starts a session and returns its id. At most 32 sessions stay;
// the oldest is dropped.
//
// @created-by T011
func (a *authStore) newSession() string {
	now := a.now()
	id := randomToken()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sweepLocked(now)
	a.sessions = append(a.sessions, session{id: id, expires: now.Add(sessionTTL)})
	if len(a.sessions) > maxSessions {
		a.sessions = append([]session(nil), a.sessions[len(a.sessions)-maxSessions:]...)
	}
	return id
}

// validSession reports whether id is a live session. The compare is constant time.
//
// @created-by T011
func (a *authStore) validSession(id string) bool {
	if id == "" {
		return false
	}
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.maybeSweepLocked(now)
	ok := false
	for _, s := range a.sessions {
		if subtle.ConstantTimeCompare([]byte(s.id), []byte(id)) == 1 && !now.After(s.expires) {
			ok = true
		}
	}
	return ok
}

// secretOK checks "Authorization: Bearer <secret>" in constant time. An empty
// secret never matches.
//
// @created-by T011
func secretOK(r *http.Request, secret string) bool {
	if secret == "" {
		return false
	}
	token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found {
		return false
	}
	got, want := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// writeHTML writes a small HTML message page. The body is trusted markup.
func writeHTML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte("<!doctype html><meta charset=\"utf-8\"><title>memortex panel</title><p>" + body + "</p>\n"))
}

// loginHandler serves GET /login?c=<code>: a good code starts a session, sets
// the cookie and redirects to /; any other code gets the 401 page.
//
// @created-by T011
// @spec FR-007, FR-008
func loginHandler(a *authStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.redeem(r.URL.Query().Get("c")) {
			writeHTML(w, http.StatusUnauthorized, invalidLinkPage)
			return
		}
		// The panel is plain http on loopback, so Secure would stop the browser from sending the cookie.
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure is impossible on http://127.0.0.1
			Name:     sessionCookie,
			Value:    a.newSession(),
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
		})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}

// loginCodeHandler serves POST /_login-code for memortex-panel open (Bearer secret).
//
// @created-by T011
// @spec FR-007
func loginCodeHandler(a *authStore, secret string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !secretOK(r, secret) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"code": a.NewCode()})
	}
}

// pingHandler serves GET /_ping (Bearer secret): 204 when the secret is right.
//
// @created-by T011
func pingHandler(secret string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !secretOK(r, secret) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
