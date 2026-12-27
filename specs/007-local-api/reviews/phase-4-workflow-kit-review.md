# Code Review: Phase 4 (US2 - A client finds and reads cards)

**Date**: 2026-11-07
**Feature**: specs/007-local-api
**Scope**: git diff 007-local-api...HEAD (T017-T022 and the extra fix 49448ec `fix(phase-4): pass the store to the daemon API`, reviewed as part of US2)
**Files reviewed**: 14
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Tests: `go test ./internal/api/... ./internal/apiclient/... ./internal/store/... ./internal/app/...` pass.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 1 | 1 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Read endpoints share the single-connection write handle of the daemon

- **Category**: Performance
- **File**: `internal/app/api.go:115`
- **Problem**: The fix 49448ec passes the daemon `ReadWrite` store to the API. That store has `db.SetMaxOpenConns(1)` (`internal/store/store.go:203`). Every `/search`, `/cards`, `/cards/{id}` and `/graph` call waits for the same single connection that the collector, the carder and the scheduler use for writes, and every API read also delays those writes. This works against FR-019 ("work while the daemon writes"), SC-001 (150 ms p95 for `/search`) and SC-006 (1,000 writes + 1,000 API calls, 0 failures). A long write transaction can push a client call past the 5 s client timeout. plan.md (Constitution IV row) says "read endpoints use read-only queries", and a `ReadOnly` store has a connection pool (`readOnlyConns`), WAL readers do not block the writer. The comment at `internal/app/api.go:80` documents the choice only for the shutdown order.
- **Recommendation**: Open a separate `store.ReadOnly` handle for the read handlers (close it after the API stops), or record the shared-handle decision in research.md with a check against SC-006. Add a concurrency test (writes + API reads) when SC-006 gets its test.

### [WARNING] Wrong requirement IDs in `@spec` tags of the new read code

- **Category**: Spec compliance
- **File**: `internal/api/handlers_read.go:75`
- **Problem**: `handleSearch`, `handleCards`, `handleCard`, `handleGraph` (lines 75, 122, 158, 201) and the store types and methods in `internal/store/apiread.go` (lines 19, 32, 41, 50, 64, 120) carry `@spec FR-002`. In spec.md, FR-002 is the API port and address rule. The read endpoints are FR-011 (`/search`), FR-012, FR-013 (`/cards`), FR-014 (`/cards/{id}`), FR-015 (`/graph`) and FR-019. The tags break traceability from code to the spec.
- **Recommendation**: Change the tags to FR-011/FR-012 (search), FR-013 (cards, CardPage), FR-014 (card), FR-015 (graph, CardGraph), and FR-019 where the code is read-only.

### [INFO] `/cards/{id}` silently drops malformed atoms, `get_card` logs them

- **Category**: Spec compliance
- **File**: `internal/api/handlers_read.go:265`
- **Problem**: FR-014 asks for the same fields as `get_card`. `decodeAtoms` here returns an empty list on bad `atoms_json` without a log line, while `internal/mcpserver/tools.go` (`parseAtoms`) logs the card id. Also a possible difference: the API decodes the JSON directly and does not reuse the MCP atom validation, so the two outputs can differ for unusual atoms.
- **Recommendation**: Log the card id (no text) on a decode failure, or share one atom decoder between `internal/mcpserver` and `internal/api` if the architecture rules allow it.

### [INFO] `/graph` loses the direction of a card link

- **Category**: Correctness
- **File**: `internal/api/handlers_read.go:232`
- **Problem**: `CardGraph` reads links in both directions (`internal/store/apiread.go:137-139`), and the handler always writes the edge as `center → other`. For directed kinds such as `supersedes` or `fixes`, an incoming link is shown as outgoing, so the client can show "A supersedes B" when B supersedes A. Possible problem: FR-015 does not define direction.
- **Recommendation**: Return the stored direction from `CardGraph` (src/dst) and build the edge with it, or document in data-model.md that graph edges have no direction.

### [INFO] `CardGraph` runs three queries, T020 asks for single queries

- **Category**: Performance
- **File**: `internal/store/apiread.go:123`
- **Problem**: T020 says "single queries". `CardGraph` runs one query for the card, one for entities (`cardEntities`) and one for the links. It is not N+1 and the cost is small, but it differs from the task text. With the single shared connection (see the WARNING above), each extra query is one more wait.
- **Recommendation**: Accept and note it in tasks.md, or keep as is; no change is needed for correctness.

### [INFO] No test for the namespace of `/cards/{id}`, `/graph` and linked cards

- **Category**: Test quality
- **File**: `internal/store/apiread.go:142`
- **Problem**: `/search` and `/cards` serve only the `personal` namespace, but `CardGraph` (card and linked cards) and `CardDetail` do not filter by namespace. Today only `personal` exists (PRD: `namespace=work` comes later), so this is a possible future leak between namespaces, and no test pins the intended behavior.
- **Recommendation**: Decide the rule now (filter or not) and add one test, so the `work` namespace feature does not change it by accident.

### [INFO] Card-to-wire mapping is duplicated with `internal/mcpserver`

- **Category**: Maintainability
- **File**: `internal/api/handlers_read.go:245`
- **Problem**: `entityLabel`, `decodeAtoms` and the FullCard assembly repeat the logic of `getCardTool` in `internal/mcpserver/tools.go`. Two copies can drift, which works against FR-014 ("same fields as get_card").
- **Recommendation**: Keep for now; if a third user appears, move the conversion to a shared place allowed by `.go-arch-lint.yml`.

## Positives

- Keyset pagination is correct: it reads `Limit+1` rows, so `next_cursor` is empty on an exact last page, and the stored time layout has fixed milliseconds, so text comparison of `occurred_at` is safe.
- The cursor round-trip (base64url of `occurred_at|id`) validates both parts and rejects id ≤ 0.
- Parameter errors name only the parameter and never echo the value (FR-040); `q` length is counted in characters, not bytes.
- `limit` above the maximum is clamped, `limit` 0 at `/search` falls back to `search.top_k`.
- Store errors map to 404/500 with fixed messages; error text never reaches the client.
- The extra fix 49448ec closes a real gap (handlers answered 503 in the daemon because `Deps.Store` was nil) and adds an end-to-end test through `apiclient.Discover` (`internal/app/api_test.go`).
- Tests cover the store on a `ReadOnly` handle, pages while new cards arrive, a golden FullCard and client 404 → `*apiproto.APIError`.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/007-local-api/reviews/phase-4-workflow-kit-review.md
