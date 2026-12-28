package carder

import (
	"context"
	"errors"
	"time"
)

// Provider makes one LLM call. Implementations must be safe for one caller at a time.
//
// @created-by T013
// @spec FR-014 FR-015 FR-016 FR-017 FR-013a
type Provider interface {
	// Name returns the setting value: "claude-cli", "anthropic-api" or "codex-cli".
	Name() string
	// Ready returns nil, or an error that wraps ErrNotReady with a safe reason.
	// It must not make a paid call.
	Ready(ctx context.Context) error
	// Call sends one request and returns the raw answer text.
	Call(ctx context.Context, req Request) (Response, error)
}

// ModelNamer is an optional interface of a Provider whose model name can differ
// from the llm.model setting.
//
// @created-by T011
type ModelNamer interface {
	// ModelName returns the model that a call with this setting records.
	ModelName(setting string) string
}

// ModelName returns the model name to record when no response names it: for a
// failed call and for the carder state. It is the setting itself for a provider
// that is not a ModelNamer.
//
// @created-by T011
func ModelName(p Provider, setting string) string {
	if namer, ok := p.(ModelNamer); ok {
		return namer.ModelName(setting)
	}
	return setting
}

// Request is one LLM call.
//
// @created-by T013
type Request struct {
	System  string        // system prompt, version PromptVersion
	Input   string        // <meta>...</meta><content>...</content>, already redacted
	Schema  []byte        // docs/design/card.schema.json, embedded
	Model   string        // llm.model as set by the user
	Timeout time.Duration // llm.timeout_s
}

// Response is the raw answer of one LLM call.
//
// @created-by T013
type Response struct {
	Text         string  // the answer; JSON expected, not yet validated
	Model        string  // model that answered; Request.Model when unknown
	TokensIn     int     // input tokens
	TokensOut    int     // output tokens
	CostUSD      float64 // cost reported by the provider
	CostReported bool    // false: the carder estimates from tokens and llm.price_*
}

// ErrNotReady marks a provider that cannot work: missing command, missing key
// or unknown provider name.
//
// @created-by T013
var ErrNotReady = errors.New("provider not ready")

// notReadyError wraps ErrNotReady with a safe reason.
type notReadyError struct {
	reason string
}

// Error returns the ErrNotReady text followed by the safe reason.
func (e *notReadyError) Error() string {
	return ErrNotReady.Error() + ": " + e.reason
}

// Unwrap lets errors.Is(err, ErrNotReady) succeed.
func (e *notReadyError) Unwrap() error { return ErrNotReady }

// NotReady returns an error that wraps ErrNotReady. The reason must be safe:
// no API key and no input text.
//
// @created-by T013
func NotReady(reason string) error {
	return &notReadyError{reason: reason}
}

// LimitError reports a usage or rate limit. RetryAt is zero when unknown.
//
// @created-by T013
type LimitError struct {
	RetryAt time.Time
}

// Error returns a fixed text; it never holds provider output.
func (e *LimitError) Error() string {
	if e.RetryAt.IsZero() {
		return "usage limit reached"
	}
	return "usage limit reached until " + e.RetryAt.UTC().Format(time.RFC3339)
}

// CallError reports a failed call. SafeMsg must not hold the API key or the
// input text.
//
// @created-by T013
type CallError struct {
	Kind    string
	SafeMsg string
}

// Error returns only "Kind: SafeMsg".
func (e *CallError) Error() string {
	return e.Kind + ": " + e.SafeMsg
}
