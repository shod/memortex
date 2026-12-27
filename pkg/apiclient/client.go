package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiproto"
)

// defaultTimeout is the timeout of non-stream calls. The write calls RecordNote and
// RecordOutcome wait longer, see writeTimeout.
//
// @modified-by T006
const defaultTimeout = 5 * time.Second

// writeTimeout is the minimum timeout of RecordNote and RecordOutcome. The daemon has one
// write connection, so these calls can wait while it is busy; a short timeout loses the note.
//
// @created-by T006
const writeTimeout = 20 * time.Second

// maxBodyBytes limits how much of an answer the client reads (16 MiB).
const maxBodyBytes = 16 << 20

// ErrNotRunning means the daemon is not reachable: run.json is missing, it has
// no api_addr, or the connection was refused.
//
// @created-by T010
// @spec FR-024
var ErrNotRunning = errors.New("memortex is not running")

// ErrUnauthorized means the API answered 401. The token may have changed; call
// Discover again.
//
// @created-by T010
// @spec FR-024
var ErrUnauthorized = errors.New("the API rejected the token")

// Endpoint is the address and the token of a running API.
//
// @created-by T010
// @spec FR-024
type Endpoint struct {
	Addr  string // "127.0.0.1:47821"
	Token string // never printed by String()
}

// String returns the address only. It never contains the token.
//
// @created-by T010
// @modified-by T015
// @spec FR-024
func (e Endpoint) String() string { return e.Addr }

// runInfo holds the one field of run.json that the client needs. Other fields
// are ignored.
type runInfo struct {
	APIAddr string `json:"api_addr"`
}

// DiscoverOptions tells Discover where to look. Empty paths mean the default
// locations; the MEMORTEX_CONFIG and MEMORTEX_DATA_DIR variables still apply.
//
// @created-by T036
// @spec FR-005
type DiscoverOptions struct {
	ConfigPath string
	DataDir    string
	Getenv     func(string) string // nil: os.Getenv
}

// Discover finds the API address and token like the daemon finds its paths:
// paths and env from o, then defaults. It reads run.json and api.token. It
// returns ErrNotRunning when run.json is missing or has no address.
//
// @created-by T010
// @modified-by T015
// @modified-by T036
// @spec FR-024
// @spec FR-005
func Discover(o DiscoverOptions) (Endpoint, error) {
	env := o.Getenv
	if env == nil {
		env = os.Getenv
	}
	home, _ := os.UserHomeDir() // an empty home is handled by config.Resolve
	cfg, err := config.Resolve(config.Overrides{ConfigPath: o.ConfigPath, DataDir: o.DataDir}, env, runtime.GOOS, home)
	if err != nil {
		return Endpoint{}, fmt.Errorf("resolve config: %w", err)
	}

	raw, err := os.ReadFile(config.RunInfoPath(cfg.DataDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Endpoint{}, ErrNotRunning
		}
		return Endpoint{}, fmt.Errorf("read run.json: %w", err)
	}
	var ri runInfo
	if err := json.Unmarshal(raw, &ri); err != nil {
		return Endpoint{}, fmt.Errorf("parse run.json: %w", err)
	}
	if ri.APIAddr == "" {
		return Endpoint{}, ErrNotRunning
	}

	tokenPath := config.TokenPath(cfg.ConfigPath)
	tok, err := os.ReadFile(filepath.Clean(tokenPath))
	if err != nil {
		return Endpoint{}, fmt.Errorf("read API token %s: %w", tokenPath, err)
	}
	return Endpoint{Addr: ri.APIAddr, Token: strings.TrimSpace(string(tok))}, nil
}

// Option changes a Client.
//
// @created-by T010
// @spec FR-024
type Option func(*Client)

// WithHTTPClient sets the HTTP client.
//
// @created-by T010
// @modified-by T015
// @spec FR-024
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.hc = hc
		}
	}
}

// WithTimeout sets the timeout of non-stream calls (default 5 s). RecordNote and
// RecordOutcome use at least writeTimeout (20 s), unless the timeout is 0 (no timeout).
//
// @created-by T010
// @modified-by T015
// @modified-by T006
// @spec FR-024
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.timeout = d }
}

// WithTimeout returns a copy of the client with another timeout for non-stream calls. The
// receiver stays as it is. RecordNote and RecordOutcome use at least writeTimeout (20 s),
// unless the timeout is 0 (no timeout).
//
// @modified-by T006
func (c *Client) WithTimeout(d time.Duration) *Client {
	cp := *c
	cp.timeout = d
	return &cp
}

// Timeout returns the timeout of non-stream calls.
func (c *Client) Timeout() time.Duration { return c.timeout }

// Client talks to the local API.
//
// @created-by T010
// @modified-by T015
// @spec FR-024
type Client struct {
	ep      Endpoint
	hc      *http.Client
	timeout time.Duration
}

// New builds a Client for ep.
//
// @created-by T010
// @modified-by T015
// @spec FR-024
func New(ep Endpoint, opts ...Option) *Client {
	c := &Client{ep: ep, hc: &http.Client{}, timeout: defaultTimeout}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Status calls GET /status.
//
// @created-by T010
// @modified-by T015
// @spec FR-024
func (c *Client) Status(ctx context.Context) (apiproto.Status, error) {
	var st apiproto.Status
	err := c.getJSON(ctx, "/status", nil, &st)
	return st, err
}

// Sources calls GET /sources.
//
// @created-by T039
// @modified-by T042
// @spec FR-016
func (c *Client) Sources(ctx context.Context) (apiproto.SourceList, error) {
	var out apiproto.SourceList
	err := c.getJSON(ctx, "/sources", nil, &out)
	return out, err
}

// Projects calls GET /projects.
//
// @created-by T007
// @spec FR-001, FR-010
func (c *Client) Projects(ctx context.Context) (apiproto.ProjectList, error) {
	var out apiproto.ProjectList
	err := c.getJSON(ctx, "/projects", nil, &out)
	return out, err
}

// Queue calls GET /queue.
//
// @created-by T039
// @modified-by T042
// @spec FR-017
func (c *Client) Queue(ctx context.Context) (apiproto.QueueSummary, error) {
	var out apiproto.QueueSummary
	err := c.getJSON(ctx, "/queue", nil, &out)
	return out, err
}

// Costs calls GET /costs.
//
// @created-by T039
// @modified-by T042
// @spec FR-018
func (c *Client) Costs(ctx context.Context) (apiproto.CostSummary, error) {
	var out apiproto.CostSummary
	err := c.getJSON(ctx, "/costs", nil, &out)
	return out, err
}

// getJSON sends GET path (with the optional query) and decodes the answer.
//
// @created-by T015
// @spec FR-024
func (c *Client) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	return c.Do(ctx, http.MethodGet, path, query, nil, out)
}

// Do sends one request to the API and decodes the JSON answer into out. It is
// the shared request path of every non-stream call: the typed methods use it, and a
// module tool uses it to call a route of its module.
//
// It sends the Bearer token and never an Origin header. A nil in sends no body
// and no Content-Type; a non-nil in is sent as a JSON body. A nil out discards the
// answer body. Unknown JSON fields are ignored. An answer above 16 MiB is refused.
// HTTP 401 gives ErrUnauthorized, a failed dial gives ErrNotRunning, an error
// envelope gives an *apiproto.APIError and any other non-2xx status gives a plain
// error with the status. Errors never contain the token.
//
// @created-by T015
// @modified-by T035
// @modified-by T006
// @spec FR-002
// @spec FR-024
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	return c.doWithTimeout(ctx, c.timeout, method, path, query, in, out)
}

// writeTimeoutFor returns the timeout of a write call for the client timeout d: the larger of
// d and writeTimeout. A d of 0 means no timeout and stays 0.
//
// @created-by T006
func writeTimeoutFor(d time.Duration) time.Duration {
	if d <= 0 {
		return d
	}
	return max(d, writeTimeout)
}

// doWithTimeout is Do with an explicit timeout instead of the client timeout. A timeout of 0
// means no timeout.
//
// @created-by T006
func (c *Client) doWithTimeout(ctx context.Context, timeout time.Duration, method, path string, query url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(raw)
	}

	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	u := url.URL{Scheme: "http", Host: c.ep.Addr, Path: path}
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.ep.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return transportError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return transportError(err)
	}
	if len(data) > maxBodyBytes {
		return fmt.Errorf("API answer is larger than %d bytes", maxBodyBytes)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return decodeAPIError(resp.StatusCode, data)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode %s answer: %w", path, err)
	}
	return nil
}

// decodeAPIError turns an error answer into an *apiproto.APIError. When the
// body is not the error envelope, it returns a plain error with the status.
//
// @created-by T015
// @spec FR-024
func decodeAPIError(status int, data []byte) error {
	var eb apiproto.ErrorBody
	if err := json.Unmarshal(data, &eb); err != nil || eb.Error.Code == "" {
		return fmt.Errorf("API answered HTTP %d", status)
	}
	eb.Error.Status = status
	return &eb.Error
}

// transportError maps a failed connection to ErrNotRunning. A canceled or timed
// out context is returned as it is. The error text never holds the token: the
// token travels in a header, and net/url errors print only the URL.
//
// @created-by T015
// @spec FR-024
func transportError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return ErrNotRunning
	}
	return fmt.Errorf("request failed: %w", err)
}

// Search calls GET /search. Empty params are left out of the query.
//
// @created-by T019
// @modified-by T022
// @spec FR-024
func (c *Client) Search(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
	q := url.Values{}
	setParam(q, "q", p.Query)
	setParam(q, "project", p.Project)
	setParam(q, "type", p.Type)
	setParam(q, "from", p.From)
	setParam(q, "to", p.To)
	setLimit(q, p.Limit)

	var out apiproto.SearchAnswer
	err := c.getJSON(ctx, "/search", q, &out)
	return out, err
}

// Cards calls GET /cards. Empty params are left out of the query.
//
// @created-by T019
// @modified-by T022
// @spec FR-024
func (c *Client) Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
	q := url.Values{}
	setParam(q, "project", p.Project)
	setParam(q, "type", p.Type)
	setParam(q, "from", p.From)
	setParam(q, "to", p.To)
	setLimit(q, p.Limit)
	setParam(q, "cursor", p.Cursor)

	var out apiproto.CardPage
	err := c.getJSON(ctx, "/cards", q, &out)
	return out, err
}

// Card calls GET /cards/{id}.
//
// @created-by T019
// @modified-by T022
// @spec FR-024
func (c *Client) Card(ctx context.Context, id int64) (apiproto.FullCard, error) {
	var out apiproto.FullCard
	err := c.getJSON(ctx, "/cards/"+strconv.FormatInt(id, 10), nil, &out)
	return out, err
}

// Graph calls GET /graph?card={cardID}.
//
// @created-by T019
// @modified-by T022
// @spec FR-024
func (c *Client) Graph(ctx context.Context, cardID int64) (apiproto.Graph, error) {
	q := url.Values{"card": {strconv.FormatInt(cardID, 10)}}

	var out apiproto.Graph
	err := c.getJSON(ctx, "/graph", q, &out)
	return out, err
}

// setParam sets key in q when value is not empty.
//
// @created-by T022
// @spec FR-024
func setParam(q url.Values, key, value string) {
	if value != "" {
		q.Set(key, value)
	}
}

// setLimit sets the limit key in q when n is positive.
//
// @created-by T022
// @spec FR-024
func setLimit(q url.Values, n int) {
	if n > 0 {
		q.Set("limit", strconv.Itoa(n))
	}
}

// settingsAnswer is the wire body of GET and PATCH /settings.
type settingsAnswer struct {
	Settings []apiproto.Setting `json:"settings"`
}

// Settings calls GET /settings and returns the list of settings.
//
// @created-by T058
// @spec FR-022
// @spec FR-043
func (c *Client) Settings(ctx context.Context) ([]apiproto.Setting, error) {
	var out settingsAnswer
	if err := c.getJSON(ctx, "/settings", nil, &out); err != nil {
		return nil, err
	}
	return out.Settings, nil
}

// UpdateSettings calls PATCH /settings with a key to value object and returns
// the full list of settings after the change. A rejected value gives an
// *apiproto.APIError with code invalid_settings and the bad Fields.
//
// @created-by T058
// @spec FR-023
// @spec FR-043
func (c *Client) UpdateSettings(ctx context.Context, values map[string]any) ([]apiproto.Setting, error) {
	if values == nil {
		values = map[string]any{}
	}
	var out settingsAnswer
	if err := c.Do(ctx, http.MethodPatch, "/settings", nil, values, &out); err != nil {
		return nil, err
	}
	return out.Settings, nil
}

// Sync calls POST /sync. An empty source starts all enabled sources. While the
// user pause is on, the error is an *apiproto.APIError with code paused.
//
// @created-by T058
// @spec FR-020
// @spec FR-043
func (c *Client) Sync(ctx context.Context, source string) (apiproto.SyncAnswer, error) {
	body := map[string]string{}
	if source != "" {
		body["source"] = source
	}
	var out apiproto.SyncAnswer
	err := c.Do(ctx, http.MethodPost, "/sync", nil, body, &out)
	return out, err
}

// Exchange calls POST /exchange: one export and one import now. A daemon with
// sync.dir not set gives an *apiproto.APIError with code exchange_off; a run in
// progress gives code busy.
//
// @created-by T054
// @spec FR-020
func (c *Client) Exchange(ctx context.Context) (apiproto.ExchangeResult, error) {
	var out apiproto.ExchangeResult
	err := c.Do(ctx, http.MethodPost, "/exchange", nil, nil, &out)
	return out, err
}

// DoctorProbe calls POST /doctor/probe: one writer transaction that inserts a probe row,
// reads it back and rolls back.
//
// A failed probe step is not an error: it comes back as OK false in the answer.
//
// @created-by T013
// @modified-by T016
// @spec FR-060
func (c *Client) DoctorProbe(ctx context.Context) (apiproto.ProbeAnswer, error) {
	var out apiproto.ProbeAnswer
	err := c.Do(ctx, http.MethodPost, "/doctor/probe", nil, nil, &out)
	return out, err
}

// Pause calls POST /sync/pause and returns the new pause state.
//
// @created-by T058
// @spec FR-021
// @spec FR-043
func (c *Client) Pause(ctx context.Context) (apiproto.SyncAnswer, error) {
	var out apiproto.SyncAnswer
	err := c.Do(ctx, http.MethodPost, "/sync/pause", nil, nil, &out)
	return out, err
}

// Resume calls POST /sync/resume and returns the new pause state.
//
// @created-by T058
// @spec FR-021
// @spec FR-043
func (c *Client) Resume(ctx context.Context) (apiproto.SyncAnswer, error) {
	var out apiproto.SyncAnswer
	err := c.Do(ctx, http.MethodPost, "/sync/resume", nil, nil, &out)
	return out, err
}

// Shutdown calls POST /shutdown and returns the answer. A daemon without a
// stopper gives an *apiproto.APIError with code unavailable.
//
// @created-by T022
// @modified-by T030
// @spec FR-025
func (c *Client) Shutdown(ctx context.Context) (apiproto.ShutdownAnswer, error) {
	var out apiproto.ShutdownAnswer
	err := c.Do(ctx, http.MethodPost, "/shutdown", nil, nil, &out)
	return out, err
}

// RecordOutcome calls POST /outcomes. A new outcome gives 201 and a duplicate
// gives 200 with Duplicate true. Bad input gives an *apiproto.APIError with code
// bad_request and the bad Fields. The call waits at least writeTimeout (20 s), unless the
// client timeout is 0 (no timeout).
//
// @created-by T033
// @modified-by T042
// @modified-by T006
// @spec FR-041
// @spec FR-044
func (c *Client) RecordOutcome(ctx context.Context, req apiproto.OutcomeRequest) (apiproto.OutcomeAnswer, error) {
	var out apiproto.OutcomeAnswer
	if err := c.doWithTimeout(ctx, writeTimeoutFor(c.timeout), http.MethodPost, "/outcomes", nil, req, &out); err != nil {
		return apiproto.OutcomeAnswer{}, err
	}
	return out, nil
}

// RecordNote calls POST /notes. A new note gives 201 and a duplicate gives 200
// with Duplicate true. Bad input gives an *apiproto.APIError with code
// bad_request and the bad Fields. The call waits at least writeTimeout (20 s), unless the
// client timeout is 0 (no timeout).
//
// @created-by T012
// @modified-by T006
// @spec FR-004
func (c *Client) RecordNote(ctx context.Context, req apiproto.NoteRequest) (apiproto.NoteAnswer, error) {
	var out apiproto.NoteAnswer
	if err := c.doWithTimeout(ctx, writeTimeoutFor(c.timeout), http.MethodPost, "/notes", nil, req, &out); err != nil {
		return apiproto.NoteAnswer{}, err
	}
	return out, nil
}

// RateCard calls POST /feedback. The daemon answers 200 with the counters of the
// card. A missing card gives an *apiproto.APIError with code card_not_found. Bad
// input gives code bad_request with the bad Fields.
//
// @created-by T030
// @spec FR-001
func (c *Client) RateCard(ctx context.Context, req apiproto.FeedbackRequest) (apiproto.FeedbackAnswer, error) {
	var out apiproto.FeedbackAnswer
	if err := c.Do(ctx, http.MethodPost, "/feedback", nil, req, &out); err != nil {
		return apiproto.FeedbackAnswer{}, err
	}
	return out, nil
}

// ReportMCPFailure calls POST /mcp/failures. The daemon answers 204. The report
// holds the tool name, the time and the error text, never the arguments.
//
// @created-by T055
// @spec FR-052
func (c *Client) ReportMCPFailure(ctx context.Context, r apiproto.MCPFailureReport) error {
	return c.Do(ctx, http.MethodPost, "/mcp/failures", nil, r, nil)
}

// ReportUsage calls POST /usage. The daemon answers 204. The request holds the
// tool name and at most 50 card ids that the tool returned or opened.
//
// @created-by T044
// @spec FR-025
func (c *Client) ReportUsage(ctx context.Context, req apiproto.UsageRequest) error {
	return c.Do(ctx, http.MethodPost, "/usage", nil, req, nil)
}

// RejectLink calls POST /links/reject. It removes the automatic contradiction
// links between two cards and keeps the detection from creating them again. A
// pair without an automatic link, or a missing card, gives an *apiproto.APIError
// with code not_found. A bad id gives code bad_request with the bad Fields.
//
// @created-by T026
// @spec FR-011
func (c *Client) RejectLink(ctx context.Context, a, b int64) (apiproto.RejectLinkAnswer, error) {
	var out apiproto.RejectLinkAnswer
	req := apiproto.RejectLinkRequest{CardA: a, CardB: b}
	if err := c.Do(ctx, http.MethodPost, "/links/reject", nil, req, &out); err != nil {
		return apiproto.RejectLinkAnswer{}, err
	}
	return out, nil
}

// Quality calls GET /quality. Empty filter fields are left out of the query. A
// daemon without the quality feature gives an *apiproto.APIError with code
// unavailable.
//
// @created-by T021
// @spec FR-024
func (c *Client) Quality(ctx context.Context, f apiproto.QualityFilter) (apiproto.QualityReport, error) {
	q := url.Values{}
	setParam(q, "project", f.Project)
	setParam(q, "namespace", f.Namespace)

	var out apiproto.QualityReport
	if err := c.getJSON(ctx, "/quality", q, &out); err != nil {
		return apiproto.QualityReport{}, err
	}
	return out, nil
}

// RebuildQuality calls POST /quality/rebuild. The daemon answers 202 and builds
// the report in the background. A daemon without the quality feature gives an
// *apiproto.APIError with code unavailable.
//
// @created-by T021
// @spec FR-024
func (c *Client) RebuildQuality(ctx context.Context) (apiproto.QualityRebuildAnswer, error) {
	var out apiproto.QualityRebuildAnswer
	if err := c.Do(ctx, http.MethodPost, "/quality/rebuild", nil, nil, &out); err != nil {
		return apiproto.QualityRebuildAnswer{}, err
	}
	return out, nil
}
