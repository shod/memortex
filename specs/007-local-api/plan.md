# Implementation Plan: Local API

**Branch**: `007-local-api` | **Date**: 2026-11-07 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/007-local-api/spec.md`

## Summary

Add a local HTTP API to the `run` daemon. The new package `internal/api` serves JSON endpoints
(`/status`, `/search`, `/cards`, `/cards/{id}`, `/graph`, `/sources`, `/queue`, `/costs`,
`/settings`, `/sync`) and the Server-Sent Events stream `/events` on `127.0.0.1` with the standard
library `net/http` only (research R1). A middleware chain checks the `Host` header, refuses any
`Origin` header, checks the bearer token in constant time, limits body size and logs only endpoint,
code and duration (R3–R5). The token lives in `api.token` next to `config.toml`; the daemon creates
it on the first start (R2). The actual address goes into `run.json`, so clients find the port (R6).

Events come from three places that the daemon already has: the scheduler (new event option:
`sync.started`, `sync.finished`, `segment.queued`), the carder (existing `Emitter`: `card.created`,
`budget.exhausted`) and the store (new warning hook: `format.warning`, `retention.warning`). An
in-process hub fans them out to at most 16 streams; a slow stream drops events and gets a `dropped`
marker (R7, R8).

The user pause is the store setting `daemon.paused`; the scheduler and the carder check it before
new work (R9). `/settings` uses one registry of user settings with types and ranges, the same ranges
that the carder, search and collector readers use (R10). New read-only store queries back `/cards`,
`/graph`, `/queue` and `/costs` (R11). Two new leaf packages, `internal/apiproto` (wire types) and
`internal/apiclient` (the shared client for features 008, 009 and 014), keep clients away from the
store (R12). No schema migration. Details: [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: standard library only: `net/http` (Go 1.22+ method and path patterns),
`net/http/httptest`, `crypto/rand`, `crypto/subtle`, `encoding/json`, `encoding/base64`; internal
`store`, `search`, `queue`, `config`, `app/scheduler`, `carder`. No new third-party module (R1)

**Storage**: SQLite through `internal/store`, schema unchanged (no migration). New read queries
(card pages, card graph, queue summary, cost summary), one warning hook, one setting key
`daemon.paused` in the existing `settings` table ([data-model.md](data-model.md))

**Testing**: `go test`; handler tests with `httptest` against a real temporary store; table tests
for the auth, host and origin middleware; golden JSON answers in `internal/api/testdata/`; hub tests
with a fake clock (fan-out, drop marker, subscriber cap, keep-alive); client tests against an
`httptest.Server` running the real handler; one end-to-end test that starts `memortex run`,
reads `run.json` and `api.token`, and calls `/status` and `/events` through `apiclient`; a
concurrency test with the daemon writer and 1 000 API calls (SC-006); a secret test over the log and
all answers (SC-007); a p95 search test at 10 000 cards (SC-001, skipped in CI like the other perf
tests)

**Target Platform**: Windows 11 (primary), Linux (CI)

**Project Type**: packages inside the single Go binary `memortex` plus a client library for the
future `memortex-tui`, `memortex-tray` and `memortex-panel` commands

**Performance Goals**: `/search` ≤ 150 ms p95 at 10 000 cards (SC-001); event delivery ≤ 1 s p95
(SC-002); other read endpoints ≤ 50 ms at 10 000 cards; control effects visible in ≤ 2 s (SC-005)

**Constraints**: listen on `127.0.0.1` only; `CGO_ENABLED=0` (NFR-04); idle daemon ≤ 100 MB RAM and
< 1 % CPU with 3 open streams (SC-004, NFR-03); API reads never block the writer (NFR-05); no
token, body or query text in logs (FR-006); shutdown within `shutdown_timeout` (FR-044)

**Scale/Scope**: 1 user, 1–3 clients, ≤ 16 open streams; 10 000+ cards; 11 endpoints, 7 event
names

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | How the plan meets it |
|---|---|---|
| I. Local-first | PASS | Listener bound to `127.0.0.1` only (R3); no outbound call; token and address stay in local files |
| II. Secrets never cross | PASS | Answers carry only stored text that `internal/redact` masked before the database; the request log has no body, query or token (R5); SC-007 test over log and answers |
| III. Cheap by design | PASS | No LLM call in any endpoint; `/search` reuses `internal/search` |
| IV. Single writer | PASS | The API runs inside the `run` daemon, the only writer; only `/settings` and `/sync` write, through the daemon's store handle; read endpoints use read-only queries (R11) |
| V. Quality gates | PASS | `mise run check` per task. `.go-arch-lint.yml` gets two new components (`apiproto`, `apiclient`) and `api` may also depend on `apiproto` (R12). New components are not exceptions: no rule is disabled |
| VI. Test-first core logic | PASS | Auth middleware, token file, event hub and settings validation are written as failing tests first |
| VII. Spec-driven | PASS | Spec Traceability filled; contracts in [contracts/](contracts/); `status` CLI contract of 002 gains the `api` and `paused` fields (contracts/status-delta.md) |
| VIII. Simplicity, few deps | PASS | Standard library only (R1). No router, no SSE library, no OpenAPI generator. The hub is one type; no abstraction without two users (the scheduler and the carder emit through the same func type) |
| IX. Tolerant to drift | PASS | Bad query parameters are a 400 answer, never a crash; a failing API listener does not stop collection (FR-008, R13) |
| X. Windows-first | PASS | Token file under `%APPDATA%\memortex\`, protected by the user profile ACL on Windows and mode 0600 on Linux (R2); tests run on both |

**Constitution note (not a violation)**: the "Technical Constraints" section still says the tray
and panel are a Wails v3 app. PRD §3.8 and `docs/design/panel-decision.md` replaced that with pure
Go clients. This feature serves both designs the same way; the constitution text needs a PATCH
amendment in a separate change (see research R14).

**Post-design re-check (after Phase 1)**: PASS. No new module, no schema change. The main risks are
SSE behavior behind `http.Server.Shutdown` (long-lived streams) and the drop policy; both have
tests (R7, R13).

## Project Structure

### Documentation (this feature)

```text
specs/007-local-api/
├── plan.md              # This file
├── research.md          # Phase 0: decisions R1–R14
├── data-model.md        # Phase 1: wire types, settings registry, pause, events, store rows
├── quickstart.md        # Phase 1: validation guide
├── contracts/
│   ├── http-api.md      # endpoints, methods, inputs, answers, errors
│   ├── events.md        # /events stream: format, names, fields, keep-alive, drops
│   ├── access.md        # token file, address discovery, host/origin rules, limits
│   ├── client.md        # internal/apiclient public API
│   ├── store-api.md     # new store methods and hooks
│   └── status-delta.md  # changes to the status command and config file
├── checklists/
│   └── requirements.md
└── tasks.md             # Phase 2 output (/speckit-tasks)
```

### Source Code (repository root)

```text
internal/
├── apiproto/                  # NEW component (leaf): JSON wire types, event names, error codes
│   ├── types.go               # StatusDTO, ShortCard, FullCard, CardPage, Graph, ...
│   ├── events.go              # event names and payloads
│   └── errors.go              # error codes and the error body
├── api/                       # NEW package (component `api` already declared)
│   ├── server.go              # New(deps, opts) *Server; Serve(ctx, ln); Shutdown
│   ├── middleware.go          # host check, origin refusal, bearer auth, body limit, request log
│   ├── token.go               # LoadOrCreateToken(path)
│   ├── hub.go                 # event hub: Publish, Subscribe, drop counters, cap
│   ├── sse.go                 # /events handler, keep-alive
│   ├── handlers_read.go       # status, search, cards, card, graph, sources, queue, costs
│   ├── handlers_control.go    # sync, pause, settings
│   ├── settings.go            # user settings registry and validation
│   ├── deps.go                # interfaces the daemon injects (StatusSource, Syncer, Pauser)
│   ├── *_test.go
│   └── testdata/              # golden JSON answers
├── apiclient/                 # NEW component: shared client for memortex-tui/tray/panel
│   ├── client.go              # New(addr, token); Discover(cfg paths); one method per endpoint
│   ├── events.go              # Events(ctx) stream reader with reconnect hint
│   └── *_test.go
├── store/
│   ├── apiread.go             # NEW: CardPage, CardGraph, QueueSummary, CostSummary
│   ├── warnings.go            # CHANGED: warning hook (new warning → callback)
│   └── *_test.go
├── app/scheduler/scheduler.go # CHANGED: WithEvents, WithPaused, TriggerSources (sync with a report)
├── carder/carder.go, batch.go # CHANGED: WithPaused; state "paused_user"; FR-031 event fields
├── config/
│   ├── config.go              # CHANGED: api_port key (default 47821, 0 = API off)
│   └── paths.go               # CHANGED: TokenPath(configPath)
└── app/
    ├── api.go                 # NEW: build api.Server, wire hub, status source, syncer, pauser
    ├── run.go                 # CHANGED: start/stop the API with the lifecycle
    ├── runinfo.go             # CHANGED: RunInfo.APIAddr
    └── status.go              # CHANGED: api state and paused flag in the report
.go-arch-lint.yml              # CHANGED: components apiproto, apiclient; api → apiproto
docs/design/architecture.md    # CHANGED: local API section, event flow
```

**Structure Decision**: The server goes into `internal/api` (component declared in
`.go-arch-lint.yml` with `search`, `store`, `queue`). Wire types go into a new leaf component
`apiproto` so that the server and the client share them without the client importing `store`. The
client goes into a new component `apiclient` that may depend only on `apiproto` and `config`
(`config` is a common component). `internal/app` wires the server into the daemon and implements the
small interfaces in `api/deps.go`, so `api` never imports `app`.

## Complexity Tracking

No violations. Two new architecture components (`apiproto`, `apiclient`) follow the AGENTS.md rule
"a new package gets a component there first"; they add rules and remove none.
