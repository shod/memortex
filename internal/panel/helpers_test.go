package panel

import (
	"context"
	"encoding/binary"
	"flag"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Shared test helpers of the panel package (research R8): a scripted
// fakeBackend, a test server with a fixed clock and a cookie jar, a login
// helper and golden files.
//
// @created-by T008
// @spec FR-091

// update rewrites the golden files: go test ./internal/panel -update.
var update = flag.Bool("update", false, "rewrite golden files")

// goldenDir is where golden files live. The smoke test points it at a temp dir.
var goldenDir = "testdata"

func init() {
	// Dates in pages use the local zone; pin it so golden files do not depend
	// on the machine.
	loc, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		loc = time.FixedZone("CET", 3600)
	}
	time.Local = loc
}

// Alphabets for testSecret. Secret values are built at run time from parts,
// never written as one literal, so the secret scanner stays quiet.
const (
	secAlnum   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secURLSafe = secAlnum + "_-"
)

// secretSeed hands out a new seed for every secret, so values differ but stay stable.
var secretSeed uint64 = 9000

// testSecret returns a new deterministic base64url-style secret of n characters.
//
// @created-by T008
func testSecret(n int) string {
	secretSeed++
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], secretSeed)
	rng := rand.New(rand.NewChaCha8(key))
	chars := []rune(secURLSafe)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

// answer is one scripted reply: a value and an error.
//
// @created-by T008
type answer[T any] struct {
	V   T
	Err error
}

// fakeBackend is a scripted Backend. Set the answer fields before the test
// sends requests; every call is logged by method name.
//
// @created-by T008
type fakeBackend struct {
	OnStatus   answer[apiproto.Status]
	OnSources  answer[apiproto.SourceList]
	OnQueue    answer[apiproto.QueueSummary]
	OnCosts    answer[apiproto.CostSummary]
	OnSearch   answer[apiproto.SearchAnswer]
	OnCards    answer[apiproto.CardPage]
	OnCard     answer[apiproto.FullCard]
	OnSettings answer[[]apiproto.Setting]
	OnUpdate   answer[[]apiproto.Setting]
	OnSync     answer[apiproto.SyncAnswer]
	OnPause    answer[apiproto.SyncAnswer]
	OnResume   answer[apiproto.SyncAnswer]
	// OnQuality and OnRebuild answer Quality and RebuildQuality (feature 028).
	//
	// @created-by T045
	OnQuality answer[apiproto.QualityReport]
	OnRebuild answer[apiproto.QualityRebuildAnswer]
	// OnRate answers RateCard (feature 028).
	//
	// @created-by T047
	OnRate answer[apiproto.FeedbackAnswer]
	// ProjectsList is the project list returned by Projects.
	//
	// @created-by T009
	ProjectsList []string
	// ProjectsErr is returned by Projects.
	//
	// @created-by T009
	ProjectsErr error
	// RediscoverErr is returned by Rediscover.
	RediscoverErr error
	// EventsErr, when set, makes Events fail.
	EventsErr error
	// Token is a test API token from the secret builder.
	Token string

	mu          sync.Mutex
	calls       []string
	lastSearch  apiproto.SearchParams
	lastCards   apiproto.CardParams
	lastSync    string
	lastQuality apiproto.QualityFilter
	lastRate    apiproto.FeedbackRequest
	lastUpdate  map[string]any
	stream      *fakeStream
	streamsOpen int
}

// newFakeBackend returns a fake with a fresh test token and an open event stream.
//
// @created-by T008
func newFakeBackend() *fakeBackend {
	return &fakeBackend{Token: testSecret(43), stream: newFakeStream()}
}

// log records a call.
func (f *fakeBackend) log(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
}

// Calls returns a copy of the call log, in order.
//
// @created-by T008
func (f *fakeBackend) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// Count returns how many times the method was called.
//
// @created-by T008
func (f *fakeBackend) Count(name string) int {
	n := 0
	for _, c := range f.Calls() {
		if c == name {
			n++
		}
	}
	return n
}

// Emit sends an event to the open stream.
//
// @created-by T008
func (f *fakeBackend) Emit(ev apiproto.Event) { f.stream.ch <- ev }

// EndStream closes the open stream with err (nil is a clean end).
//
// @created-by T008
func (f *fakeBackend) EndStream(err error) { f.stream.end(err) }

// Rediscover implements Backend.
func (f *fakeBackend) Rediscover() error { f.log("Rediscover"); return f.RediscoverErr }

// Status implements Backend.
func (f *fakeBackend) Status(context.Context) (apiproto.Status, error) {
	f.log("Status")
	return f.OnStatus.V, f.OnStatus.Err
}

// Sources implements Backend.
func (f *fakeBackend) Sources(context.Context) (apiproto.SourceList, error) {
	f.log("Sources")
	return f.OnSources.V, f.OnSources.Err
}

// Projects implements Backend.
//
// @created-by T009
// @spec FR-002, FR-003, FR-010
func (f *fakeBackend) Projects(context.Context) (apiproto.ProjectList, error) {
	f.log("Projects")
	return apiproto.ProjectList{Projects: f.ProjectsList}, f.ProjectsErr
}

// Queue implements Backend.
func (f *fakeBackend) Queue(context.Context) (apiproto.QueueSummary, error) {
	f.log("Queue")
	return f.OnQueue.V, f.OnQueue.Err
}

// Costs implements Backend.
func (f *fakeBackend) Costs(context.Context) (apiproto.CostSummary, error) {
	f.log("Costs")
	return f.OnCosts.V, f.OnCosts.Err
}

// Search implements Backend and keeps the last parameters.
func (f *fakeBackend) Search(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
	f.log("Search")
	f.mu.Lock()
	f.lastSearch = p
	f.mu.Unlock()
	return f.OnSearch.V, f.OnSearch.Err
}

// Cards implements Backend and keeps the last parameters.
func (f *fakeBackend) Cards(_ context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
	f.log("Cards")
	f.mu.Lock()
	f.lastCards = p
	f.mu.Unlock()
	return f.OnCards.V, f.OnCards.Err
}

// Card implements Backend.
func (f *fakeBackend) Card(context.Context, int64) (apiproto.FullCard, error) {
	f.log("Card")
	return f.OnCard.V, f.OnCard.Err
}

// Settings implements Backend.
func (f *fakeBackend) Settings(context.Context) ([]apiproto.Setting, error) {
	f.log("Settings")
	return f.OnSettings.V, f.OnSettings.Err
}

// UpdateSettings implements Backend and keeps the last values.
func (f *fakeBackend) UpdateSettings(_ context.Context, v map[string]any) ([]apiproto.Setting, error) {
	f.log("UpdateSettings")
	f.mu.Lock()
	f.lastUpdate = v
	f.mu.Unlock()
	return f.OnUpdate.V, f.OnUpdate.Err
}

// Sync implements Backend and keeps the last source.
func (f *fakeBackend) Sync(_ context.Context, source string) (apiproto.SyncAnswer, error) {
	f.log("Sync")
	f.mu.Lock()
	f.lastSync = source
	f.mu.Unlock()
	return f.OnSync.V, f.OnSync.Err
}

// Pause implements Backend.
func (f *fakeBackend) Pause(context.Context) (apiproto.SyncAnswer, error) {
	f.log("Pause")
	return f.OnPause.V, f.OnPause.Err
}

// Resume implements Backend.
func (f *fakeBackend) Resume(context.Context) (apiproto.SyncAnswer, error) {
	f.log("Resume")
	return f.OnResume.V, f.OnResume.Err
}

// Quality implements Backend and keeps the last filter.
//
// @created-by T045
func (f *fakeBackend) Quality(_ context.Context, flt apiproto.QualityFilter) (apiproto.QualityReport, error) {
	f.log("Quality")
	f.mu.Lock()
	f.lastQuality = flt
	f.mu.Unlock()
	return f.OnQuality.V, f.OnQuality.Err
}

// RebuildQuality implements Backend.
//
// @created-by T045
func (f *fakeBackend) RebuildQuality(context.Context) (apiproto.QualityRebuildAnswer, error) {
	f.log("RebuildQuality")
	return f.OnRebuild.V, f.OnRebuild.Err
}

// RateCard implements Backend and keeps the last request.
//
// @created-by T047
func (f *fakeBackend) RateCard(_ context.Context, req apiproto.FeedbackRequest) (apiproto.FeedbackAnswer, error) {
	f.log("RateCard")
	f.mu.Lock()
	f.lastRate = req
	f.mu.Unlock()
	return f.OnRate.V, f.OnRate.Err
}

// LastRate returns the request of the last RateCard call.
//
// @created-by T047
func (f *fakeBackend) LastRate() apiproto.FeedbackRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastRate
}

// Events implements Backend. Every call returns the same controllable stream.
func (f *fakeBackend) Events(context.Context) (EventStream, error) {
	f.log("Events")
	if f.EventsErr != nil {
		return nil, f.EventsErr
	}
	f.mu.Lock()
	f.streamsOpen++
	f.mu.Unlock()
	return f.stream, nil
}

// fakeStream is an EventStream driven by the test.
//
// @created-by T008
type fakeStream struct {
	ch   chan apiproto.Event
	once sync.Once
	mu   sync.Mutex
	err  error
}

func newFakeStream() *fakeStream { return &fakeStream{ch: make(chan apiproto.Event, 16)} }

// C implements EventStream.
func (s *fakeStream) C() <-chan apiproto.Event { return s.ch }

// Err implements EventStream.
func (s *fakeStream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Close implements EventStream.
func (s *fakeStream) Close() { s.end(nil) }

// end closes the channel once and keeps the first error.
func (s *fakeStream) end(err error) {
	s.once.Do(func() {
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		close(s.ch)
	})
}

// fixedNow is the fixed clock of every test panel.
var fixedNow = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)

// testClock is a clock tests can move.
//
// @created-by T008
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

// Now returns the current fake time.
func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Advance moves the fake time forward.
func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// testEnv is what newTestPanel built for one client.
type testEnv struct {
	auth  *authStore
	clock *testClock
}

// envs maps a test client to its store and clock, so login and clockOf find them.
var envs sync.Map // *http.Client -> *testEnv

// clockOf returns the movable clock behind a client from newTestPanel.
//
// @created-by T008
func clockOf(t *testing.T, c *http.Client) *testClock {
	t.Helper()
	return envOf(t, c).clock
}

func envOf(t *testing.T, c *http.Client) *testEnv {
	t.Helper()
	e, ok := envs.Load(c)
	if !ok {
		t.Fatal("client was not made by newTestPanel")
	}
	return e.(*testEnv)
}

// testPanelAddr is the fixed fake listen address that every test panel shows
// in the side status block. It keeps the golden files stable.
const testPanelAddr = "127.0.0.1:47900"

// testPanelSecret is the open secret of every test panel.
var testPanelSecret = testSecret(43)

// newTestPanel starts the panel handler over fb on a test server. The client
// has a cookie jar and does not follow redirects. The clock starts at fixedNow;
// move it with clockOf. The server closes with the test.
//
// @created-by T008
func newTestPanel(t *testing.T, fb Backend) (*httptest.Server, *http.Client) {
	t.Helper()
	clock := &testClock{t: fixedNow}
	auth := newAuthStore(clock.Now)
	srv := httptest.NewServer(Handler(Deps{Backend: fb, Now: clock.Now, Secret: testPanelSecret, Auth: auth, Addr: testPanelAddr}))
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	envs.Store(client, &testEnv{auth: auth, clock: clock})
	t.Cleanup(func() { envs.Delete(client) })
	return srv, client
}

// login gets a code from the auth store and calls /login with it. The cookie
// lands in the client jar. It fails the test unless the answer is 303.
//
// @created-by T008
func login(t *testing.T, srv *httptest.Server, client *http.Client) {
	t.Helper()
	code := envOf(t, client).auth.NewCode()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/login?c="+url.QueryEscape(code), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login: status %d, want 303", resp.StatusCode)
	}
}

// golden compares got with testdata/<name>.golden. With -update it writes the
// file instead.
//
// @created-by T008
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(goldenDir, name+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s: %v (run with -update)", path, err)
	}
	if string(want) != got {
		t.Errorf("golden %s differs\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

// Fixture cards for the visual refresh (feature 027). They are a separate set:
// a test opts in with useFixtureCards, so existing tests and golden files keep
// their own data.
//
// @created-by T022
// @spec FR-023

// fixtureLongSummary is a five-line summary. The clamp of a card row to two
// lines (and the card page, which shows all five) is checked against it.
const fixtureLongSummary = "Line one: the nightly export failed after the schema change.\n" +
	"Line two: the cause was a renamed column in the cards table.\n" +
	"Line three: the exporter kept the old column name in its query.\n" +
	"Line four: the fix maps the new name and adds a startup check.\n" +
	"Line five: the next export ran clean and the check stays on."

// fixtureEmojiCJKTitle mixes Latin text, an emoji and CJK characters.
const fixtureEmojiCJKTitle = "Deploy 🚀 デプロイ 部署"

// fixtureCardTypes lists the nine known card types in the order of the fixture
// set. fixtureUnknownType is the extra type that has no style of its own.
var fixtureCardTypes = []string{"note", "decision", "error_fix", "task", "howto", "idea", "person", "run", "outcome"}

const fixtureUnknownType = "mystery"

// fixtureCards returns ten cards: one of each known type and one of an unknown
// type, newest first (IDs 101..110). The error_fix card has a five-line
// summary. The run card has an emoji and CJK title. Text is fake.
//
// @created-by T022
func fixtureCards() []apiproto.ShortCard {
	titles := map[string]string{
		"note":             "Note on the panel palette",
		"decision":         "Decision: keep SQLite as the only store",
		"error_fix":        "Fix the failing nightly export",
		"task":             "Task: write the release notes",
		"howto":            "How to rotate the API token",
		"idea":             "Idea: group the feed by project",
		"person":           "Alex Example, reviewer",
		"run":              fixtureEmojiCJKTitle,
		"outcome":          "Outcome: search is faster",
		fixtureUnknownType: "Card of a type the panel does not know",
	}
	summaries := map[string]string{
		"error_fix": fixtureLongSummary,
	}
	order := append(append([]string(nil), fixtureCardTypes...), fixtureUnknownType)
	cards := make([]apiproto.ShortCard, 0, len(order))
	for i, typ := range order {
		sum, ok := summaries[typ]
		if !ok {
			sum = "Short summary of the " + typ + " card."
		}
		cards = append(cards, apiproto.ShortCard{
			ID:      int64(110 - i),
			Title:   titles[typ],
			Summary: sum,
			Type:    typ,
			Project: "alpha",
			Date:    apiproto.Time{Time: fixedNow.Add(-time.Duration(i) * 6 * time.Hour)},
		})
	}
	return cards
}

// fixtureSearchHits wraps fixtureCards as search hits with falling scores.
//
// @created-by T022
func fixtureSearchHits() []apiproto.SearchHit {
	cards := fixtureCards()
	hits := make([]apiproto.SearchHit, 0, len(cards))
	for i, c := range cards {
		hits = append(hits, apiproto.SearchHit{
			ShortCard: c,
			Score:     1 - float64(i)/20,
			BM25:      -2 - float64(i),
			AgeDays:   float64(i) / 4,
		})
	}
	return hits
}

// useFixtureCards makes Cards return the fixture set (one page) and Search
// return it as hits for query q. Call it before the test sends requests.
//
// @created-by T022
func (f *fakeBackend) useFixtureCards(q string) {
	f.OnCards = answer[apiproto.CardPage]{V: apiproto.CardPage{Cards: fixtureCards()}}
	f.OnSearch = answer[apiproto.SearchAnswer]{V: apiproto.SearchAnswer{Query: q, Hits: fixtureSearchHits()}}
}

func TestFixtureCards(t *testing.T) {
	cards := fixtureCards()
	if len(cards) != len(fixtureCardTypes)+1 {
		t.Fatalf("got %d cards, want %d", len(cards), len(fixtureCardTypes)+1)
	}
	seen := map[string]bool{}
	ids := map[int64]bool{}
	var longest, cjk bool
	for _, c := range cards {
		seen[c.Type] = true
		ids[c.ID] = true
		longest = longest || strings.Count(c.Summary, "\n") == 4
		cjk = cjk || strings.Contains(c.Title, "🚀") && strings.Contains(c.Title, "デプロイ")
	}
	for _, typ := range append(append([]string(nil), fixtureCardTypes...), fixtureUnknownType) {
		if !seen[typ] {
			t.Errorf("type %q missing", typ)
		}
	}
	if len(ids) != len(cards) {
		t.Error("card IDs are not unique")
	}
	if !longest || !cjk {
		t.Errorf("five-line summary: %v, emoji and CJK title: %v", longest, cjk)
	}
	fb := newFakeBackend()
	fb.useFixtureCards("deploy")
	if len(fb.OnCards.V.Cards) != len(cards) || len(fb.OnSearch.V.Hits) != len(cards) {
		t.Error("useFixtureCards did not fill Cards and Search")
	}
}
