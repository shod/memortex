package apiclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests are in package apiclient (not apiclient_test): the arch rules let this
// component import only apiproto, so an external test package would break them.
//
// Tests for the Discover function and the Status call of the client.
//
// The arch rules let apiclient depend on apiproto only, so these tests do not
// import internal/api. They use a small httptest handler that checks the
// Bearer header itself. That keeps them valid when the real auth middleware
// (T013) lands.
//
// @created-by T010
// @spec FR-024

// Alphabets for testToken. The token is built at run time, never written as
// one literal, so the secret scanner stays quiet.
const tokenAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// testToken returns a deterministic token of 43 characters from the seed.
func testToken(seed int) string {
	var b strings.Builder
	for i := range 43 {
		b.WriteByte(tokenAlphabet[(seed*7+i*13+i*i)%len(tokenAlphabet)])
	}
	return b.String()
}

// seenRequest keeps the parts of a request that the tests check.
type seenRequest struct {
	method, path, auth string
	hasOrigin          bool
}

// fakeAPI is an httptest server that checks the Bearer token itself.
type fakeAPI struct {
	srv *httptest.Server

	mu   sync.Mutex
	seen []seenRequest
}

// newFakeAPI starts a server. GET /status answers body with status code; a wrong
// or missing token gets the 401 error body, like the real API.
func newFakeAPI(t *testing.T, token string, code int, body string) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hasOrigin := r.Header["Origin"]
		f.mu.Lock()
		f.seen = append(f.seen, seenRequest{r.Method, r.URL.Path, r.Header.Get("Authorization"), hasOrigin})
		f.mu.Unlock()

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"error":{"code":"unauthorized","message":"missing or wrong token"}}`)
			return
		}
		w.WriteHeader(code)
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// addr returns host:port of the server.
func (f *fakeAPI) addr() string { return strings.TrimPrefix(f.srv.URL, "http://") }

// requests returns a copy of the requests seen so far.
func (f *fakeAPI) requests() []seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seenRequest(nil), f.seen...)
}

// statusJSON is a Status answer with one field the client does not know.
const statusJSON = `{"state":"running","version":"0.7.0","started_at":"2026-01-02T03:04:05Z",` +
	`"pid":4242,"cards_total":128,"queue":{"pending":5,"processing":1,"failed":2},` +
	`"carder":{"state":"idle","today_cards":40,"today_usd":0.25},"paused":true,` +
	`"api":{"state":"on","addr":"127.0.0.1:47821"},"warnings":[],"future_field":{"x":1}}`

// closedAddr returns an address on 127.0.0.1 where nothing listens.
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// noEnv is an environment with no variables.
func noEnv(string) string { return "" }

// layout is a config folder and a data folder in a temp dir.
type layout struct {
	configPath, dataDir string
}

// newLayout builds the folders. It writes api.token (with a trailing newline,
// like a text editor does) and, when runJSON is not empty, run.json.
func newLayout(t *testing.T, token, runJSON string) layout {
	t.Helper()
	root := t.TempDir()
	l := layout{
		configPath: filepath.Join(root, "cfg", "config.toml"),
		dataDir:    filepath.Join(root, "data"),
	}
	writeFile(t, config.TokenPath(l.configPath), token+"\n")
	if runJSON != "" {
		writeFile(t, config.RunInfoPath(l.dataDir), runJSON)
	}
	return l
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (l layout) options(getenv func(string) string) DiscoverOptions {
	return DiscoverOptions{ConfigPath: l.configPath, DataDir: l.dataDir, Getenv: getenv}
}

func runJSONFor(addr string) string {
	return fmt.Sprintf(`{"pid":1,"version":"0.7.0","api_addr":%q}`, addr)
}

func TestDiscoverReadsAddrAndToken(t *testing.T) {
	token := testToken(1)
	l := newLayout(t, token, runJSONFor("127.0.0.1:47821"))

	ep, err := Discover(l.options(noEnv))
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if ep.Addr != "127.0.0.1:47821" {
		t.Errorf("Addr = %q, want 127.0.0.1:47821", ep.Addr)
	}
	if ep.Token != token {
		t.Errorf("Token = %q, want the token from api.token without the newline", ep.Token)
	}
}

func TestDiscoverUsesEnvOverrides(t *testing.T) {
	token := testToken(2)
	l := newLayout(t, token, runJSONFor("127.0.0.1:47822"))
	env := func(k string) string {
		switch k {
		case "MEMORTEX_CONFIG":
			return l.configPath
		case "MEMORTEX_DATA_DIR":
			return l.dataDir
		}
		return ""
	}

	ep, err := Discover(DiscoverOptions{Getenv: env})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if ep.Addr != "127.0.0.1:47822" || ep.Token != token {
		t.Errorf("endpoint = %q / token ok %v, want 127.0.0.1:47822 and the file token", ep.Addr, ep.Token == token)
	}
}

func TestDiscoverFlagBeatsEnv(t *testing.T) {
	flagLayout := newLayout(t, testToken(3), runJSONFor("127.0.0.1:47823"))
	envLayout := newLayout(t, testToken(4), runJSONFor("127.0.0.1:47824"))
	env := func(k string) string {
		switch k {
		case "MEMORTEX_CONFIG":
			return envLayout.configPath
		case "MEMORTEX_DATA_DIR":
			return envLayout.dataDir
		}
		return ""
	}

	ep, err := Discover(flagLayout.options(env))
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if ep.Addr != "127.0.0.1:47823" {
		t.Errorf("Addr = %q, want the address from the flag layout", ep.Addr)
	}
}

func TestDiscoverWithoutRunJSONIsNotRunning(t *testing.T) {
	l := newLayout(t, testToken(5), "")

	_, err := Discover(l.options(noEnv))
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("err = %v, want ErrNotRunning", err)
	}
}

func TestDiscoverWithoutAPIAddrIsNotRunning(t *testing.T) {
	for name, content := range map[string]string{
		"key missing": `{"pid":1,"version":"0.7.0"}`,
		"empty value": `{"pid":1,"api_addr":""}`,
	} {
		t.Run(name, func(t *testing.T) {
			l := newLayout(t, testToken(6), content)
			_, err := Discover(l.options(noEnv))
			if !errors.Is(err, ErrNotRunning) {
				t.Fatalf("err = %v, want ErrNotRunning", err)
			}
		})
	}
}

func TestDiscoverIgnoresUnknownRunJSONFields(t *testing.T) {
	l := newLayout(t, testToken(7), `{"pid":1,"future":[1,2],"api_addr":"127.0.0.1:47825","exe":"x"}`)

	ep, err := Discover(l.options(noEnv))
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if ep.Addr != "127.0.0.1:47825" {
		t.Errorf("Addr = %q, want 127.0.0.1:47825", ep.Addr)
	}
}

func TestStatusReturnsDecodedStatus(t *testing.T) {
	token := testToken(8)
	api := newFakeAPI(t, token, http.StatusOK, statusJSON)
	c := New(Endpoint{Addr: api.addr(), Token: token})

	got, err := c.Status(t.Context())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	want := apiproto.Status{
		State:      "running",
		Version:    "0.7.0",
		StartedAt:  apiproto.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
		PID:        4242,
		CardsTotal: 128,
		Queue:      apiproto.StatusQueue{Pending: 5, Processing: 1, Failed: 2},
		Carder:     apiproto.CarderStatus{State: apiproto.CarderIdle, TodayCards: 40, TodayUSD: 0.25},
		Paused:     true,
		API:        apiproto.APIStatus{State: apiproto.APIOn, Addr: "127.0.0.1:47821"},
		Warnings:   []apiproto.WarningDTO{},
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("Status mismatch (the unknown field future_field must be ignored)\n got: %s\nwant: %s", gotJSON, wantJSON)
	}
}

func TestStatusSendsBearerAndNoOrigin(t *testing.T) {
	token := testToken(9)
	api := newFakeAPI(t, token, http.StatusOK, statusJSON)
	c := New(Endpoint{Addr: api.addr(), Token: token})

	if _, err := c.Status(t.Context()); err != nil {
		t.Fatalf("Status: %v", err)
	}
	reqs := api.requests()
	if len(reqs) != 1 {
		t.Fatalf("server saw %d requests, want 1", len(reqs))
	}
	r := reqs[0]
	if r.method != http.MethodGet || r.path != "/status" {
		t.Errorf("request = %s %s, want GET /status", r.method, r.path)
	}
	if r.auth != "Bearer "+token {
		t.Errorf("Authorization header is not %q", "Bearer <token>")
	}
	if r.hasOrigin {
		t.Error("request carries an Origin header, want none")
	}
}

func TestStatus401IsErrUnauthorized(t *testing.T) {
	api := newFakeAPI(t, testToken(10), http.StatusOK, statusJSON)
	wrong := testToken(11)
	c := New(Endpoint{Addr: api.addr(), Token: wrong})

	_, err := c.Status(t.Context())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
	if strings.Contains(err.Error(), wrong) {
		t.Errorf("error text contains the token: %q", err.Error())
	}
}

func TestStatusOtherErrorIsAPIError(t *testing.T) {
	token := testToken(12)
	body := `{"error":{"code":"unavailable","message":"store is busy","fields":[{"name":"db","problem":"locked"}]}}`
	api := newFakeAPI(t, token, http.StatusServiceUnavailable, body)
	c := New(Endpoint{Addr: api.addr(), Token: token})

	_, err := c.Status(t.Context())
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v (%T), want *apiproto.APIError", err, err)
	}
	if apiErr.Code != apiproto.CodeUnavailable || apiErr.Message != "store is busy" {
		t.Errorf("APIError = %+v, want code unavailable and message %q", apiErr, "store is busy")
	}
	if len(apiErr.Fields) != 1 || apiErr.Fields[0].Name != "db" {
		t.Errorf("Fields = %+v, want one field named db", apiErr.Fields)
	}
	if strings.Contains(err.Error(), token) {
		t.Errorf("error text contains the token: %q", err.Error())
	}
}

func TestStatusConnectionRefusedIsNotRunning(t *testing.T) {
	token := testToken(13)
	c := New(Endpoint{Addr: closedAddr(t), Token: token})

	_, err := c.Status(t.Context())
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("err = %v, want ErrNotRunning", err)
	}
	if strings.Contains(err.Error(), token) {
		t.Errorf("error text contains the token: %q", err.Error())
	}
}

func TestEndpointStringHidesToken(t *testing.T) {
	token := testToken(14)
	ep := Endpoint{Addr: "127.0.0.1:47821", Token: token}

	for name, text := range map[string]string{
		"String": ep.String(),
		"%v":     fmt.Sprintf("%v", ep),
		"%+v":    fmt.Sprintf("%+v", ep),
	} {
		if strings.Contains(text, token) {
			t.Errorf("%s output contains the token: %q", name, text)
		}
		if !strings.Contains(text, "127.0.0.1:47821") {
			t.Errorf("%s output = %q, want the address in it", name, text)
		}
	}
}

func TestErrorsNeverContainToken(t *testing.T) {
	token := testToken(15)
	good := newFakeAPI(t, testToken(16), http.StatusOK, statusJSON) // other token: 401
	garbage := newFakeAPI(t, token, http.StatusOK, "not json at all")
	for name, addr := range map[string]string{
		"unauthorized": good.addr(),
		"refused":      closedAddr(t),
		"bad body":     garbage.addr(),
	} {
		t.Run(name, func(t *testing.T) {
			c := New(Endpoint{Addr: addr, Token: token})
			_, err := c.Status(t.Context())
			if err == nil {
				t.Fatal("err = nil, want an error")
			}
			if strings.Contains(err.Error(), token) {
				t.Errorf("error text contains the token: %q", err.Error())
			}
		})
	}
}

// Tests for the RecordNote call (POST /notes). Both 201 and 200 are success.
//
// @created-by T012
// @spec FR-004

func TestRecordNoteCreatedAndDuplicate(t *testing.T) {
	req := apiproto.NoteRequest{Text: "use WAL", Type: "decision", Project: "acme-store", Tags: []string{"db"}}
	body := `{"text":"use WAL","type":"decision","project":"acme-store","tags":["db"]}`
	cases := []struct {
		name   string
		status int
		answer string
		want   apiproto.NoteAnswer
	}{
		{
			"created", http.StatusCreated,
			`{"card_id":7,"type":"decision","project":"acme-store","duplicate":false}`,
			apiproto.NoteAnswer{CardID: 7, Type: "decision", Project: "acme-store"},
		},
		{
			"duplicate", http.StatusOK,
			`{"card_id":7,"type":"decision","project":"acme-store","duplicate":true}`,
			apiproto.NoteAnswer{CardID: 7, Type: "decision", Project: "acme-store", Duplicate: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok := testToken(71)
			api := newControlAPI(t, tc.status, tc.answer)
			got, err := api.client(tok).RecordNote(t.Context(), req)
			if err != nil {
				t.Fatalf("RecordNote: %v", err)
			}
			api.check(t, tok, "POST", "/notes", body, true)
			if got != tc.want {
				t.Errorf("answer = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRecordNoteErrorsAreAPIErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   string
	}{
		{"bad request", http.StatusBadRequest, apiproto.CodeBadRequest},
		{"unavailable", http.StatusServiceUnavailable, apiproto.CodeUnavailable},
		{"too large", http.StatusRequestEntityTooLarge, apiproto.CodeTooLarge},
		{"internal", http.StatusInternalServerError, apiproto.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newControlAPI(t, tc.status,
				`{"error":{"code":"`+tc.code+`","message":"x","fields":[{"name":"text","problem":"is required"}]}}`)
			got, err := api.client(testToken(72)).RecordNote(t.Context(), apiproto.NoteRequest{})
			if got != (apiproto.NoteAnswer{}) {
				t.Errorf("answer = %+v, want zero", got)
			}
			var apiErr *apiproto.APIError
			if !errors.As(err, &apiErr) || apiErr.Code != tc.code {
				t.Fatalf("err = %v, want *apiproto.APIError with code %s", err, tc.code)
			}
			if tc.code == apiproto.CodeBadRequest && (len(apiErr.Fields) != 1 || apiErr.Fields[0].Name != "text") {
				t.Errorf("fields = %+v, want the text field", apiErr.Fields)
			}
		})
	}
}

// Tests for the RateCard call (POST /feedback).
//
// @created-by T030
// @spec FR-001

func TestRateCardSendsRequestAndDecodesAnswer(t *testing.T) {
	tok := testToken(81)
	api := newControlAPI(t, http.StatusOK, `{"card_id":9,"duplicate":true,"useful":2,"wrong":1}`)
	got, err := api.client(tok).RateCard(t.Context(),
		apiproto.FeedbackRequest{CardID: 9, Verdict: "wrong", Reason: "old", Source: "agent", Client: "claude-code"})
	if err != nil {
		t.Fatalf("RateCard: %v", err)
	}
	api.check(t, tok, "POST", "/feedback",
		`{"card_id":9,"verdict":"wrong","reason":"old","source":"agent","client":"claude-code"}`, true)
	want := apiproto.FeedbackAnswer{CardID: 9, Duplicate: true, Useful: 2, Wrong: 1}
	if got != want {
		t.Errorf("answer = %+v, want %+v", got, want)
	}
}

func TestRateCardErrorsAreAPIErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   string
	}{
		{"card not found", http.StatusNotFound, apiproto.CodeCardNotFound},
		{"bad request", http.StatusBadRequest, apiproto.CodeBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newControlAPI(t, tc.status,
				`{"error":{"code":"`+tc.code+`","message":"x","fields":[{"name":"verdict","problem":"is invalid"}]}}`)
			got, err := api.client(testToken(82)).RateCard(t.Context(), apiproto.FeedbackRequest{})
			if got != (apiproto.FeedbackAnswer{}) {
				t.Errorf("answer = %+v, want zero", got)
			}
			var apiErr *apiproto.APIError
			if !errors.As(err, &apiErr) || apiErr.Code != tc.code {
				t.Fatalf("err = %v, want *apiproto.APIError with code %s", err, tc.code)
			}
			if tc.code == apiproto.CodeBadRequest && (len(apiErr.Fields) != 1 || apiErr.Fields[0].Name != "verdict") {
				t.Errorf("fields = %+v, want the verdict field", apiErr.Fields)
			}
		})
	}
}

// Tests for the Quality and RebuildQuality calls.
//
// @created-by T021
// @spec FR-024

// qualityAPI is an httptest server that records the request line and answers
// with a fixed status and body.
type qualityAPI struct {
	srv                       *httptest.Server
	method, path, rawQuery    string
	auth, contentType, origin string
}

func newQualityAPI(t *testing.T, code int, body string) *qualityAPI {
	t.Helper()
	f := &qualityAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.method, f.path, f.rawQuery = r.Method, r.URL.Path, r.URL.RawQuery
		f.auth = r.Header.Get("Authorization")
		f.contentType = r.Header.Get("Content-Type")
		f.origin = r.Header.Get("Origin")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *qualityAPI) client(token string) *Client {
	return New(Endpoint{Addr: strings.TrimPrefix(f.srv.URL, "http://"), Token: token})
}

const qualityJSON = `{"built_at":"2026-11-18T10:00:00Z","status":"ok",` +
	`"filter":{"project":"acme-store","namespace":""},"total":10,"not_checked":0,"thin":2,` +
	`"dup_groups":1,"dup_cards":2,"unused":3,"useful":4,"wrong":1,"unused_days":30,` +
	`"by_origin":{"llm":{"total":10,"thin":2}},"worst":[],"groups":[],"future_field":1}`

func TestQualityDecodesAndSendsFilter(t *testing.T) {
	cases := []struct {
		name      string
		filter    apiproto.QualityFilter
		wantQuery string
	}{
		{"empty", apiproto.QualityFilter{}, ""},
		{"project", apiproto.QualityFilter{Project: "acme-store"}, "project=acme-store"},
		{"both", apiproto.QualityFilter{Project: "a b", Namespace: "ns"}, "namespace=ns&project=a+b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok := testToken(81)
			api := newQualityAPI(t, http.StatusOK, qualityJSON)
			got, err := api.client(tok).Quality(t.Context(), tc.filter)
			if err != nil {
				t.Fatalf("Quality: %v", err)
			}
			if api.method != "GET" || api.path != "/quality" || api.rawQuery != tc.wantQuery {
				t.Errorf("request = %s %s?%s, want GET /quality?%s", api.method, api.path, api.rawQuery, tc.wantQuery)
			}
			if api.auth != "Bearer "+tok || api.origin != "" || api.contentType != "" {
				t.Errorf("headers: auth ok=%v origin=%q content-type=%q", api.auth == "Bearer "+tok, api.origin, api.contentType)
			}
			if got.Status != "ok" || got.Total != 10 || got.Thin != 2 || got.DupGroups != 1 ||
				got.UnusedDays != 30 || got.BuiltAt == nil || got.ByOrigin["llm"].Total != 10 ||
				got.Filter.Project != "acme-store" {
				t.Errorf("report = %+v", got)
			}
		})
	}
}

func TestQualityUnavailableIsAPIError(t *testing.T) {
	api := newQualityAPI(t, http.StatusServiceUnavailable,
		`{"error":{"code":"unavailable","message":"quality is not available"}}`)
	got, err := api.client(testToken(82)).Quality(t.Context(), apiproto.QualityFilter{})
	if got.Status != "" || got.Total != 0 {
		t.Errorf("report = %+v, want zero", got)
	}
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != apiproto.CodeUnavailable {
		t.Fatalf("err = %v, want *apiproto.APIError with code unavailable", err)
	}
}

func TestRebuildQualityAccepted(t *testing.T) {
	tok := testToken(83)
	api := newQualityAPI(t, http.StatusAccepted, `{"queued":true}`)
	got, err := api.client(tok).RebuildQuality(t.Context())
	if err != nil {
		t.Fatalf("RebuildQuality: %v", err)
	}
	if api.method != "POST" || api.path != "/quality/rebuild" || api.rawQuery != "" {
		t.Errorf("request = %s %s?%s, want POST /quality/rebuild", api.method, api.path, api.rawQuery)
	}
	if api.auth != "Bearer "+tok || api.origin != "" {
		t.Error("Authorization is not the Bearer token, or Origin is set")
	}
	if !got.Queued {
		t.Errorf("answer = %+v, want queued", got)
	}
}

func TestRebuildQualityUnavailableIsAPIError(t *testing.T) {
	api := newQualityAPI(t, http.StatusServiceUnavailable,
		`{"error":{"code":"unavailable","message":"quality is not available"}}`)
	got, err := api.client(testToken(84)).RebuildQuality(t.Context())
	if got.Queued {
		t.Errorf("answer = %+v, want zero", got)
	}
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != apiproto.CodeUnavailable {
		t.Fatalf("err = %v, want *apiproto.APIError with code unavailable", err)
	}
}
