# Contract: `POST /shutdown` (change to the 007 local API)

Adds one row to `specs/007-local-api/contracts/http-api.md`. Research: R2, R8. Spec: FR-025.

| Method | Path | Inputs | Answer | Errors |
|---|---|---|---|---|
| POST | `/shutdown` | — (body ignored) | 202 `{"stopping": true}` | 503 `unavailable` when the daemon has no stopper |

## Rules

- The route uses the same access checks as every route (token, loopback host, no CORS;
  `specs/007-local-api/contracts/access.md`). Without a valid token → 401, and the daemon does not
  stop.
- Other methods on `/shutdown` → 405 with `Allow: POST`.
- The server writes and flushes the 202 answer first, then calls `Deps.Stopper.RequestStop("api")`.
- `RequestStop` starts the same clean stop as the first stop signal (feature 002 FR-018; feature 007
  FR-044): open event streams end, the API stops, jobs end within `shutdown_timeout` (default 10 s),
  the lock is released, the exit code is 0.
- A second `POST /shutdown` while the stop runs → 202 again (or a transport error when the listener
  is already closed); it never starts a second stop and never forces a stop.
- The request log line has the route and status only.
- The daemon log has one line `stop requested` with `reason=api`.

## Go surface

```go
// internal/api
type Stopper interface{ RequestStop(reason string) }
// Deps.Stopper Stopper // nil → 503 unavailable

// internal/apiproto
type ShutdownAnswer struct{ Stopping bool `json:"stopping"` }

// internal/apiclient
func (c *Client) Shutdown(ctx context.Context) (apiproto.ShutdownAnswer, error)
```

## Example

```http
POST /shutdown HTTP/1.1
Host: 127.0.0.1:47321
Authorization: Bearer <token>

HTTP/1.1 202 Accepted
Content-Type: application/json; charset=utf-8

{"stopping":true}
```
