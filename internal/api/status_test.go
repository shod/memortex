package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// update rewrites the golden files of the package instead of comparing them.
// Run: go test ./internal/api/ -update
var update = flag.Bool("update", false, "rewrite the golden files")

// fakeStatus is a StatusSource that returns a fixed answer or error.
type fakeStatus struct {
	status apiproto.Status
	err    error
}

func (f fakeStatus) Status(context.Context) (apiproto.Status, error) { return f.status, f.err }

// goldenStatus is the Status of testdata/status.golden.json. StartedAt is not
// in UTC on purpose: the JSON must still carry the UTC time with "Z".
func goldenStatus() apiproto.Status {
	zone := time.FixedZone("plus2", 2*60*60)
	resume := apiproto.Time{Time: time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)}
	lastSync := apiproto.Time{Time: time.Date(2026, 1, 2, 2, 30, 0, 0, time.UTC)}
	return apiproto.Status{
		State:      "running",
		Version:    "0.7.0",
		StartedAt:  apiproto.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, zone)},
		PID:        4242,
		CardsTotal: 128,
		Queue:      apiproto.StatusQueue{Pending: 5, Processing: 1, Failed: 2},
		Carder: apiproto.CarderStatus{
			State:      apiproto.CarderPausedBudget,
			ResumeAt:   &resume,
			TodayCards: 40,
			TodayUSD:   0.25,
		},
		API:        apiproto.APIStatus{State: apiproto.APIOn, Addr: "127.0.0.1:47821"},
		LastSyncAt: &lastSync,
		Warnings: []apiproto.WarningDTO{{
			Source:   "claude-code",
			Kind:     "parse_errors",
			Message:  "3 records could not be parsed",
			RaisedAt: apiproto.Time{Time: time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)},
		}},
	}
}

// getStatus sends GET /status through the full server handler.
//
// All status tests go through this one helper. It passes the token and port
// options to New and sends the matching Host and Bearer token, so the request
// checks accept it.
func getStatus(t *testing.T, src StatusSource) *httptest.ResponseRecorder {
	t.Helper()
	h := New(Deps{Status: src}, testOptions()...).Handler()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/status", http.NoBody)
	req.Host = testHost()
	req.Header.Set("Authorization", "Bearer "+mwToken(1))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// compareStatusGolden compares got with testdata/<rel>, or rewrites the file with -update.
func compareStatusGolden(t *testing.T, rel string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", rel)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update to create it): %v", err)
	}
	want := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if string(got) != want {
		t.Fatalf("%s differs\n--- got ---\n%s\n--- want ---\n%s", rel, got, want)
	}
}

// @created-by T009
// @spec FR-010
func TestStatusReturnsGoldenJSON(t *testing.T) {
	rec := getStatus(t, fakeStatus{status: goldenStatus()})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
		t.Errorf("Content-Type = %q, want %q", ct, jsonContentType)
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, bytes.TrimSpace(rec.Body.Bytes()), "", "  "); err != nil {
		t.Fatalf("body is not JSON: %v (body %q)", err, rec.Body.String())
	}
	pretty.WriteByte('\n')
	compareStatusGolden(t, "status.golden.json", pretty.Bytes())
}

// @created-by T009
// @spec FR-010
func TestStatusSourceErrorIs503Unavailable(t *testing.T) {
	secret := "database file /secret/memortex.db is locked"
	rec := getStatus(t, fakeStatus{err: errors.New(secret)})

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	e := decodeError(t, rec)
	if e.Code != apiproto.CodeUnavailable || e.Message == "" {
		t.Fatalf("error = %+v, want code unavailable with a message", e)
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("body leaks the source error: %q", rec.Body.String())
	}
}

// @created-by T041
// @spec FR-031
func TestStatusScopeModeAndItemsOnTheWire(t *testing.T) {
	st := goldenStatus()
	st.Scope = &apiproto.ScopeStatus{
		BundleState: "none",
		Problems:    []apiproto.ScopeProblem{},
		Cards:       apiproto.ScopeCards{Personal: 0, Team: 7},
		Mode:        "team-only",
		Items:       apiproto.ScopeCards{Personal: 0, Team: 412},
	}
	rec := getStatus(t, fakeStatus{status: st})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	var body struct {
		Scope struct {
			Mode  string         `json:"mode"`
			Items map[string]int `json:"items"`
		} `json:"scope"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v (body %q)", err, rec.Body.String())
	}
	if body.Scope.Mode != "team-only" {
		t.Errorf("scope.mode = %q, want team-only", body.Scope.Mode)
	}
	if got, ok := body.Scope.Items["team"]; !ok || got != 412 {
		t.Errorf("scope.items.team = %d (present %v), want 412", got, ok)
	}
	if got, ok := body.Scope.Items["personal"]; !ok || got != 0 {
		t.Errorf("scope.items.personal = %d (present %v), want 0 and present", got, ok)
	}
}
