# Contract: `internal/apiclient`

The shared Go client for `memortex-tui` (014), `memortex-tray` (008) and `memortex-panel` (009). It imports
only `internal/apiproto`, `internal/config` and the standard library.

```go
// Discover finds the API address and token like the daemon finds its paths:
// flags/env overrides in o, then defaults. It reads run.json and api.token.
func Discover(o config.Overrides, env func(string) string) (Endpoint, error)

type Endpoint struct {
    Addr  string // "127.0.0.1:47821"
    Token string // never printed by String()
}

func New(ep Endpoint, opts ...Option) *Client
func WithHTTPClient(*http.Client) Option
func WithTimeout(time.Duration) Option   // default 5 s for non-stream calls

func (c *Client) Status(ctx) (apiproto.Status, error)
func (c *Client) Search(ctx, apiproto.SearchParams) (apiproto.SearchAnswer, error)
func (c *Client) Cards(ctx, apiproto.CardParams) (apiproto.CardPage, error)
func (c *Client) Card(ctx, id int64) (apiproto.FullCard, error)
func (c *Client) Graph(ctx, cardID int64) (apiproto.Graph, error)
func (c *Client) Sources(ctx) ([]apiproto.Source, error)
func (c *Client) Queue(ctx) (apiproto.QueueSummary, error)
func (c *Client) Costs(ctx) (apiproto.CostSummary, error)
func (c *Client) Settings(ctx) ([]apiproto.Setting, error)
func (c *Client) UpdateSettings(ctx, map[string]any) ([]apiproto.Setting, error)
func (c *Client) Sync(ctx, source string) (apiproto.SyncAnswer, error) // "" = all
func (c *Client) Pause(ctx) (apiproto.SyncAnswer, error)
func (c *Client) Resume(ctx) (apiproto.SyncAnswer, error)

// Events opens /events. The channel closes when ctx ends or the stream breaks;
// then Err() tells why. The client does not reconnect by itself.
func (c *Client) Events(ctx) (*Stream, error)
func (s *Stream) C() <-chan apiproto.Event
func (s *Stream) Err() error
```

## Errors

- `ErrNotRunning` — `run.json` missing or no `api_addr`, or connection refused.
- `ErrUnauthorized` — 401 (token changed; call `Discover` again).
- `*apiproto.APIError` — any other error body (`Code`, `Message`, `Fields`).
- Errors never contain the token.

## Rules

- Every request sets `Authorization: Bearer <token>` and never sets `Origin`.
- Unknown JSON fields and unknown event names are ignored (forward compatible).
- `Stream` treats 45 s without any frame (3 missed pings) as a broken stream.
