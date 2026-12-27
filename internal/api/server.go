package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Server timeouts (contracts/access.md, Timeouts).
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	idleTimeout       = 60 * time.Second
	// writeDeadline applies to every endpoint except /events, which sets its
	// own per-write deadlines.
	writeDeadline = 30 * time.Second
	// serveShutdownGrace is how long Serve waits for Shutdown after its context ends.
	serveShutdownGrace = 5 * time.Second
)

// route is one row of contracts/http-api.md.
type route struct {
	pattern string
	handler http.HandlerFunc
}

// Server is the local API server.
//
// @created-by T006
type Server struct {
	deps  Deps
	extra []extraRoute

	token  string
	port   int
	logger *slog.Logger
	now    func() time.Time
	// loc is the time zone of the budget days; nil means time.Local.
	//
	// @created-by T038
	loc *time.Location

	// newTicker makes the keep-alive ticker of an event stream. It returns the
	// tick channel and a stop function. Tests replace it with a fake.
	//
	// @created-by T024
	newTicker func(d time.Duration) (<-chan time.Time, func())
	// teamOnly is true in team-only mode (spec 034 R8). The write endpoints refuse with 403
	// team_only. The read endpoints hide every item while the allowlist state is not ok (FR-025).
	//
	// @created-by T027
	teamOnly bool
	// readTimeout and readHeaderTimeout are the server timeouts; tests shorten them.
	//
	// @created-by T024
	readTimeout       time.Duration
	readHeaderTimeout time.Duration

	handler    http.Handler
	srv        *http.Server
	baseCtx    context.Context
	cancelBase context.CancelFunc
}

// New builds a server with all routes of contracts/http-api.md.
//
// @created-by T006
// @modified-by T013
// @spec FR-024
func New(deps Deps, opts ...Option) *Server {
	s := &Server{
		deps:              deps,
		readTimeout:       readTimeout,
		readHeaderTimeout: readHeaderTimeout,
		newTicker: func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		},
	}
	for _, o := range opts {
		o(s)
	}
	s.baseCtx, s.cancelBase = context.WithCancel(context.Background())

	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.Handle(r.pattern, r.handler)
	}
	for _, e := range s.extra {
		mux.Handle(e.pattern, e.handler)
	}
	// Catch-all: runs for unknown paths and for known paths with a wrong method.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if allow := allowedMethods(mux, r); len(allow) > 0 {
			w.Header().Set("Allow", joinMethods(allow))
			writeError(w, apiproto.CodeMethodNotAllowed)
			return
		}
		writeError(w, apiproto.CodeNotFound)
	})

	// Order: write deadline, request log and checks, panic recovery, routes. The
	// recovery sits inside the log so that a panic is logged as a 500.
	check := newMiddleware(middlewareConfig{Token: s.token, Port: s.port, Logger: s.logger, Now: s.now})
	s.handler = withWriteDeadline(check(recoverPanic(mux)))
	s.srv = &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: s.readHeaderTimeout,
		ReadTimeout:       s.readTimeout,
		IdleTimeout:       idleTimeout,
		BaseContext:       func(net.Listener) context.Context { return s.baseCtx },
	}
	return s
}

// routes lists every endpoint.
//
// @modified-by T041
// @modified-by T056
// @modified-by T029
// @modified-by T006
// @modified-by T011
// @modified-by T014
// @modified-by T024
// @modified-by T032
// @modified-by T040
// @modified-by T003
// @modified-by T013
func (s *Server) routes() []route {
	table := []route{
		{"GET /status", s.handleStatus},
		{"GET /search", s.handleSearch},
		{"GET /cards", s.handleCards},
		{"GET /cards/{id}", s.handleCard},
		{"GET /graph", s.handleGraph},
		{"GET /sources", s.handleSources},
		{"GET /projects", s.handleProjects},
		{"GET /queue", s.handleQueue},
		{"GET /costs", s.handleCosts},
		{"GET /settings", s.handleGetSettings},
		{"PATCH /settings", s.handlePatchSettings},
		{"POST /doctor/probe", s.handleDoctorProbe},
		{"POST /sync", s.handleSync},
		{"POST /sync/pause", s.handlePause},
		{"POST /sync/resume", s.handleResume},
		{"POST /exchange", s.handleExchange},
		{"POST /shutdown", s.handleShutdown},
		{"POST /outcomes", s.handleOutcomes},
		{"POST /notes", s.handleNotes},
		{"POST /feedback", s.handleFeedback},
		{"POST /usage", s.handleUsage},
		{"POST /links/reject", s.handleRejectLink},
		{"POST /mcp/failures", s.handleMCPFailures},
		{"GET /quality", s.handleQuality},
		{"POST /quality/rebuild", s.handleQualityRebuild},
	}
	return append(table, route{"GET /events", s.handleEvents})
}

// CoreRoutes returns the method and pattern of every core route. The server registers its
// routes from the same table, so the list cannot drift from the real mux. The module host
// uses it to reject a module route that repeats a core route.
//
// @created-by T021
// @spec FR-018
func CoreRoutes() []Route {
	// The handlers are method values of a server with no state; nothing calls them here.
	table := (&Server{}).routes()
	out := make([]Route, 0, len(table))
	for _, r := range table {
		method, pattern, found := strings.Cut(r.pattern, " ")
		if !found {
			method, pattern = "", r.pattern
		}
		out = append(out, Route{Method: method, Pattern: pattern})
	}
	return out
}

// Handler returns the HTTP handler of the server.
//
// @created-by T006
func (s *Server) Handler() http.Handler { return s.handler }

// Serve serves on ln until ctx ends, then shuts down. It returns nil after a
// clean stop.
//
// @created-by T006
// @spec FR-008
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	errc := make(chan error, 1)
	go func() { errc <- s.srv.Serve(ln) }()

	select {
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), serveShutdownGrace)
		defer cancel()
		err := s.Shutdown(sctx)
		if serr := <-errc; serr != nil && !errors.Is(serr, http.ErrServerClosed) && err == nil {
			err = serr
		}
		return err
	}
}

// Shutdown stops the server. It first cancels the base context so that
// long-lived handlers (event streams) return, then waits for the rest
// (research R13). When ctx ends first, it closes the open connections.
//
// @created-by T006
// @spec FR-008
func (s *Server) Shutdown(ctx context.Context) error {
	s.cancelBase()
	err := s.srv.Shutdown(ctx)
	if err != nil {
		_ = s.srv.Close()
	}
	return err
}

// allowedMethods returns the methods that route r's path in mux to a real
// route (not the catch-all).
func allowedMethods(mux *http.ServeMux, r *http.Request) []string {
	var allow []string
	for _, m := range []string{
		http.MethodGet, http.MethodHead, http.MethodPost,
		http.MethodPut, http.MethodPatch, http.MethodDelete,
	} {
		probe := r.Clone(r.Context())
		probe.Method = m
		if _, pattern := mux.Handler(probe); pattern != "" && pattern != "/" {
			allow = append(allow, m)
		}
	}
	return allow
}

// joinMethods joins methods for the Allow header.
func joinMethods(methods []string) string {
	out := ""
	for i, m := range methods {
		if i > 0 {
			out += ", "
		}
		out += m
	}
	return out
}

// recoverPanic turns a handler panic into a 500 answer with a fixed message.
// The panic value is never written to the client.
func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler { //nolint:errorlint // sentinel panic value, not an error chain
					panic(v)
				}
				writeError(w, apiproto.CodeInternal)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// withWriteDeadline sets a 30 s write deadline on every endpoint except /events.
func withWriteDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/events" {
			// ErrNotSupported (for example in tests) is fine: no deadline then.
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(writeDeadline))
		}
		next.ServeHTTP(w, r)
	})
}

// Option changes the server at construction.
//
// @created-by T005
type Option func(*Server)

// withExtraRoute registers an extra route behind the same middleware as the real
// routes. It is a test seam: tests use it to add a handler that panics, because
// the real handlers cannot be made to panic. Production code does not call it.
//
// @created-by T005
func withExtraRoute(pattern string, h http.Handler) Option {
	return func(s *Server) {
		s.extra = append(s.extra, extraRoute{pattern: pattern, handler: h})
	}
}

// Route is an extra route of the server, for example the route of a module. The Method may be
// empty; the Pattern is a Go 1.22 mux pattern without the method.
//
// @created-by T020
type Route struct {
	Method, Pattern string
	Handler         http.Handler
}

// WithRoutes registers extra routes in the same mux as the core routes, behind the same
// middleware chain (host and origin check, token, body limit, write deadline, panic recovery).
//
// The caller has checked that no route repeats a core route. The mux panics on a repeated
// pattern, which is a build bug and not a runtime case.
//
// @created-by T020
// @spec FR-008
func WithRoutes(routes []Route) Option {
	return func(s *Server) {
		for _, r := range routes {
			pattern := r.Pattern
			if r.Method != "" {
				pattern = r.Method + " " + r.Pattern
			}
			s.extra = append(s.extra, extraRoute{pattern: pattern, handler: r.Handler})
		}
	}
}

// withTicker replaces the keep-alive ticker of event streams. It is a test seam.
//
// @created-by T024
func withTicker(f func(d time.Duration) (<-chan time.Time, func())) Option {
	return func(s *Server) { s.newTicker = f }
}

// withTimeouts shortens the server read timeouts. It is a test seam: a test
// checks that /events outlives the read timeout without waiting 10 s.
//
// @created-by T024
func withTimeouts(readHeader, read time.Duration) Option {
	return func(s *Server) {
		s.readHeaderTimeout = readHeader
		s.readTimeout = read
	}
}

// extraRoute is one route added by withExtraRoute.
type extraRoute struct {
	pattern string
	handler http.Handler
}

// WithToken sets the bearer token every request must send. Without a token
// (or with an empty one) the server rejects every request with 401.
//
// @created-by T013
// @spec FR-004
func WithToken(token string) Option {
	return func(s *Server) { s.token = token }
}

// WithPort sets the listener port. The Host header of a request must name it.
//
// @created-by T013
// @spec FR-007
func WithPort(port int) Option {
	return func(s *Server) { s.port = port }
}

// WithLogger sets the logger of the request log. Without it the log is discarded.
//
// @created-by T013
// @spec FR-006
func WithLogger(l *slog.Logger) Option {
	return func(s *Server) { s.logger = l }
}

// WithClock sets the clock of the warn throttle. Without it the server uses time.Now.
//
// @created-by T013
func WithClock(now func() time.Time) Option {
	return func(s *Server) { s.now = now }
}

// WithLocation sets the time zone of the budget days that /costs reports. Without
// it the server uses time.Local, as the carder does.
//
// @created-by T038
// @spec FR-018
func WithLocation(loc *time.Location) Option {
	return func(s *Server) { s.loc = loc }
}

// WithTeamOnly sets the team-only mode (spec 034 R8, FR-021). In this mode POST /notes,
// POST /outcomes and POST /exchange return 403 team_only and store nothing.
// The handlers check the value before they read the body.
//
// @created-by T027
// @modified-by T031
// @spec FR-021
func WithTeamOnly(on bool) Option {
	return func(s *Server) { s.teamOnly = on }
}
