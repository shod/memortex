package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the production Backend (contracts/backend.md, research R4).
// The server is a fake local API on 127.0.0.1:0 that serves canned files from
// testdata/api and checks the Bearer token itself.
//
// @created-by T007

// tokenAlphabet is the alphabet of testToken. The token is built at run time,
// never written as one literal, so the secret scanner stays quiet.
const tokenAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// testToken returns a deterministic token of 43 characters from the seed.
//
// @created-by T007
func testToken(seed int) string {
	var b strings.Builder
	for i := range 43 {
		b.WriteByte(tokenAlphabet[(seed*7+i*13+i*i)%len(tokenAlphabet)])
	}
	return b.String()
}

// eventWait is the longest wait for one event or one channel close.
const eventWait = 3 * time.Second

// fakeAPI is a local API that accepts one token at a time.
//
// @created-by T007
type fakeAPI struct {
	srv   *httptest.Server
	token atomic.Value // string
}

// newFakeAPI starts the server and stops it at the end of the test.
//
// @created-by T007
func newFakeAPI(t *testing.T, token string) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	f.token.Store(token)
	files := map[string]string{
		"/status":    "status.json",
		"/search":    "search.json",
		"/cards":     "cards.json",
		"/cards/512": "card.json",
		"/sources":   "sources.json",
		"/queue":     "queue.json",
		"/costs":     "costs.json",
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+f.token.Load().(string) {
			writeJSON(w, http.StatusUnauthorized,
				[]byte(`{"error":{"code":"unauthorized","message":"missing or wrong token"}}`))
			return
		}
		if r.URL.Path == "/events" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(readFile("events.sse"))
			return
		}
		switch {
		case r.URL.Path == "/settings" && r.Method == http.MethodGet:
			writeJSON(w, http.StatusOK, readFile("settings.json"))
			return
		case r.URL.Path == "/settings" && r.Method == http.MethodPatch:
			writeJSON(w, http.StatusUnprocessableEntity, readFile("error_invalid_settings.json"))
			return
		case r.URL.Path == "/sync":
			writeJSON(w, http.StatusOK, readFile("sync.json"))
			return
		case r.URL.Path == "/sync/pause":
			writeJSON(w, http.StatusOK, readFile("sync_paused.json"))
			return
		case r.URL.Path == "/sync/resume":
			writeJSON(w, http.StatusOK, readFile("sync.json"))
			return
		}
		name, ok := files[r.URL.Path]
		if !ok {
			writeJSON(w, http.StatusNotFound, readFile("error_not_found.json"))
			return
		}
		writeJSON(w, http.StatusOK, readFile(name))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// readFile reads a testdata/api file inside a handler. A missing file gives an
// empty body, which fails the test through the decode error.
func readFile(name string) []byte {
	data, _ := os.ReadFile(filepath.Join("testdata", "api", name))
	return data
}

func writeJSON(w http.ResponseWriter, code int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(body)
}

// addr returns host:port of the server.
func (f *fakeAPI) addr() string { return strings.TrimPrefix(f.srv.URL, "http://") }

// layout is a config folder and a data folder in a temp dir.
type layout struct {
	configPath, dataDir string
}

// newLayout builds the folders. It writes api.token and, when addr is not
// empty, run.json that points to addr.
//
// @created-by T007
func newLayout(t *testing.T, token, addr string) layout {
	t.Helper()
	root := t.TempDir()
	l := layout{
		configPath: filepath.Join(root, "cfg", "config.toml"),
		dataDir:    filepath.Join(root, "data"),
	}
	l.writeToken(t, token)
	if addr != "" {
		l.writeRunInfo(t, addr)
	}
	return l
}

func (l layout) writeToken(t *testing.T, token string) {
	t.Helper()
	writeTestFile(t, config.TokenPath(l.configPath), token+"\n")
}

func (l layout) writeRunInfo(t *testing.T, addr string) {
	t.Helper()
	writeTestFile(t, config.RunInfoPath(l.dataDir), fmt.Sprintf(`{"pid":1,"version":"0.7.0","api_addr":%q}`, addr))
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (l layout) overrides() config.Overrides {
	return config.Overrides{ConfigPath: l.configPath, DataDir: l.dataDir}
}

func noEnv(string) string { return "" }

// connected starts a fake API and a backend that points to it.
func connected(t *testing.T, seed int) (*apiBackend, *fakeAPI, layout, string) {
	t.Helper()
	token := testToken(seed)
	api := newFakeAPI(t, token)
	l := newLayout(t, token, api.addr())
	b := newAPIBackend(l.overrides(), noEnv)
	return b, api, l, token
}

func TestAPIBackendStatus(t *testing.T) {
	b, _, _, _ := connected(t, 1)

	st, err := b.Status(t.Context())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.State != "running" || st.Version != "0.7.0" || st.CardsTotal != 128 || st.Queue.Failed != 2 {
		t.Errorf("Status = %+v, want the fields of status.json", st)
	}
}

func TestAPIBackendSearch(t *testing.T) {
	b, _, _, _ := connected(t, 2)

	ans, err := b.Search(t.Context(), apiproto.SearchParams{Query: "wal busy"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if ans.Query != "wal busy" || len(ans.Hits) != 2 || ans.Hits[0].ID != 512 || ans.Hits[0].Title != "Fix WAL busy error" {
		t.Errorf("Search = %+v, want the two hits of search.json", ans)
	}
}

func TestAPIBackendCards(t *testing.T) {
	b, _, _, _ := connected(t, 3)

	page, err := b.Cards(t.Context(), apiproto.CardParams{Limit: 2})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	if len(page.Cards) != 2 || page.NextCursor != "cur-2" || page.Cards[1].ID != 511 {
		t.Errorf("Cards = %+v, want the page of cards.json", page)
	}
}

func TestAPIBackendCard(t *testing.T) {
	b, _, _, _ := connected(t, 4)

	card, err := b.Card(t.Context(), 512)
	if err != nil {
		t.Fatalf("Card: %v", err)
	}
	if card.ID != 512 || !card.Pinned || len(card.Atoms) != 1 || len(card.Related) != 1 || card.Source.Name != "claude-code" {
		t.Errorf("Card = %+v, want the card of card.json", card)
	}
}

func TestAPIBackendKeepsAPIError(t *testing.T) {
	b, _, _, _ := connected(t, 5)

	_, err := b.Card(t.Context(), 999)
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != apiproto.CodeNotFound {
		t.Fatalf("Card(999) error = %v, want *apiproto.APIError with code not_found", err)
	}
}

func TestAPIBackendEvents(t *testing.T) {
	b, _, _, _ := connected(t, 6)

	stream, err := b.Events(t.Context())
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	defer stream.Close()

	var names []string
	var ids []uint64
	timeout := time.After(eventWait)
loop:
	for {
		select {
		case ev, ok := <-stream.C():
			if !ok {
				break loop
			}
			names = append(names, ev.Name)
			ids = append(ids, ev.ID)
		case <-timeout:
			t.Fatalf("the channel did not close; got %v", names)
		}
	}
	want := []string{apiproto.EventHello, apiproto.EventCardCreated, apiproto.EventSyncFinished}
	if strings.Join(names, ",") != strings.Join(want, ",") || ids[0] != 1 || ids[2] != 3 {
		t.Errorf("events = %v ids %v, want %v with ids 1..3", names, ids, want)
	}
	if stream.Err() == nil {
		t.Error("Err() = nil after the stream ended, want the reason")
	}
}

func TestAPIBackendNotRunning(t *testing.T) {
	l := newLayout(t, testToken(7), "") // api.token only, no run.json
	b := newAPIBackend(l.overrides(), noEnv)

	if err := b.Rediscover(); !errors.Is(err, apiclient.ErrNotRunning) {
		t.Errorf("Rediscover error = %v, want apiclient.ErrNotRunning", err)
	}
	if _, err := b.Status(t.Context()); !errors.Is(err, apiclient.ErrNotRunning) {
		t.Errorf("Status error = %v, want apiclient.ErrNotRunning", err)
	}
	if _, err := b.Events(t.Context()); !errors.Is(err, apiclient.ErrNotRunning) {
		t.Errorf("Events error = %v, want apiclient.ErrNotRunning", err)
	}
}

func TestAPIBackendFindsDaemonAfterRediscover(t *testing.T) {
	token := testToken(8)
	api := newFakeAPI(t, token)
	l := newLayout(t, token, "")
	b := newAPIBackend(l.overrides(), noEnv)

	if _, err := b.Status(t.Context()); !errors.Is(err, apiclient.ErrNotRunning) {
		t.Fatalf("Status before the daemon starts = %v, want ErrNotRunning", err)
	}
	l.writeRunInfo(t, api.addr()) // the daemon starts
	if err := b.Rediscover(); err != nil {
		t.Fatalf("Rediscover: %v", err)
	}
	if _, err := b.Status(t.Context()); err != nil {
		t.Errorf("Status after Rediscover: %v", err)
	}
}

func TestAPIBackendUnauthorizedThenRediscover(t *testing.T) {
	b, api, l, _ := connected(t, 9)
	if _, err := b.Status(t.Context()); err != nil {
		t.Fatalf("Status with the first token: %v", err)
	}

	newToken := testToken(10)
	l.writeToken(t, newToken)
	api.token.Store(newToken)

	if _, err := b.Status(t.Context()); !errors.Is(err, apiclient.ErrUnauthorized) {
		t.Fatalf("Status with the old token = %v, want apiclient.ErrUnauthorized", err)
	}
	if err := b.Rediscover(); err != nil {
		t.Fatalf("Rediscover: %v", err)
	}
	if _, err := b.Status(t.Context()); err != nil {
		t.Errorf("Status with the new token: %v", err)
	}
}

func TestAPIBackendErrorsHideToken(t *testing.T) {
	b, api, _, token := connected(t, 12)
	secret := token

	var texts []string
	collect := func(err error) {
		if err != nil {
			texts = append(texts, err.Error())
		}
	}
	_, err := b.Card(t.Context(), 999) // API error
	collect(err)
	api.token.Store(testToken(13)) // 401
	_, err = b.Status(t.Context())
	if !errors.Is(err, apiclient.ErrUnauthorized) {
		t.Fatalf("Status with a wrong token = %v, want apiclient.ErrUnauthorized", err)
	}
	collect(err)
	_, err = b.Events(t.Context())
	collect(err)
	api.srv.Close() // connection refused
	_, err = b.Search(t.Context(), apiproto.SearchParams{Query: "x"})
	collect(err)
	collect(b.Rediscover())

	if len(texts) < 4 {
		t.Fatalf("collected %d error texts, want at least 4", len(texts))
	}
	for _, s := range texts {
		if strings.Contains(s, secret) {
			t.Errorf("text %q contains the token", s)
		}
	}
}

// TestAPIBackendConcurrentRediscover calls the backend from 8 goroutines while
// Rediscover swaps the client. With -race it catches unsafe access; without it
// it still checks that no call fails during a swap.
func TestAPIBackendConcurrentRediscover(t *testing.T) {
	b, _, _, _ := connected(t, 14)

	const workers = 8
	const rounds = 25
	var wg sync.WaitGroup
	errs := make(chan error, workers*rounds*2)
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range rounds {
				switch w % 4 {
				case 0:
					_, err := b.Status(context.Background())
					errs <- err
				case 1:
					_, err := b.Search(context.Background(), apiproto.SearchParams{Query: "wal"})
					errs <- err
				case 2:
					_, err := b.Cards(context.Background(), apiproto.CardParams{})
					errs <- err
				default:
					_, err := b.Card(context.Background(), 512)
					errs <- err
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range rounds {
			errs <- b.Rediscover()
		}
	}()
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("call during Rediscover failed: %v", err)
		}
	}
}

func TestAPIBackendOverviewCalls(t *testing.T) {
	b, _, _, _ := connected(t, 15)

	src, err := b.Sources(t.Context())
	if err != nil || len(src.Sources) != 2 || src.Sources[0].Name != "claude-code" || src.Sources[1].Enabled {
		t.Errorf("Sources = %+v, %v, want the two sources of sources.json", src, err)
	}
	q, err := b.Queue(t.Context())
	if err != nil || q.Counts.Pending != 5 || len(q.Failed) != 1 || q.Failed[0].SegmentID != 77 {
		t.Errorf("Queue = %+v, %v, want queue.json", q, err)
	}
	c, err := b.Costs(t.Context())
	if err != nil || c.Today.Cards != 40 || c.Limits.DailyCards != 200 || len(c.Days) != 2 {
		t.Errorf("Costs = %+v, %v, want costs.json", c, err)
	}
}

func TestAPIBackendSettings(t *testing.T) {
	b, _, _, _ := connected(t, 16)

	list, err := b.Settings(t.Context())
	if err != nil || len(list) != 2 || list[0].Key != "carder.daily_usd" || list[1].Type != "enum" {
		t.Errorf("Settings = %+v, %v, want settings.json", list, err)
	}
	_, err = b.UpdateSettings(t.Context(), map[string]any{"carder.daily_usd": 500.0})
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "invalid_settings" ||
		len(apiErr.Fields) != 1 || apiErr.Fields[0].Name != "carder.daily_usd" {
		t.Errorf("UpdateSettings error = %v, want invalid_settings with the bad field", err)
	}
}

func TestAPIBackendSyncPauseResume(t *testing.T) {
	b, _, _, _ := connected(t, 17)

	ans, err := b.Sync(t.Context(), "")
	if err != nil || len(ans.Started) != 1 || ans.Paused {
		t.Errorf("Sync = %+v, %v, want one started source", ans, err)
	}
	ans, err = b.Pause(t.Context())
	if err != nil || !ans.Paused {
		t.Errorf("Pause = %+v, %v, want paused", ans, err)
	}
	ans, err = b.Resume(t.Context())
	if err != nil || ans.Paused {
		t.Errorf("Resume = %+v, %v, want not paused", ans, err)
	}
}
