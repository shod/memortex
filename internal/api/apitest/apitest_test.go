package apitest

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// get sends an authorized GET to the server and returns the status code.
func get(t *testing.T, s *Server, token, path string, out any) (int, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+s.Addr+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
	}
	return resp.StatusCode, nil
}

// TestStartServesSeededSearch checks that the server finds perf cards with its
// token, refuses another token and stops on Close.
//
// @created-by T040
func TestStartServesSeededSearch(t *testing.T) {
	s := Start(t, 200)

	var ans apiproto.SearchAnswer
	code, err := get(t, s, s.Token, "/search?q="+url.QueryEscape(storetest.PerfQueries()[0]), &ans)
	if err != nil || code != http.StatusOK {
		t.Fatalf("GET /search = %d, %v; want 200", code, err)
	}
	if len(ans.Hits) == 0 {
		t.Error("GET /search found no perf cards")
	}

	if code, err := get(t, s, s.Token+"x", "/status", nil); err != nil || code != http.StatusUnauthorized {
		t.Errorf("GET /status with a wrong token = %d, %v; want 401", code, err)
	}

	s.Close()
	s.Close() // a second call does nothing
	if _, err := get(t, s, s.Token, "/status", nil); err == nil {
		t.Error("GET /status after Close answered; want a connection error")
	}
}

// TestNewSeededServerReturnsAddrAndToken checks the short form.
//
// @created-by T040
func TestNewSeededServerReturnsAddrAndToken(t *testing.T) {
	addr, token := NewSeededServer(t, 0)
	if addr == "" || len(token) < 40 {
		t.Fatalf("NewSeededServer = %q, %d-char token", addr, len(token))
	}
}
