package app

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/store/storetest"
)

// TestSettingsWriteWakesCarder sends PATCH /settings through the real handler
// and counts the wakes of the carder: a change of llm.* or budget.* wakes it, a
// change of another key or a rejected request does not.
//
// @spec 043-codex-cli-provider/FR-010
func TestSettingsWriteWakesCarder(t *testing.T) {
	st := storetest.New(t)
	wakes := 0
	srv := httptest.NewUnstartedServer(nil)
	addr, ok := srv.Listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T", srv.Listener.Addr())
	}
	srv.Config.Handler = api.New(api.Deps{Store: st, Settings: wakingSettings(st, func() { wakes++ })},
		api.WithToken("demo"), api.WithPort(addr.Port)).Handler()
	srv.Start()
	defer srv.Close()

	for _, tc := range []struct {
		body  string
		code  int
		wakes int
	}{
		{`{"llm.provider": "codex-cli"}`, http.StatusOK, 1},
		{`{"budget.daily_cards": 5}`, http.StatusOK, 1},
		{`{"contradict.max_pairs": 2}`, http.StatusOK, 0},
		{`{"llm.provider": "no-such-provider"}`, http.StatusUnprocessableEntity, 0},
		{`{"llm.model": "demo", "llm.timeout_s": 1}`, http.StatusUnprocessableEntity, 0},
	} {
		wakes = 0
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, srv.URL+"/settings", strings.NewReader(tc.body))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer demo")
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("PATCH %s: %v", tc.body, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.code || wakes != tc.wakes {
			t.Errorf("PATCH %s = %d with %d wakes, want %d with %d", tc.body, resp.StatusCode, wakes, tc.code, tc.wakes)
		}
	}
}
