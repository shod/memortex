# Code Review: Phase 2

**Date**: 2026-11-09
**Feature**: specs/009-panel
**Scope**: git diff 009-panel...HEAD (T005–T014, commits 482b8bf..81e30dc)
**Files reviewed**: 34 (17 Go source and test files, 15 test fixtures, 1 template, 1 CSS file, `.go-arch-lint.yml`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 2 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] renderer clones a template that may already have executed

- **Category**: Correctness
- **File**: `internal/panel/render.go:93` (also `internal/panel/render.go:83`, `internal/panel/render.go:113`)
- **Problem**: `page("")` returns `r.base` itself, and `render` executes it. `page(file)` later calls
  `r.base.Clone()`. `html/template` refuses this: `Clone` returns
  `html/template: cannot Clone "base" after it has executed` (checked with a small Go program).
  `Handler` already renders `/` with the bare layout (`internal/panel/handler.go:72`). After the
  first bare-layout render (or a `status-banner` part rendered from `r.base`), every page file that
  is not yet in `r.pages` answers 500 "page error". No route in this phase uses a page file, so the
  bug is not visible yet. It will break Phase 3 (T019 summary page and `/parts/*`). A concurrent
  `Execute` and `Clone` on `r.base` is also a data race.
- **Recommendation**: Never execute `r.base`. Keep it as an unexecuted master and clone it for the
  bare layout too (cache the clone like the page sets), or parse all page files once in
  `newRenderer`. Add a test that renders the bare layout first and then a page file.

### [INFO] Backend does not find a daemon that starts after the panel

- **Category**: Correctness
- **File**: `internal/panel/backend.go:91`
- **Problem**: Possible. `newAPIBackend` tries discovery once. When the daemon is not running, the
  client stays nil and `current()` returns the old `ErrNotRunning` until someone calls
  `Rediscover`. Research R10 calls `Rediscover` only on `ErrUnauthorized`. A daemon that starts
  later, or restarts on a new port (connection refused, not 401), stays invisible to the panel.
- **Recommendation**: In T019 (`views.go`), call `Rediscover` also on `ErrNotRunning` and on
  transport errors (rate-limited, for example once per request or every few seconds), or let
  `current()` retry discovery when the client is nil.

### [INFO] Every listen error reports "port is in use"

- **Category**: Correctness
- **File**: `internal/panel/serve.go:165`
- **Problem**: Any `Listen` error (for example a permission or address error) gives
  "port <n> is in use; set panel_port in <config path>". The real cause is lost.
- **Recommendation**: Use the contract message only for `EADDRINUSE` (`errors.Is(err,
  syscall.EADDRINUSE)` or the Windows `WSAEADDRINUSE`), and print the error for other cases.

### [INFO] htmx defaults conflict with the CSP and with no-store

- **Category**: Security
- **File**: `internal/panel/web/templates/layout.html:9`
- **Problem**: Possible. htmx 2.0.11 defaults are `includeIndicatorStyles: true` (htmx injects an
  inline `<style>`, which `style-src 'self'` blocks and the browser reports as a CSP error) and
  `historyEnabled: true` with `historyCacheSize: 10` (with `hx-boost` htmx saves page HTML,
  including card text, in `localStorage`). The second one works against `Cache-Control: no-store`.
- **Recommendation**: Add `<meta name="htmx-config" content='{"includeIndicatorStyles":false,"historyCacheSize":0,"allowEval":false}'>`
  to the layout head, or set the same values in `live.js` (T020).

### [INFO] Unauthenticated requests reset the idle timer

- **Category**: Security
- **File**: `internal/panel/serve.go:295`
- **Problem**: `withActivity` wraps `Guard`, so `act.Touch()` runs also for requests that the guard
  refuses (421 foreign Host, 401 no session). Any local process or a DNS-rebinding page can keep
  the panel running forever, against the 60 min idle stop (FR-004). Impact is low: the panel
  stays on loopback.
- **Recommendation**: Touch only when the guard passes (for example call `Touch` inside `Guard`
  after the checks, or count only status codes below 400).

### [INFO] Request log content has no test

- **Category**: Test quality
- **File**: `internal/panel/serve.go:307`
- **Problem**: T013 and research R12 require that `memortex-panel.log` holds only method, route
  pattern, status and duration (FR-082). No test in this phase reads the log file, so a later
  change that logs `r.URL` or a query would pass. T037 plans a wider secret test later.
- **Recommendation**: Add a small test that sends `GET /login?c=<code>` and `GET /search?q=<text>`
  through `withActivity` and checks that the log has the route pattern and neither the code nor
  the query.

## Positives

- Auth follows the data model closely: 32-byte base64url codes and sessions, constant-time
  compares, single-use codes with a 60 s limit (the exact 60 s edge has its own test), 16/32 caps,
  and a sweep.
- `Guard` follows the contract order (Host 421, session 401, Origin 403) and sets the security
  headers before any answer, including 421 and 401; static files override only `Cache-Control`.
- `serve` writes `panel.secret` before `panel.json` with an atomic temp-file rename and mode 0600,
  removes both files on every exit path, and logs `r.Pattern` instead of the raw path.
- Tests are behavior tests with a fake clock and an unbuffered tick channel, so idle-stop tests
  are deterministic; test secrets are built at run time, which keeps the secret scanner quiet.
- `panel_port` validation, defaults and the "must differ from api_port" rule match
  `contracts/config-delta.md`, with Windows path tests.
- The `TestNoRawTemplateHTML` guard (R5) and the escaping test (FR-080) are in place before any
  page renders user data.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/009-panel/reviews/phase-2-workflow-kit-review.md
