package panel

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// securityHeaders go on every answer (contracts/routes.md, research R4).
var securityHeaders = map[string]string{
	"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self'; frame-ancestors 'none'",
	"X-Content-Type-Options":  "nosniff",
	"Referrer-Policy":         "no-referrer",
	"Cache-Control":           "no-store",
}

// isOpenRoute reports whether the path needs no session cookie.
func isOpenRoute(path string) bool {
	return path == "/login" || path == "/_login-code" || path == "/_ping" || strings.HasPrefix(path, "/static/")
}

// panelPort returns the port the request came in on. It reads the listener
// address and falls back to the port of the Host header.
func panelPort(r *http.Request) string {
	if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		if _, port, err := net.SplitHostPort(addr.String()); err == nil {
			return port
		}
	}
	_, port, _ := net.SplitHostPort(r.Host)
	return port
}

// isLocalHost reports whether host is 127.0.0.1 or localhost.
func isLocalHost(host string) bool {
	return host == "127.0.0.1" || host == "localhost"
}

// hostOK checks the Host header: 127.0.0.1:<port> or localhost:<port>.
func hostOK(r *http.Request) bool {
	host, port, err := net.SplitHostPort(r.Host)
	return err == nil && isLocalHost(host) && port == panelPort(r)
}

// originOK checks a non-GET request: the Origin is the panel origin, or the
// Origin is absent or "null" and Sec-Fetch-Site is same-origin. Edge and
// Chrome send "Origin: null" for a plain form POST from a page with
// Referrer-Policy no-referrer; the browser sets Sec-Fetch-Site and a page
// cannot change it, and a sandboxed frame of another site sends cross-site.
func originOK(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || origin == "null" {
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.Path != "" || u.User != nil {
		return false
	}
	return isLocalHost(u.Hostname()) && u.Port() == panelPort(r)
}

// Guard wraps next with the request guards of contracts/routes.md: the Host
// check (421), the session check (401), the Origin check for non-GET (403)
// and the security headers on every answer. The routes /login, /_login-code,
// /_ping and /static/* need no session; /_login-code and /_ping check their
// own Bearer secret, so they skip the Origin check too.
//
// @created-by T010
// @modified-by T011
// @spec FR-008, FR-009, FR-010
func Guard(next http.Handler, auth *authStore) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		for k, v := range securityHeaders {
			h.Set(k, v)
		}
		if !hostOK(r) {
			http.Error(w, "misdirected request", http.StatusMisdirectedRequest)
			return
		}
		if isOpenRoute(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if c, err := r.Cookie(sessionCookie); err != nil || !auth.validSession(c.Value) {
			writeHTML(w, http.StatusUnauthorized, openFromTrayMsg)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !originOK(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
