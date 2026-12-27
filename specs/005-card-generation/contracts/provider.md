# Contract: LLM provider

- **Package**: `internal/carder`
- **Implementations**: `internal/carder/claudecli`, `internal/carder/anthropicapi`
- **Spec**: FR-014–FR-017, FR-013a

## Interface

```go
// Provider makes one LLM call. Implementations must be safe for one caller at a time.
type Provider interface {
    // Name returns the setting value: "claude-cli" or "anthropic-api".
    Name() string
    // Ready returns nil, or an error that wraps ErrNotReady with a safe reason.
    // It must not make a paid call.
    Ready(ctx context.Context) error
    // Call sends one request and returns the raw answer text.
    Call(ctx context.Context, req Request) (Response, error)
}

type Request struct {
    System  string        // system prompt (prompt design §2), version PromptVersion
    Input   string        // <meta>…</meta><content>…</content>, already redacted
    Schema  []byte        // docs/design/card.schema.json, embedded
    Model   string        // llm.model as set by the user
    Timeout time.Duration // llm.timeout_s
}

type Response struct {
    Text         string  // the answer; JSON expected, not yet validated
    Model        string  // model that answered; Request.Model when unknown
    TokensIn     int
    TokensOut    int
    CostUSD      float64
    CostReported bool    // false: the carder estimates from tokens and llm.price_*
}
```

## Errors

| Error | Meaning | Carder action |
|---|---|---|
| wraps `ErrNotReady` | missing command, missing key, unknown provider name | state `not_ready`, no batch work, one log record (FR-017) |
| `*LimitError{RetryAt}` | usage or rate limit | segments back to `pending`, pause until `RetryAt` (1 h if zero), state `paused_limit` (FR-013a) |
| `*CallError{Kind, SafeMsg}` | timeout, network, 4xx/5xx, unreadable output | failed attempt with backoff (FR-013) |
| `context.Canceled` | daemon stop | no write; the stop requeue returns the segments to `pending` |

`SafeMsg` and all error texts must not hold the API key or the input text. The carder redacts and
cuts them to 500 characters before any write (research R15).

## `claude-cli`

- Command: `claude -p --output-format json --model <Model> --system-prompt <System>
  --json-schema <Schema> --tools "" --no-session-persistence --setting-sources ""
  --strict-mcp-config --disable-slash-commands`; `Input` on stdin; working folder
  `config.LLMWorkDir(dataDir)` (created if missing); killed at `Timeout`.
- Output mapping: `structured_output` (else `result`) → `Text`; `total_cost_usd` → `CostUSD`,
  `CostReported = true`; `usage.input_tokens + cache tokens` → `TokensIn`; `usage.output_tokens` →
  `TokensOut`; the first key of `modelUsage` → `Model`.
- `is_error: true` with a usage-limit text → `LimitError` (reset time parsed when present). Other
  `is_error: true` → `CallError{Kind: "provider"}`. Exit code ≠ 0 without JSON → `CallError{Kind:
  "exit"}`.
- Fixtures: `internal/carder/claudecli/testdata/*.json` — success, structured output, usage limit,
  error, broken JSON. Tests use a fake command (a test binary), never the real CLI.

## `anthropic-api`

- SDK: `github.com/anthropics/anthropic-sdk-go/v2`, `client.Messages.New`, structured output with
  `Schema`, `MaxTokens: 4096`, effort `low`, `option.WithMaxRetries(1)`.
- Model: `haiku` → `claude-haiku-5-5`; other values unchanged.
- Key: `ANTHROPIC_API_KEY` only. `Ready` fails with `ErrNotReady("ANTHROPIC_API_KEY is not set")`.
- Errors: HTTP 429 or 529 → `LimitError{RetryAt: now + retry-after}`; other API errors →
  `CallError{Kind: "http_<status>"}`; network → `CallError{Kind: "network"}`; `stop_reason:
  "refusal"` or `"max_tokens"` → `CallError{Kind: <stop_reason>}`.
- Cost: `CostReported = false`; the carder computes it (research R6).
- Tests: `httptest.Server` with recorded answers, set through `option.WithBaseURL`.

## Adding a provider

A new provider implements this interface, adds its name to the `llm.provider` values and registers
in `carder.NewProvider(name, deps)`. No change in `internal/queue` or `internal/store` is needed.
