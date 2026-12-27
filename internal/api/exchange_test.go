package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// fakeExchange is an ExchangeRunner with a fixed answer. It counts the calls.
type fakeExchange struct {
	mu     sync.Mutex
	result apiproto.ExchangeResult
	err    error
	calls  int
}

func (f *fakeExchange) Exchange(context.Context) (apiproto.ExchangeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++

	return f.result, f.err
}

func (f *fakeExchange) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.calls
}

// exchangeResultFixture is the answer of the contract example.
func exchangeResultFixture() apiproto.ExchangeResult {
	return apiproto.ExchangeResult{
		Export:     apiproto.ExchangeExport{Written: 3, Updated: 1, Removed: 0, Tombstones: 1},
		Import:     apiproto.ExchangeImport{Imported: 50, Updated: 2, Deleted: 1, Unchanged: 940, Skipped: 4, Failed: 1},
		DurationMS: 1800,
		Warnings: []apiproto.ExchangeWarning{{
			Folder: "cloudpc--01J000000000000000000000C9", Path: "cards/acme-b2c/01J000000000000000000000CA.md",
			Kind: "partial", Message: "partial file, will retry",
		}},
	}
}

// postExchange sends POST /exchange through the full handler. An empty auth sends no token.
func postExchange(t *testing.T, deps Deps, auth string) *httptest.ResponseRecorder {
	t.Helper()
	h := New(deps, testOptions()...).Handler()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/exchange", http.NoBody)
	req.Host = testHost()
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

// @created-by T053
// @spec FR-020
func TestExchangeRunsAndAnswersContractBody(t *testing.T) {
	fake := &fakeExchange{result: exchangeResultFixture()}

	rec := postExchange(t, Deps{Exchange: fake}, mwToken(1))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
		t.Errorf("Content-Type = %q, want %q", ct, jsonContentType)
	}
	if fake.callCount() != 1 {
		t.Fatalf("runner calls = %d, want 1", fake.callCount())
	}
	const want = `{"export":{"written":3,"updated":1,"removed":0,"tombstones":1,"filtered":0},` +
		`"import":{"imported":50,"updated":2,"deleted":1,"unchanged":940,"skipped":4,"failed":1},` +
		`"duration_ms":1800,` +
		`"warnings":[{"folder":"cloudpc--01J000000000000000000000C9","path":"cards/acme-b2c/01J000000000000000000000CA.md",` +
		`"kind":"partial","message":"partial file, will retry"}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("body =\n%s\nwant\n%s", got, want)
	}
}

// @created-by T053
// @spec FR-020
func TestExchangeOffIs409ExchangeOff(t *testing.T) {
	rec := postExchange(t, Deps{Exchange: &fakeExchange{err: ErrExchangeOff}}, mwToken(1))

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body %q)", rec.Code, rec.Body.String())
	}
	e := decodeError(t, rec)
	if e.Code != "exchange_off" || e.Message == "" {
		t.Fatalf("error = %+v, want code exchange_off with a message", e)
	}
}

// @created-by T053
// @spec FR-020
func TestExchangeBusyIs409Busy(t *testing.T) {
	rec := postExchange(t, Deps{Exchange: &fakeExchange{err: ErrExchangeBusy}}, mwToken(1))

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body %q)", rec.Code, rec.Body.String())
	}
	e := decodeError(t, rec)
	if e.Code != "busy" || e.Message == "" {
		t.Fatalf("error = %+v, want code busy with a message", e)
	}
}

// @created-by T053
// @spec FR-020
func TestExchangeRunFailureIs500WithoutLeak(t *testing.T) {
	fake := &fakeExchange{err: errors.New("open /secret/sync/dir: denied")}

	rec := postExchange(t, Deps{Exchange: fake}, mwToken(1))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body %q)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("body leaks the run error: %q", rec.Body.String())
	}
}

// @created-by T053
// @spec FR-020
func TestExchangeWithoutRunnerIs503(t *testing.T) {
	rec := postExchange(t, Deps{}, mwToken(1))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %q)", rec.Code, rec.Body.String())
	}
	if e := decodeError(t, rec); e.Code != apiproto.CodeUnavailable {
		t.Fatalf("error code = %q, want unavailable", e.Code)
	}
}

// @created-by T053
// @spec FR-020
func TestExchangeNeedsToken(t *testing.T) {
	fake := &fakeExchange{result: exchangeResultFixture()}

	for name, auth := range map[string]string{"no token": "", "wrong token": "wrong-token"} {
		t.Run(name, func(t *testing.T) {
			rec := postExchange(t, Deps{Exchange: fake}, auth)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body %q)", rec.Code, rec.Body.String())
			}
		})
	}
	if fake.callCount() != 0 {
		t.Errorf("runner calls = %d, want 0 without a valid token", fake.callCount())
	}
}

// exchangeOf returns the raw exchange object of a GET /status answer.
func exchangeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	var body struct {
		Exchange json.RawMessage `json:"exchange"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	return string(body.Exchange)
}

// @created-by T053
// @spec FR-017
func TestStatusCarriesExchangeObject(t *testing.T) {
	at := apiproto.Time{Time: time.Date(2026, 11, 13, 10, 15, 0, 0, time.UTC)}
	st := goldenStatus()
	st.Exchange = &apiproto.ExchangeStatus{
		Enabled:  true,
		Instance: &apiproto.ExchangeInstance{ID: "01J000000000000000000000C1", Name: "home-pc"},
		LastRun: &apiproto.ExchangeLastRun{
			FinishedAt: at, Status: "partial", Trigger: "timer",
			Export: apiproto.ExchangeExport{Written: 3, Updated: 1, Tombstones: 1},
			Import: apiproto.ExchangeImport{Imported: 50, Updated: 2, Deleted: 1, Unchanged: 940, Skipped: 4, Failed: 1},
		},
		Warnings: []apiproto.ExchangeWarning{{
			Folder: "cloudpc--01J000000000000000000000C9", Path: "cards/acme-b2c/01J000000000000000000000CA.md",
			Kind: "partial", Message: "partial file, will retry", RaisedAt: &at,
		}},
	}

	got := exchangeOf(t, getStatus(t, fakeStatus{status: st}))

	const want = `{"enabled":true,"instance":{"id":"01J000000000000000000000C1","name":"home-pc"},` +
		`"last_run":{"finished_at":"2026-11-13T10:15:00Z","status":"partial","trigger":"timer",` +
		`"export":{"written":3,"updated":1,"removed":0,"tombstones":1,"filtered":0},` +
		`"import":{"imported":50,"updated":2,"deleted":1,"unchanged":940,"skipped":4,"failed":1}},` +
		`"warnings":[{"folder":"cloudpc--01J000000000000000000000C9","path":"cards/acme-b2c/01J000000000000000000000CA.md",` +
		`"kind":"partial","message":"partial file, will retry","raised_at":"2026-11-13T10:15:00Z"}]}`
	if got != want {
		t.Fatalf("exchange =\n%s\nwant\n%s", got, want)
	}
}

// @created-by T053
// @spec FR-017
func TestStatusExchangeOffHasOnlyEnabled(t *testing.T) {
	st := goldenStatus()
	st.Exchange = &apiproto.ExchangeStatus{}

	if got := exchangeOf(t, getStatus(t, fakeStatus{status: st})); got != `{"enabled":false}` {
		t.Fatalf("exchange = %s, want {\"enabled\":false}", got)
	}
}
