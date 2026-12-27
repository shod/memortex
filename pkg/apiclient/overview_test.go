package apiclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the Sources, Queue and Costs calls.
//
// Like the cards tests, they use a hand-written httptest server (apiclient
// cannot import internal/api) that records the method, the path and the
// Authorization header and answers with JSON shaped like the real handler.
//
// @created-by T039
// @spec FR-016, FR-017, FR-018, FR-043

const (
	sourcesJSON = `{"sources":[{"id":1,"name":"claude-code","kind":"claude_code","enabled":true,` +
		`"interval_s":300,"last_sync":{"started_at":"2026-01-02T03:04:05Z",` +
		`"finished_at":"2026-01-02T03:04:09Z","status":"ok","items_new":2,"segments_new":5,` +
		`"cards_created":3,"parse_errors":1,"error":"boom"},` +
		`"warnings":[{"source":"claude-code","kind":"format","message":"new format",` +
		`"raised_at":"2026-01-02T03:04:06Z"}],"future_field":1},` +
		`{"id":2,"name":"other","kind":"claude_code","enabled":false,"interval_s":60,"warnings":[]}]}`
	queueJSON = `{"counts":{"open":1,"pending":2,"processing":3,"carded":4,"skipped":5,"failed":6},` +
		`"failed":[{"segment_id":9,"source":"claude-code","item_title":"Item","attempts":3,` +
		`"last_error":"llm down","updated_at":"2026-01-02T03:04:05Z"}]}`
	costsJSON = `{"today":{"day":"2026-01-02","usd":0.25,"cards":4},` +
		`"month":{"from_day":"2026-01-01","usd":1.5,"cards":20},` +
		`"limits":{"daily_usd":1,"daily_cards":50},` +
		`"days":[{"day":"2026-01-01","usd":1.25,"cards":16},{"day":"2026-01-02","usd":0.25,"cards":4}]}`
)

// overviewCall is one client call under test, reduced to its error.
type overviewCall struct {
	name string
	path string
	call func(c *Client) error
}

func overviewCalls() []overviewCall {
	return []overviewCall{
		{"Sources", "/sources", func(c *Client) error {
			_, err := c.Sources(context.Background())
			return err
		}},
		{"Queue", "/queue", func(c *Client) error {
			_, err := c.Queue(context.Background())
			return err
		}},
		{"Costs", "/costs", func(c *Client) error {
			_, err := c.Costs(context.Background())
			return err
		}},
	}
}

// overviewAPI is an httptest server that records the method, the path, the
// query and the Authorization header of the last request.
type overviewAPI struct {
	srv *httptest.Server

	mu     sync.Mutex
	method string
	path   string
	query  string
	auth   string
}

func newOverviewAPI(t *testing.T, code int, body string) *overviewAPI {
	t.Helper()
	f := &overviewAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.method, f.path, f.query = r.Method, r.URL.Path, r.URL.RawQuery
		f.auth = r.Header.Get("Authorization")
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *overviewAPI) client(token string) *Client {
	return New(Endpoint{Addr: strings.TrimPrefix(f.srv.URL, "http://"), Token: token})
}

// request returns "METHOD /path" and checks that the query is empty and the
// Bearer token is sent.
func (f *overviewAPI) request(t *testing.T, token string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.query != "" {
		t.Errorf("query = %q, want empty", f.query)
	}
	if f.auth != "Bearer "+token {
		t.Error("Authorization header is not the Bearer token")
	}
	return f.method + " " + f.path
}

func TestSourcesDecodes(t *testing.T) {
	tok := testToken(31)
	api := newOverviewAPI(t, http.StatusOK, sourcesJSON)

	got, err := api.client(tok).Sources(t.Context())
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if req := api.request(t, tok); req != "GET /sources" {
		t.Errorf("request = %q, want GET /sources", req)
	}
	if len(got.Sources) != 2 {
		t.Fatalf("sources = %d, want 2", len(got.Sources))
	}
	s := got.Sources[0]
	if s.Name != "claude-code" || s.Kind != "claude_code" || !s.Enabled || s.IntervalS != 300 {
		t.Errorf("source = %+v", s)
	}
	ls := s.LastSync
	if ls == nil || ls.Status != "ok" || ls.ItemsNew != 2 || ls.SegmentsNew != 5 ||
		ls.CardsCreated != 3 || ls.ParseErrors != 1 || ls.Error != "boom" ||
		ls.FinishedAt == nil || ls.StartedAt.Year() != 2026 {
		t.Errorf("last sync = %+v", ls)
	}
	if len(s.Warnings) != 1 || s.Warnings[0].Kind != "format" {
		t.Errorf("warnings = %+v", s.Warnings)
	}
	if got.Sources[1].LastSync != nil || got.Sources[1].Enabled {
		t.Errorf("second source = %+v, want disabled and no last sync", got.Sources[1])
	}
}

func TestQueueDecodes(t *testing.T) {
	tok := testToken(32)
	api := newOverviewAPI(t, http.StatusOK, queueJSON)

	got, err := api.client(tok).Queue(t.Context())
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if req := api.request(t, tok); req != "GET /queue" {
		t.Errorf("request = %q, want GET /queue", req)
	}
	want := apiproto.QueueCounts{Open: 1, Pending: 2, Processing: 3, Carded: 4, Skipped: 5, Failed: 6}
	if got.Counts != want {
		t.Errorf("counts = %+v, want %+v", got.Counts, want)
	}
	if len(got.Failed) != 1 {
		t.Fatalf("failed = %d, want 1", len(got.Failed))
	}
	f := got.Failed[0]
	if f.SegmentID != 9 || f.Source != "claude-code" || f.ItemTitle != "Item" ||
		f.Attempts != 3 || f.LastError != "llm down" {
		t.Errorf("failed segment = %+v", f)
	}
}

func TestCostsDecodes(t *testing.T) {
	tok := testToken(33)
	api := newOverviewAPI(t, http.StatusOK, costsJSON)

	got, err := api.client(tok).Costs(t.Context())
	if err != nil {
		t.Fatalf("Costs: %v", err)
	}
	if req := api.request(t, tok); req != "GET /costs" {
		t.Errorf("request = %q, want GET /costs", req)
	}
	if got.Today != (apiproto.CostDay{Day: "2026-01-02", USD: 0.25, Cards: 4}) {
		t.Errorf("today = %+v", got.Today)
	}
	if got.Month != (apiproto.CostMonth{FromDay: "2026-01-01", USD: 1.5, Cards: 20}) {
		t.Errorf("month = %+v", got.Month)
	}
	if got.Limits != (apiproto.CostLimits{DailyUSD: 1, DailyCards: 50}) {
		t.Errorf("limits = %+v", got.Limits)
	}
	if len(got.Days) != 2 || got.Days[0].Day != "2026-01-01" || got.Days[1].Cards != 4 {
		t.Errorf("days = %+v", got.Days)
	}
}

func TestOverviewUnauthorizedIsErrUnauthorized(t *testing.T) {
	api := newCardsAPI(t, http.StatusUnauthorized,
		`{"error":{"code":"unauthorized","message":"bad token"}}`)
	c := api.client(testToken(34))

	for _, tc := range overviewCalls() {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(c); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("error = %v, want ErrUnauthorized", err)
			}
		})
	}
}

func TestOverviewErrorBodyIsAPIError(t *testing.T) {
	api := newCardsAPI(t, http.StatusInternalServerError,
		`{"error":{"code":"internal","message":"database is busy"}}`)
	c := api.client(testToken(35))

	for _, tc := range overviewCalls() {
		t.Run(tc.name, func(t *testing.T) {
			var apiErr *apiproto.APIError
			err := tc.call(c)
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want *apiproto.APIError", err)
			}
			if apiErr.Code != apiproto.CodeInternal {
				t.Errorf("code = %q, want %q", apiErr.Code, apiproto.CodeInternal)
			}
		})
	}
}

func TestOverviewConnectionRefusedIsErrNotRunning(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := strings.TrimPrefix(srv.URL, "http://")
	srv.Close() // nothing listens on addr any more
	c := New(Endpoint{Addr: addr, Token: testToken(36)})

	for _, tc := range overviewCalls() {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(c); !errors.Is(err, ErrNotRunning) {
				t.Fatalf("error = %v, want ErrNotRunning", err)
			}
		})
	}
}
