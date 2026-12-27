# Contract: Access, discovery and limits

## Address

- The daemon listens on `127.0.0.1:<api_port>` only. `api_port` comes from `config.toml`
  (default `47821`; `0` turns the API off). There is no flag or env override in this feature.
- After a successful listen the daemon writes `"api_addr": "127.0.0.1:<port>"` into `run.json`.
- Clients find the address in `run.json` in the data folder. No `api_addr` → the API is not
  available; the client reads `memortex status` for the reason.

## Token

- File: `<config folder>/api.token` (Windows: `%APPDATA%\memortex\api.token`).
- Format: one line, 43 base64url characters (32 random bytes), optional trailing newline.
- The daemon creates the file when it is missing or empty after trim. It never changes an existing
  non-empty token. Rotation: delete the file, restart the daemon.
- Permissions: mode 0600 on Linux; on Windows the file inherits the user-only ACL of the profile
  folder.
- If the file cannot be read or written, the API does not start; `status` shows
  `api: failed (token_error)`; collection and MCP keep working.

## Request checks (in this order)

| # | Check | Failure |
|---|---|---|
| 1 | `Host` is `127.0.0.1:<port>` or `localhost:<port>` | 421 `misdirected_host` |
| 2 | No `Origin` header | 403 `forbidden_origin` |
| 3 | `Authorization: Bearer <token>`, constant-time compare | 401 `unauthorized` + `WWW-Authenticate: Bearer` |
| 4 | Body ≤ 64 KB; `q` ≤ 1 000 characters; URL ≤ 4 KB | 413 `too_large` |

- The API never writes `Access-Control-*` headers. `OPTIONS` → 405.
- Failed checks return no data. The answer body is the error object only.

## Logging

- One `debug` line per request: method, route pattern, status, duration. No token, header values,
  query string or body.
- 401, 403 and 421 log one `warn` line per code per minute at most.

## Timeouts

- `ReadHeaderTimeout` 5 s, `ReadTimeout` 10 s, `IdleTimeout` 60 s. No `WriteTimeout` on `/events`
  (it uses per-write deadlines); 30 s on other endpoints.
