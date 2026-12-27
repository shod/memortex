package api

import (
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Request limits (contracts/access.md, Request checks).
const (
	// maxBodyBytes is the largest request body the API accepts.
	maxBodyBytes = 64 * 1024
	// maxOutcomeBodyBytes is the larger body limit of POST /outcomes only.
	//
	// @created-by T041
	maxOutcomeBodyBytes = 256 * 1024
	// maxURLBytes is the longest request URI (path and query) the API accepts.
	maxURLBytes = 4 * 1024
	// warnInterval is the shortest time between two warn lines of one error code.
	warnInterval = time.Minute
	// bearerScheme is the scheme of the Authorization header, with its space.
	bearerScheme = "Bearer "
)

// middlewareConfig holds what the request checks need.
//
// @created-by T008
type middlewareConfig struct {
	// Token is the bearer token every request must send. An empty Token
	// rejects every request.
	Token string
	// Port is the port of the listener. The Host header must name it.
	Port int
	// Logger receives the request log. A nil Logger discards it.
	Logger *slog.Logger
	// Now is the clock of the warn throttle. A nil Now means time.Now.
	Now func() time.Time
}

// newMiddleware returns the wrapper that logs each request and runs the checks
// of contracts/access.md in order: Host, Origin, token, size limits.
//
// @created-by T008
// @modified-by T013
// @spec FR-001
// @spec FR-004
// @spec FR-005
// @spec FR-006
// @spec FR-007
func newMiddleware(cfg middlewareConfig) func(http.Handler) http.Handler {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	chk := &requestChecker{
		token: []byte(cfg.Token),
		hosts: []string{
			fmt.Sprintf("127.0.0.1:%d", cfg.Port),
			fmt.Sprintf("localhost:%d", cfg.Port),
		},
	}
	th := &warnThrottle{now: now, last: make(map[string]time.Time)}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rw := &statusWriter{ResponseWriter: w}

			if code := chk.check(r); code != "" {
				if code == apiproto.CodeUnauthorized {
					rw.Header().Set("WWW-Authenticate", "Bearer")
				}
				writeErrorStatus(rw, apiproto.StatusFor(code), code)
				if th.allow(code) {
					logger.WarnContext(r.Context(), "request rejected", "code", code)
				}
			} else {
				r.Body = http.MaxBytesReader(rw, r.Body, bodyLimit(r))
				next.ServeHTTP(rw, r)
			}

			// r.Pattern is set by the mux that ran inside next; it is empty
			// for a request that a check rejected.
			logger.DebugContext(r.Context(), "request",
				"method", r.Method,
				"route", r.Pattern,
				"status", rw.statusCode(),
				"duration_ms", float64(time.Since(start).Microseconds())/1000,
			)
		})
	}
}

// requestChecker runs the checks of contracts/access.md.
type requestChecker struct {
	token []byte
	hosts []string
}

// check returns the error code of the first failed check, or "" when the
// request passes.
//
// @created-by T013
func (c *requestChecker) check(r *http.Request) string {
	if !c.hostOK(r.Host) {
		return apiproto.CodeMisdirectedHost
	}
	if len(r.Header.Values("Origin")) > 0 {
		return apiproto.CodeForbiddenOrigin
	}
	if !c.tokenOK(r.Header.Get("Authorization")) {
		return apiproto.CodeUnauthorized
	}
	if r.ContentLength > bodyLimit(r) {
		return apiproto.CodeTooLarge
	}
	uri := r.RequestURI
	if uri == "" {
		uri = r.URL.RequestURI()
	}
	if len(uri) > maxURLBytes {
		return apiproto.CodeTooLarge
	}
	return ""
}

// bodyLimit returns the body size limit of the request: 256 KiB for
// POST /outcomes, 64 KiB for every other route.
//
// @created-by T041
func bodyLimit(r *http.Request) int64 {
	if r.Method == http.MethodPost && r.URL.Path == "/outcomes" {
		return maxOutcomeBodyBytes
	}
	return maxBodyBytes
}

// hostOK reports whether host is one of the accepted loopback names.
func (c *requestChecker) hostOK(host string) bool {
	for _, h := range c.hosts {
		if strings.EqualFold(host, h) {
			return true
		}
	}
	return false
}

// tokenOK reports whether the Authorization value is "Bearer <token>". The
// token is compared in constant time. An empty configured token never matches.
func (c *requestChecker) tokenOK(auth string) bool {
	if len(c.token) == 0 || len(auth) < len(bearerScheme) || !strings.EqualFold(auth[:len(bearerScheme)], bearerScheme) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(auth[len(bearerScheme):]), c.token) == 1
}

// warnThrottle lets one warn line per error code through in each interval.
type warnThrottle struct {
	now  func() time.Time
	mu   sync.Mutex
	last map[string]time.Time
}

// allow reports whether code may be logged now, and records it when it may.
func (t *warnThrottle) allow(code string) bool {
	now := t.now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if prev, ok := t.last[code]; ok && now.Sub(prev) < warnInterval {
		return false
	}
	t.last[code] = now
	return true
}

// statusWriter records the status code of the answer. It keeps the optional
// interfaces of the real writer reachable through Unwrap, so that
// http.ResponseController (flush, write deadlines) still works.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap returns the wrapped writer for http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// statusCode returns the status that was sent (200 when the handler wrote nothing).
func (w *statusWriter) statusCode() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}
