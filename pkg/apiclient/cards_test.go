package apiclient

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the Search, Cards, Card and Graph calls.
//
// The arch rules let apiclient depend on apiproto only, so these tests cannot
// import internal/api and run against the real handler. They use a small
// httptest server that checks the path and the query, and answers with JSON
// shaped like the real handler. The real end-to-end path is covered by the
// daemon tests.
//
// @created-by T019
// @spec FR-024

const (
	searchJSON = `{"query":"sqlite","hits":[{"id":7,"title":"Why SQLite","summary":"FTS5 choice",` +
		`"type":"decision","project":"brain","date":"2026-01-02T03:04:05Z",` +
		`"score":1.5,"bm25":-2.5,"age_days":3,"future_field":true}]}`
	cardsJSON = `{"cards":[{"id":9,"title":"A card","summary":"s","type":"note","project":"",` +
		`"date":"2026-01-02T03:04:05Z"}],"next_cursor":"abc123"}`
	cardJSON = `{"id":42,"title":"Full card","summary":"s","type":"note","project":"brain",` +
		`"date":"2026-01-02T03:04:05Z","atoms":[{"type":"fact","text":"t"}],"future_field":1}`
	graphJSON = `{"nodes":[{"id":"card:42","kind":"card","label":"Full card","type":"note"}],` +
		`"edges":[{"from":"card:42","to":"entity:1","kind":"mentions"}]}`
	notFoundJSON = `{"error":{"code":"not_found","message":"card not found"}}`
)

// cardsAPI is an httptest server that records the path, the query and the
// Authorization header of the last request. It answers one fixed status and body.
type cardsAPI struct {
	srv *httptest.Server

	mu    sync.Mutex
	path  string
	query url.Values
	auth  string
}

func newCardsAPI(t *testing.T, code int, body string) *cardsAPI {
	t.Helper()
	f := &cardsAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.path = r.URL.Path
		f.query = r.URL.Query()
		f.auth = r.Header.Get("Authorization")
		f.mu.Unlock()

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *cardsAPI) client(token string) *Client {
	return New(Endpoint{Addr: strings.TrimPrefix(f.srv.URL, "http://"), Token: token})
}

func (f *cardsAPI) last() (string, url.Values, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.path, f.query, f.auth
}

func TestSearchEncodesParamsAndDecodes(t *testing.T) {
	tok := testToken(11)
	api := newCardsAPI(t, http.StatusOK, searchJSON)

	got, err := api.client(tok).Search(t.Context(), apiproto.SearchParams{
		Query: "why SQLite & FTS5", Project: "brain", Type: "decision",
		From: "2026-01-01", To: "2026-01-31", Limit: 3,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	path, q, auth := api.last()
	if path != "/search" {
		t.Errorf("path = %q, want /search", path)
	}
	want := url.Values{
		"q": {"why SQLite & FTS5"}, "project": {"brain"}, "type": {"decision"},
		"from": {"2026-01-01"}, "to": {"2026-01-31"}, "limit": {"3"},
	}
	if !reflect.DeepEqual(q, want) {
		t.Errorf("query = %v, want %v", q, want)
	}
	if auth != "Bearer "+tok {
		t.Error("Authorization header is not the Bearer token")
	}
	if got.Query != "sqlite" || len(got.Hits) != 1 || got.Hits[0].ID != 7 || got.Hits[0].Score != 1.5 {
		t.Errorf("answer = %+v", got)
	}
}

func TestSearchOmitsEmptyParams(t *testing.T) {
	api := newCardsAPI(t, http.StatusOK, `{"query":"x","hits":[]}`)

	if _, err := api.client(testToken(12)).Search(t.Context(), apiproto.SearchParams{Query: "x"}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	_, q, _ := api.last()
	if want := (url.Values{"q": {"x"}}); !reflect.DeepEqual(q, want) {
		t.Errorf("query = %v, want %v", q, want)
	}
}

func TestCardsEncodesParamsAndDecodes(t *testing.T) {
	api := newCardsAPI(t, http.StatusOK, cardsJSON)

	got, err := api.client(testToken(13)).Cards(t.Context(), apiproto.CardParams{
		Project: "brain", Type: "note", From: "2026-01-01", To: "2026-01-31",
		Limit: 20, Cursor: "cur sor/+=",
	})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}

	path, q, _ := api.last()
	if path != "/cards" {
		t.Errorf("path = %q, want /cards", path)
	}
	want := url.Values{
		"project": {"brain"}, "type": {"note"}, "from": {"2026-01-01"}, "to": {"2026-01-31"},
		"limit": {"20"}, "cursor": {"cur sor/+="},
	}
	if !reflect.DeepEqual(q, want) {
		t.Errorf("query = %v, want %v", q, want)
	}
	if len(got.Cards) != 1 || got.Cards[0].ID != 9 || got.NextCursor != "abc123" {
		t.Errorf("answer = %+v", got)
	}
}

func TestCardsOmitsEmptyParams(t *testing.T) {
	api := newCardsAPI(t, http.StatusOK, `{"cards":[],"next_cursor":""}`)

	if _, err := api.client(testToken(14)).Cards(t.Context(), apiproto.CardParams{}); err != nil {
		t.Fatalf("Cards: %v", err)
	}
	if _, q, _ := api.last(); len(q) != 0 {
		t.Errorf("query = %v, want empty", q)
	}
}

func TestCardUsesIDInPath(t *testing.T) {
	api := newCardsAPI(t, http.StatusOK, cardJSON)

	got, err := api.client(testToken(15)).Card(t.Context(), 42)
	if err != nil {
		t.Fatalf("Card: %v", err)
	}
	if path, _, _ := api.last(); path != "/cards/42" {
		t.Errorf("path = %q, want /cards/42", path)
	}
	if got.ID != 42 || got.Title != "Full card" || len(got.Atoms) != 1 {
		t.Errorf("answer = %+v", got)
	}
}

func TestGraphSendsCardParam(t *testing.T) {
	api := newCardsAPI(t, http.StatusOK, graphJSON)

	got, err := api.client(testToken(16)).Graph(t.Context(), 42)
	if err != nil {
		t.Fatalf("Graph: %v", err)
	}
	path, q, _ := api.last()
	if path != "/graph" {
		t.Errorf("path = %q, want /graph", path)
	}
	if want := (url.Values{"card": {"42"}}); !reflect.DeepEqual(q, want) {
		t.Errorf("query = %v, want %v", q, want)
	}
	if len(got.Nodes) != 1 || len(got.Edges) != 1 || got.Edges[0].Kind != "mentions" {
		t.Errorf("answer = %+v", got)
	}
}

func TestNotFoundIsAPIError(t *testing.T) {
	api := newCardsAPI(t, http.StatusNotFound, notFoundJSON)
	c := api.client(testToken(17))

	calls := map[string]func() error{
		"Card": func() error {
			_, err := c.Card(t.Context(), 999)
			return err
		},
		"Graph": func() error {
			_, err := c.Graph(t.Context(), 999)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			err := call()
			var apiErr *apiproto.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want *apiproto.APIError", err)
			}
			if apiErr.Code != apiproto.CodeNotFound {
				t.Errorf("code = %q, want %q", apiErr.Code, apiproto.CodeNotFound)
			}
		})
	}
}
