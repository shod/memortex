# Research: Panel (memortex-panel)

**Feature**: `specs/009-panel/spec.md` · **Date**: 2026-11-08

## R1. Page technology and htmx version

- **Decision**: Go `html/template` on the server and **htmx 2.0.11** (`htmx.min.js`, license 0BSD,
  npm `htmx.org` `latest` tag on 2026-11-08). The file is committed once to
  `internal/panel/web/static/htmx.min.js` with its version and SHA-256 in
  `internal/panel/web/static/VENDOR.md`, and is part of the program through `embed`.
- **Rationale**: `docs/design/panel-decision.md` chose html/template + htmx, and "start with 2.x"
  for plan 009. 2.x has more examples; 4.0.1 is the `next` tag and moved SSE into a separate
  extension. No build step, no node (FR-084).
- **Alternatives considered**: htmx 4.0.1 (new, fewer examples); `templ` (needs a code generation
  step; the decision says only when templates become many); React/Wails (second stack, rejected in
  the decision document).

## R2. Live updates to the browser (FR-021, FR-042, FR-054, FR-070, FR-071)

- **Decision**: One upstream event stream from the panel to the daemon (`apiclient.Events`), opened
  when the first browser subscriber connects and closed 30 s after the last one leaves. A hub fans
  the events out to each browser tab over the panel's own SSE route `GET /live`. The browser side
  is a small own script `live.js` (about 40 lines): `EventSource('/live')` and for each message
  `htmx.trigger(document.body, 'brain:' + name)`. Page parts reload themselves with
  `hx-get` + `hx-trigger="brain:card.created from:body"` (and the other names). On `dropped` or on
  an upstream reconnect the hub sends `brain:reload`, which every live part listens to. The hub
  sends only the event name and the small fields the pages need (card id, project, source), never
  card text.
- **Rationale**: No second vendored file (`htmx-ext-sse` 2.2.4 has no license field in npm
  metadata); the panel keeps the token (FR-003); each tab is independent.
- **Alternatives considered**: `htmx-ext-sse` (one more vendored file, license to confirm); polling
  (slower than 2 s or more load).

## R3. Login link and panel session (FR-005…FR-011, contract 008 panel-open.md)

- **Decision**:
  - The panel server keeps an **open secret** in memory and writes it to
    `<dataDir>/panel.secret` (atomic, mode 0600 on Linux) and its address to
    `<dataDir>/panel.json` (`{"addr":"127.0.0.1:47822","pid":…,"started_at":…}`) after it listens.
  - `memortex-panel open` reads both, calls `POST /_login-code` with `Authorization: Bearer <secret>`
    and gets a one-time code (32 random bytes, base64url), valid 60 s, single use.
  - The browser opens `http://127.0.0.1:<port>/login?c=<code>`. The server checks and burns the code,
    sets the cookie `brain_panel` (32 random bytes, `HttpOnly`, `SameSite=Strict`, `Path=/`, no
    `Domain`, session expiry 12 h in memory), and answers `303` to `/`.
  - Sessions and codes live only in memory, so a server stop ends all sessions (FR-011).
- **Rationale**: The code never reaches a log or the tray (the tray only runs `open`). The daemon
  token is not reused for the browser.
- **Alternatives considered**: reuse the daemon token for `open` (couples panel login to the daemon
  being set up; a token rotation would break open); pass the code on the command line of the
  server (visible in the process list).

## R4. Request guards (FR-008, FR-009, FR-010, SC-004)

- **Decision**: One middleware chain: (1) Host must be `127.0.0.1:<port>` or `localhost:<port>`,
  else 421; (2) for every route except `/login`, `/static/*` and `/_login-code`, a valid session
  cookie, else the "open from tray" page with status 401; (3) for every non-GET route: `Origin`
  must be `http://127.0.0.1:<port>` or `http://localhost:<port>`, or, when `Origin` is missing,
  `Sec-Fetch-Site` must be `same-origin`; else 403. `SameSite=Strict` is the second line.
  Response headers on every page: `Content-Security-Policy: default-src 'self'; script-src 'self';
  style-src 'self'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: no-referrer`, `Cache-Control: no-store`.
- **Rationale**: Stops DNS-rebinding, cross-site form posts and inline script injection; `no-store`
  and `no-referrer` keep the login code out of history leaks after the redirect.

## R5. Plain-text rendering (FR-080)

- **Decision**: `html/template` contextual escaping for all API text; no `template.HTML` from API
  data anywhere (an arch test greps for it). Long words wrap with CSS `overflow-wrap: anywhere`.
  Card text keeps line breaks with `white-space: pre-wrap`.

## R6. Process model (FR-005, FR-006, FR-012)

- **Decision**: Commands: `memortex-panel open` (default user command), `memortex-panel serve` (the
  server; the user can also run it in a terminal), `--version`. `open`:
  1. resolves the data folder (`config.Resolve`);
  2. if `panel.json` exists and `GET /_ping` on its address answers with the right secret, use it;
  3. else starts `memortex-panel serve` with the same overrides, detached and without a window
     (`platform.StartDetached` of feature 008), and waits up to 5 s for `panel.json` + `/_ping`;
  4. gets a login code and opens the URL with `platform.OpenURL` (new: Windows
     `rundll32.exe url.dll,FileProtocolHandler <url>`; Linux `xdg-open <url>`).
  `serve` takes `panel.lock` (`platform.AcquireLock`); a held lock → exit 4 "already running".
  `serve` stops after 60 min without a request and without a `/live` subscriber, on Ctrl+C, or on a
  stop signal; on stop it removes `panel.json` and `panel.secret`.
- **Rationale**: Mirrors the daemon (`run.lock`, `run.json`) and the tray contract.

## R7. Panel port (FR-004)

- **Decision**: New `config.toml` key `panel_port` (int, default **47822**, range 1024–65535), and
  flag `--port` on `serve`. Port in use → `serve` exits 1 with "port 47822 is in use; set
  panel_port in <config path>"; `open` shows the same line.
- **Rationale**: Same pattern as `api_port` (feature 007). Unknown config keys still fail, so the
  key must exist in `internal/config`.

## R8. Backend seam and tests without a browser (FR-091, SC-006)

- **Decision**: `internal/panel` uses a `Backend` interface (Status, Sources, Queue, Costs, Search,
  Cards, Card, Settings, UpdateSettings, Sync, Pause, Resume, Events, Rediscover) with an
  `apiBackend` over a mutex-guarded `*apiclient.Client`, the same shape as `internal/tui/backend.go`.
  Tests use `httptest.NewServer(panel.Handler(...))` with a fake backend and a cookie jar; HTML is
  checked with golden files (`internal/panel/testdata/*.golden`) and focused `strings.Contains`
  checks. An integration test runs the panel against `internal/api.New` with fake deps.
- **Alternatives considered**: share the TUI `Backend` type (it lives in `internal/tui`, which
  `panel` may not import; moving it to `apiclient` changes 014 for a small gain). The two
  interfaces stay small and separate; extract later if a third client appears (constitution VIII).

## R9. Project list and day grouping

- **Decision**: Same rule as TUI research R8/R9: projects from the first `/cards` page (limit 100)
  and from search and feed answers, sorted; type filter from the fixed card types; days in the
  server's local time zone (`time.Local`), which is the user's machine. The 15-line grouping helper
  is written again in `internal/panel/feed.go` (no shared package for one helper, R8).

## R10. Daemon not available (FR-072)

- **Decision**: Every page handler maps `apiclient.ErrNotRunning` / transport errors to a banner
  "The daemon is not running. Start it with `memortex run` or from the tray." and renders the
  last good view model from a small per-page cache, marked "possibly old". `ErrUnauthorized` →
  `Rediscover` once and retry. The hub retries the upstream stream with 1, 2, 4, 8, 15 s and sends
  `brain:reload` after it reconnects; the banner part reloads every 5 s while shown.

## R11. Settings form (FR-060…FR-062)

- **Decision**: Inputs by `SettingDTO.type`: `int`/`float` → number input with `min`/`max`;
  `enum` → select; `text` → text input; `bool` → checkbox. Save compares with the shown values and
  sends only changed keys (`PATCH /settings`); "reset" puts the default value in the field. A 422
  answer maps `fields` to messages under each input; the form keeps the entered values.

## R12. Logging

- **Decision**: `serve` writes `<dataDir>/logs/memortex-panel.log` (`internal/logging`, rotation) with
  method, route pattern (not the raw path or query), status and duration only. Never the query,
  card text, cookie, login code, secret or daemon token (FR-082).
