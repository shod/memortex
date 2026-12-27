// Package anthropicapi is the carder provider that calls the Anthropic Messages API.
package anthropicapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/pkg/redact"
)

const (
	// providerName is the llm.provider setting value for this provider.
	//
	// @created-by T047
	providerName = "anthropic-api"

	// keyEnv is the only source of the API key.
	//
	// @created-by T047
	keyEnv = "ANTHROPIC_API_KEY"

	// maxTokens is the answer limit of one call (research R6).
	//
	// @created-by T047
	maxTokens = 4096

	// defaultLimitWait is the pause when a limit answer has no retry-after.
	//
	// @created-by T047
	defaultLimitWait = time.Hour

	// maxSafeMsg is the length limit of error texts (log rule).
	//
	// @created-by T047
	maxSafeMsg = 500

	// statusOverloaded is the Anthropic "overloaded" status (not in net/http).
	//
	// @created-by T047
	statusOverloaded = 529
)

// modelAliases maps the short model names of the setting to API model ids.
//
// @created-by T047
var modelAliases = map[string]string{
	"haiku": "claude-haiku-5-5",
}

// Option changes a Provider. Tests use options to point the provider at a
// local server and a fixed clock.
//
// @created-by T045
type Option func(*Provider)

// WithBaseURL sets the API base URL (an httptest.Server in tests).
//
// @created-by T045
func WithBaseURL(url string) Option {
	return func(p *Provider) { p.baseURL = url }
}

// WithClock sets the time source used for the retry-after calculation.
//
// @created-by T045
func WithClock(c carder.Clock) Option {
	return func(p *Provider) { p.clock = c }
}

// WithLogger sets the logger of the provider.
//
// @created-by T045
func WithLogger(l *slog.Logger) Option {
	return func(p *Provider) { p.log = l }
}

// Provider calls the Anthropic Messages API. The key comes only from the
// ANTHROPIC_API_KEY environment variable.
//
// @created-by T045
// @modified-by T047
// @spec FR-014 FR-015 FR-016 FR-017 FR-013a
type Provider struct {
	baseURL string
	clock   carder.Clock
	log     *slog.Logger
}

// New returns a provider. The key is read at every call, not stored.
//
// @created-by T045
// @modified-by T047
func New(opts ...Option) *Provider {
	p := &Provider{clock: realClock{}, log: slog.Default()}
	for _, o := range opts {
		o(p)
	}
	return p
}

// realClock is the Clock of the real time.
//
// @created-by T047
type realClock struct{}

// Now returns time.Now.
func (realClock) Now() time.Time { return time.Now() }

// After returns time.After.
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Name returns "anthropic-api".
//
// @created-by T045
// @modified-by T047
func (p *Provider) Name() string { return providerName }

// Ready checks that the key is set. It makes no API call.
//
// @created-by T045
// @modified-by T047
// @spec FR-017
func (p *Provider) Ready(context.Context) error {
	if os.Getenv(keyEnv) == "" {
		return carder.NotReady(keyEnv + " is not set")
	}
	return nil
}

// Call sends one request to the Messages API.
//
// @created-by T045
// @modified-by T047
// @spec FR-014 FR-015 FR-016 FR-013a
func (p *Provider) Call(ctx context.Context, req carder.Request) (carder.Response, error) {
	if err := ctx.Err(); err != nil {
		return carder.Response{}, err
	}
	key := os.Getenv(keyEnv)
	if key == "" {
		return carder.Response{}, carder.NotReady(keyEnv + " is not set")
	}

	var schema map[string]any
	if err := json.Unmarshal(req.Schema, &schema); err != nil {
		return carder.Response{}, &carder.CallError{Kind: "schema", SafeMsg: "the card schema is not valid JSON"}
	}

	callCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}

	// The key goes in the x-api-key header. WithoutEnvironmentDefaults stops the SDK
	// from reading its own settings from the environment.
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithHeader("X-Api-Key", key),
		option.WithMaxRetries(1),
		option.WithMiddleware(noLimitRetry),
	}
	if p.baseURL != "" {
		opts = append(opts, option.WithBaseURL(p.baseURL))
	}
	client := anthropic.NewClient(opts...)

	model := resolveModel(req.Model)
	msg, err := client.Messages.New(callCtx, anthropic.MessageNewParams{
		Model:     model,
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: req.System}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(req.Input))},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffortLow,
			Format: anthropic.JSONOutputFormatParam{Schema: schema},
		},
	})
	if err != nil {
		return carder.Response{}, p.mapError(ctx, err, key)
	}

	switch msg.StopReason {
	case anthropic.StopReasonRefusal:
		return carder.Response{}, p.callError("refusal", "the model refused the request")
	case anthropic.StopReasonMaxTokens:
		return carder.Response{}, p.callError("max_tokens", "the answer reached the token limit")
	}

	var text strings.Builder
	for _, block := range msg.Content {
		if block.Type == "text" {
			text.WriteString(block.AsText().Text)
		}
	}

	answered := msg.Model
	if answered == "" {
		answered = model
	}
	return carder.Response{
		Text:      text.String(),
		Model:     answered,
		TokensIn:  int(msg.Usage.InputTokens + msg.Usage.CacheCreationInputTokens + msg.Usage.CacheReadInputTokens),
		TokensOut: int(msg.Usage.OutputTokens),
		// The API reports no price; the carder estimates the cost from tokens (research R6).
		CostReported: false,
	}, nil
}

// noLimitRetry stops the SDK from retrying a 429 answer. The SDK would sleep for
// the whole Retry-After time; the carder pauses and retries later instead.
//
// @created-by T047
// @spec FR-013a
func noLimitRetry(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	res, err := next(req)
	if res != nil && res.StatusCode == http.StatusTooManyRequests {
		res.Header.Set("X-Should-Retry", "false")
	}
	return res, err
}

// resolveModel maps a short alias to the API model id; other values stay as they are.
//
// @created-by T047
func resolveModel(name string) string {
	if id, ok := modelAliases[name]; ok {
		return id
	}
	return name
}

// mapError turns an SDK error into a carder error. The result never holds
// the key or the request body.
//
// @created-by T047
// @spec FR-013a
func (p *Provider) mapError(parent context.Context, err error, key string) error {
	// The daemon stops: pass the cancel up so the carder writes nothing.
	if parent.Err() != nil {
		return parent.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return p.callError("timeout", "the API call timed out")
	}

	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusTooManyRequests, statusOverloaded:
			return &carder.LimitError{RetryAt: p.clock.Now().Add(retryAfter(apiErr.Response))}
		}
		kind := "http_" + strconv.Itoa(apiErr.StatusCode)
		return p.callError(kind, safeText(apiErr.Message, key))
	}

	return p.callError("network", "the API request failed")
}

// callError logs the failure kind (never the text of the answer) and returns a CallError.
//
// @created-by T047
func (p *Provider) callError(kind, msg string) error {
	p.log.Warn("anthropic-api call failed", "kind", kind)
	return &carder.CallError{Kind: kind, SafeMsg: msg}
}

// retryAfter reads the Retry-After header (seconds). It returns one hour when
// the header is missing or not a positive number.
//
// @created-by T047
func retryAfter(resp *http.Response) time.Duration {
	if resp == nil {
		return defaultLimitWait
	}
	secs, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
	if err != nil || secs <= 0 {
		return defaultLimitWait
	}
	return time.Duration(secs) * time.Second
}

// safeText removes the key, redacts and cuts a text to maxSafeMsg characters.
//
// @created-by T047
func safeText(s, key string) string {
	if key != "" {
		s = strings.ReplaceAll(s, key, "[redacted]")
	}
	s = strings.TrimSpace(redact.Default().Redact(s).Text)
	if utf8.RuneCountInString(s) <= maxSafeMsg {
		return s
	}
	return string([]rune(s)[:maxSafeMsg])
}
