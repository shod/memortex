// Package apitest starts a real local API server for tests of other packages
// (the panel, the tray). The server runs over a real store from storetest, so
// a client package can test against the real API without importing store.
package apitest

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// Version is the daemon version that the test server reports.
//
// @created-by T040
const Version = "v-test"

// Server is a running test API server. It stops when the test ends.
//
// @created-by T040
type Server struct {
	// Addr is the host:port of the server (the api_addr of run.json).
	Addr string
	// Token is the bearer token that the server accepts (the api.token text).
	Token string
	// Events is the hub that feeds GET /events.
	Events *api.Hub

	srv  *httptest.Server
	once sync.Once
}

// Close stops the server, like a stopped daemon. Later calls do nothing.
//
// @created-by T040
func (s *Server) Close() {
	s.once.Do(func() {
		s.srv.CloseClientConnections()
		s.srv.Close()
	})
}

// Start serves the real API on loopback over a fresh store with cards
// perf-fixture cards (storetest.SeedPerfCards; 0 means an empty store). Status
// always answers a running daemon; Sync, pause and resume change nothing.
//
// @created-by T040
func Start(t testing.TB, cards int) *Server {
	t.Helper()
	st := storetest.New(t)
	if cards > 0 {
		storetest.SeedPerfCards(t, st, cards)
	}
	token := newToken(t)
	hub := api.NewHub()
	// The server checks the Host header against its port, so listen first.
	srv := httptest.NewUnstartedServer(nil)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	srv.Config.Handler = api.New(api.Deps{
		Store: st, Status: runningStatus{}, Syncer: noSync{}, Pauser: noPause{},
		Events: hub, Version: Version,
	}, api.WithToken(token), api.WithPort(port)).Handler()
	srv.Start()
	s := &Server{Addr: srv.Listener.Addr().String(), Token: token, Events: hub, srv: srv}
	t.Cleanup(s.Close)
	return s
}

// NewSeededServer serves the real API over a store with n perf-fixture cards
// and returns its address and bearer token. The server stops when the test ends.
//
// @created-by T040
func NewSeededServer(t testing.TB, n int) (addr, token string) {
	t.Helper()
	s := Start(t, n)
	return s.Addr, s.Token
}

// PerfQueries returns the control queries of the perf fixture
// (storetest.PerfQueries), so a client package needs no store import.
//
// @created-by T040
func PerfQueries() []string { return storetest.PerfQueries() }

// newToken returns a random token in the format of the daemon token.
func newToken(t testing.TB) string {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("apitest: token: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// runningStatus is a StatusSource that always answers a running daemon.
type runningStatus struct{}

func (runningStatus) Status(context.Context) (apiproto.Status, error) {
	return apiproto.Status{State: "running"}, nil
}

// noSync and noPause are the control seams of the server; they change nothing.
type noSync struct{}

func (noSync) Sync(context.Context, string) (started, busy, off []string, err error) {
	return nil, nil, nil, nil
}

type noPause struct{}

func (noPause) Paused() bool                          { return false }
func (noPause) SetPaused(context.Context, bool) error { return nil }
