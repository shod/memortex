# Contract: `internal/tui` backend seam

The only way the TUI reaches the daemon (spec FR-002, research R4). The production implementation
wraps `internal/apiclient` (contract: `specs/007-local-api/contracts/client.md`). Tests use a fake.

```go
// Backend is what the screens need from the local API.
type Backend interface {
    // Rediscover reads run.json and api.token again and builds a new client.
    // It returns apiclient.ErrNotRunning when the files are missing.
    Rediscover() error

    Status(ctx context.Context) (apiproto.Status, error)
    Search(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error)
    Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error)
    Card(ctx context.Context, id int64) (apiproto.FullCard, error)

    // Events opens the event stream. The channel closes when the stream ends;
    // then Err tells why.
    Events(ctx context.Context) (EventStream, error)

    // Paths returns the run.json and api.token paths for user messages.
    Paths() (runInfo, token string)
}

type EventStream interface {
    C() <-chan apiproto.Event
    Err() error
    Close()
}
```

## Rules

- Errors keep the `apiclient` sentinels (`ErrNotRunning`, `ErrUnauthorized`) and
  `*apiproto.APIError`, so `Update` can tell the cases apart with `errors.Is` / `errors.As`.
- No method returns or logs the token. `Paths` returns paths only.
- Every call takes a `context`; the model cancels the context of a search or feed load that a newer
  request replaces (R7) and all contexts on quit.
- The production backend is safe for calls from several `tea.Cmd` goroutines at once; `Rediscover`
  swaps the client under a mutex.
- The fake backend in tests records calls and returns scripted answers and events; it lives in
  `internal/tui/tui_test` helpers, not in production code.

## Architecture rule (`.go-arch-lint.yml`)

```yaml
components:
  tui: { in: internal/tui/** }   # memortex-tui: Bubble Tea model, screens, backend over apiclient
deps:
  cmd:
    mayDependOn: [app, tui]
  tui:
    mayDependOn: [apiclient, apiproto]   # config and version are common components
```
