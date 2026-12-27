# Contract: panel HTTP routes

Base: `http://127.0.0.1:<panel port>`. Research: R3, R4, R5, R10, R11. Data: [../data-model.md](../data-model.md).

## Guards (every route, in this order)

1. Host is `127.0.0.1:<port>` or `localhost:<port>` → else 421.
2. Session cookie `brain_panel` valid → else page "Open the panel from the tray or run
   `memortex-panel open`." with 401 (not for routes marked *open* below).
3. Non-GET: `Origin` is the panel origin, or no `Origin` (or `Origin: null`, which Edge and Chrome send for a plain form POST under `Referrer-Policy: no-referrer`) and `Sec-Fetch-Site: same-origin` → else
   403.

Headers on every answer: `Content-Security-Policy: default-src 'self'; script-src 'self';
style-src 'self'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`,
`Referrer-Policy: no-referrer`, `Cache-Control: no-store`.

## Routes

| Method | Path | Auth | Answer |
|--------|------|------|--------|
| GET | `/login?c=<code>` | *open* | valid code → set cookie, 303 `/`; else 401 page "This link is no longer valid. Open the panel from the tray again." |
| POST | `/_login-code` | *open*, Bearer `panel.secret` | 200 `{"code":"…"}`; wrong secret 401 |
| GET | `/_ping` | *open*, Bearer `panel.secret` | 204 |
| GET | `/static/*` | *open* | embedded `.js`, `.css` and `fonts/*.woff2` files (`Content-Type: font/woff2` for fonts), `Cache-Control: max-age=86400`; other extensions → 404 |
| GET | `/` | session | summary page |
| GET | `/search?q=&project=&type=&from=&to=&limit=` | session | search page; `HX-Request` → result list partial |
| GET | `/cards/{id}` | session | card page; unknown → 404 page "Card not found" |
| GET | `/feed?project=&cursor=` | session | feed page; with `cursor` + `HX-Request` → next page partial |
| GET | `/sources` | session | sources page |
| GET | `/queue` | session | queue and cost page |
| GET | `/settings` | session | settings form |
| POST | `/settings` | session | changed keys → `PATCH /settings`; 303 `/settings?saved=1`, or 422 page with field messages; no change → page "No changes"; 503 page with the banner when the daemon is down; 502 page with a fixed notice for other daemon errors; the entered values stay |
| POST | `/sync` | session | form `source` (empty = all) → `POST /sync`; 303 `/sources` (HX → sources partial); 409 paused → message |
| POST | `/pause` | session | `POST /sync/pause`; 303 `/sources` |
| POST | `/resume` | session | `POST /sync/resume`; 303 `/sources` |
| GET | `/live` | session | `text/event-stream`, see [live.md](live.md) |
| GET | `/parts/{name}` | session | partials for live reload: `summary-sources`, `summary-cards`, `summary-cost`, `feed-top`, `sources-list`, `queue-counts`, `cost`, `status-banner`, `side-status` |

Unknown path → 404 page. Wrong method → 405 with `Allow`.

## Daemon not available

Any page: banner "The daemon is not running. Start it with `memortex run` or from the tray."
plus the cached view marked "possibly old"; no cache → empty page with the banner. Status code 200
(the panel works; the daemon does not).
