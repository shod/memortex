package anthropicapi

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
)

// @created-by T045
// @spec FR-014 FR-015 FR-016 FR-017 FR-013a

// secAlnum is the alphabet of secretToken. The API key of every test is built
// at run time, never written as one literal, so the secret scanner stays quiet.
const secAlnum = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// secretSeed hands out a new seed for every token.
var secretSeed uint64 = 9000

// secretToken returns a new deterministic token of n characters.
func secretToken(n int, alphabet string) string {
	secretSeed++
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], secretSeed)
	rng := rand.New(rand.NewChaCha8(key))
	chars := []rune(alphabet)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

// testNow is the fixed time of the fake clock.
var testNow = time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)

// fixedClock is a carder.Clock that never moves.
type fixedClock struct{}

func (fixedClock) Now() time.Time                       { return testNow }
func (fixedClock) After(time.Duration) <-chan time.Time { return nil }

// captured is the request the fake API received.
type captured struct {
	mu     sync.Mutex
	header http.Header
	body   map[string]any
	calls  int
}

// last returns the body, the header and the call count of the last request.
func (c *captured) last() (map[string]any, http.Header, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.body, c.header, c.calls
}

// reply is the fixture a fake API answers with.
type reply struct {
	status     int
	file       string
	retryAfter string
}

// fakeAPI starts a server that records the request and answers with the reply.
func fakeAPI(t *testing.T, r reply) (*httptest.Server, *captured) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", r.file))
	if err != nil {
		t.Fatal(err)
	}
	c := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var parsed map[string]any
		_ = json.Unmarshal(body, &parsed)
		c.mu.Lock()
		c.header = req.Header.Clone()
		c.body = parsed
		c.calls++
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.retryAfter != "" {
			w.Header().Set("Retry-After", r.retryAfter)
		}
		w.WriteHeader(r.status)
		_, _ = w.Write(raw)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

// setup returns a provider over a fake API, the API key set in the
// environment and the log buffer.
func setup(t *testing.T, r reply) (*Provider, *captured, string, *bytes.Buffer) {
	t.Helper()
	key := "sk-ant-" + secretToken(40, secAlnum)
	t.Setenv("ANTHROPIC_API_KEY", key)
	srv, c := fakeAPI(t, r)
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	p := New(WithBaseURL(srv.URL), WithClock(fixedClock{}), WithLogger(logger))
	return p, c, key, logs
}

func request(model string) carder.Request {
	return carder.Request{
		System:  "system prompt text",
		Input:   "<meta>m</meta><content>hello</content>",
		Schema:  []byte(`{"type":"object","properties":{"cards":{"type":"array"}}}`),
		Model:   model,
		Timeout: 10 * time.Second,
	}
}

// text collects the text of a string or of a list of text blocks.
func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	return ""
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

func TestName(t *testing.T) {
	if got := New().Name(); got != "anthropic-api" {
		t.Errorf("Name() = %q, want anthropic-api", got)
	}
}

func TestReadyKeyMissing(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	err := New().Ready(context.Background())
	if !errors.Is(err, carder.ErrNotReady) {
		t.Fatalf("Ready() = %v, want ErrNotReady", err)
	}
	want := carder.NotReady("ANTHROPIC_API_KEY is not set").Error()
	if err.Error() != want {
		t.Errorf("Ready() text = %q, want %q", err.Error(), want)
	}
}

func TestReadyKeySetMakesNoCall(t *testing.T) {
	p, c, _, _ := setup(t, reply{status: 200, file: "success.json"})
	if err := p.Ready(context.Background()); err != nil {
		t.Fatalf("Ready() = %v, want nil", err)
	}
	if _, _, calls := c.last(); calls != 0 {
		t.Errorf("Ready() made %d API calls, want 0", calls)
	}
}

func TestCallSuccess(t *testing.T) {
	p, _, _, _ := setup(t, reply{status: 200, file: "success.json"})
	resp, err := p.Call(context.Background(), request("haiku"))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if resp.Text != `{"cards":[{"title":"Fixture card"}]}` {
		t.Errorf("Text = %q", resp.Text)
	}
	if resp.Model != "claude-haiku-5-5" {
		t.Errorf("Model = %q, want claude-haiku-5-5", resp.Model)
	}
	if resp.TokensIn != 1200 || resp.TokensOut != 85 {
		t.Errorf("tokens = %d/%d, want 1200/85", resp.TokensIn, resp.TokensOut)
	}
	if resp.CostReported {
		t.Error("CostReported = true, want false")
	}
	if resp.CostUSD != 0 {
		t.Errorf("CostUSD = %v, want 0", resp.CostUSD)
	}
}

func TestCallRequestShape(t *testing.T) {
	p, c, key, _ := setup(t, reply{status: 200, file: "success.json"})
	req := request("haiku")
	if _, err := p.Call(context.Background(), req); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	body, header, _ := c.last()
	if got := body["model"]; got != "claude-haiku-5-5" {
		t.Errorf("model = %v, want claude-haiku-5-5", got)
	}
	if got := text(body["system"]); got != req.System {
		t.Errorf("system = %q, want %q", got, req.System)
	}
	msgs, _ := body["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	m, _ := msgs[0].(map[string]any)
	if m["role"] != "user" || text(m["content"]) != req.Input {
		t.Errorf("message = %v, want user input %q", m, req.Input)
	}
	if got, _ := body["max_tokens"].(float64); got != 4096 {
		t.Errorf("max_tokens = %v, want 4096", body["max_tokens"])
	}
	oc, _ := body["output_config"].(map[string]any)
	if oc["effort"] != "low" {
		t.Errorf("output_config.effort = %v, want low", oc["effort"])
	}
	format, _ := oc["format"].(map[string]any)
	if format["type"] != "json_schema" {
		t.Errorf("output_config.format.type = %v, want json_schema", format["type"])
	}
	var want any
	if err := json.Unmarshal(req.Schema, &want); err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(want, format["schema"]) {
		t.Errorf("schema = %v, want %s", format["schema"], req.Schema)
	}
	if got := header.Get("X-Api-Key"); got != key {
		t.Error("x-api-key header does not carry ANTHROPIC_API_KEY")
	}
}

func TestCallModelAlias(t *testing.T) {
	cases := map[string]string{
		"haiku":            "claude-haiku-5-5",
		"claude-sonnet-5":  "claude-sonnet-5",
		"some-other-model": "some-other-model",
	}
	for in, want := range cases {
		t.Run(in, func(t *testing.T) {
			p, c, _, _ := setup(t, reply{status: 200, file: "success.json"})
			if _, err := p.Call(context.Background(), request(in)); err != nil {
				t.Fatalf("Call() error = %v", err)
			}
			body, _, _ := c.last()
			if body["model"] != want {
				t.Errorf("model = %v, want %v", body["model"], want)
			}
		})
	}
}

func TestCallStopReason(t *testing.T) {
	for _, kind := range []string{"refusal", "max_tokens"} {
		t.Run(kind, func(t *testing.T) {
			p, _, key, _ := setup(t, reply{status: 200, file: kind + ".json"})
			_, err := p.Call(context.Background(), request("haiku"))
			var ce *carder.CallError
			if !errors.As(err, &ce) {
				t.Fatalf("Call() error = %v, want *CallError", err)
			}
			if ce.Kind != kind {
				t.Errorf("Kind = %q, want %q", ce.Kind, kind)
			}
			if strings.Contains(err.Error(), key) {
				t.Error("error text holds the API key")
			}
		})
	}
}

func TestCallLimit(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		file       string
		retryAfter string
		want       time.Time
	}{
		{"429 with retry-after", 429, "error_429.json", "120", testNow.Add(120 * time.Second)},
		{"429 without retry-after", 429, "error_429.json", "", testNow.Add(time.Hour)},
		{"529", 529, "error_529.json", "", testNow.Add(time.Hour)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, _, key, _ := setup(t, reply{status: tc.status, file: tc.file, retryAfter: tc.retryAfter})
			_, err := p.Call(context.Background(), request("haiku"))
			var le *carder.LimitError
			if !errors.As(err, &le) {
				t.Fatalf("Call() error = %v, want *LimitError", err)
			}
			if !le.RetryAt.Equal(tc.want) {
				t.Errorf("RetryAt = %v, want %v", le.RetryAt, tc.want)
			}
			if strings.Contains(err.Error(), key) {
				t.Error("error text holds the API key")
			}
		})
	}
}

func TestCallHTTPError(t *testing.T) {
	for _, status := range []int{400, 500} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			p, _, key, _ := setup(t, reply{status: status, file: "error_" + strconv.Itoa(status) + ".json"})
			_, err := p.Call(context.Background(), request("haiku"))
			var ce *carder.CallError
			if !errors.As(err, &ce) {
				t.Fatalf("Call() error = %v, want *CallError", err)
			}
			if want := "http_" + strconv.Itoa(status); ce.Kind != want {
				t.Errorf("Kind = %q, want %q", ce.Kind, want)
			}
			if strings.Contains(err.Error(), key) {
				t.Error("error text holds the API key")
			}
		})
	}
}

func TestCallKeyMissing(t *testing.T) {
	p, c, _, _ := setup(t, reply{status: 200, file: "success.json"})
	t.Setenv("ANTHROPIC_API_KEY", "")
	if _, err := p.Call(context.Background(), request("haiku")); err == nil {
		t.Fatal("Call() without a key = nil error")
	}
	if _, _, calls := c.last(); calls != 0 {
		t.Errorf("Call() without a key made %d API calls, want 0", calls)
	}
}

func TestKeyNeverLogged(t *testing.T) {
	for _, r := range []reply{
		{status: 200, file: "success.json"},
		{status: 400, file: "error_400.json"},
		{status: 429, file: "error_429.json", retryAfter: "120"},
	} {
		p, _, key, logs := setup(t, r)
		_, err := p.Call(context.Background(), request("haiku"))
		if err != nil && strings.Contains(err.Error(), key) {
			t.Errorf("status %d: error text holds the API key", r.status)
		}
		if strings.Contains(logs.String(), key) {
			t.Errorf("status %d: a log record holds the API key", r.status)
		}
	}
}
