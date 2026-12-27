# Code Review: Phase 1

**Date**: 2026-11-07
**Feature**: specs/007-local-api
**Scope**: git diff 007-local-api...HEAD (tasks T001–T004)
**Files reviewed**: 12
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `finished_at` is optional on the wire, but data-model.md lists it as always present

- **Category**: Spec compliance
- **File**: `internal/apiproto/types.go:225`
- **Problem**: T004 asks for the wire types "exactly per `data-model.md` §Wire types". The SourceDTO
  `last_sync` object there lists `started_at`, `finished_at`, `status`, ... and marks only `error?`
  as optional. The code declares `FinishedAt *Time` with `json:"finished_at,omitempty"`, so the key
  disappears while a sync runs. A client that expects the key (for example, a strict decoder or a
  panel in JavaScript) gets `undefined` instead of `null`. The contract and the code now disagree.
- **Recommendation**: Choose one rule and record it. Either update data-model.md to `finished_at?`
  (and say "absent while the run is in progress"), or drop `omitempty` so the key is always present
  (`null` while running). Pin the chosen rule in `TestSnakeCaseFieldNames`.

### [INFO] `last_sync` is omitted when nil; the data model does not mark it optional

- **Category**: Spec compliance
- **File**: `internal/apiproto/types.go:243`
- **Problem**: Possible contract gap. `Source.LastSync` uses `json:"last_sync,omitempty"`, so a
  source that never synced has no `last_sync` key. data-model.md lists `last_sync` without `?`, and
  `contracts/http-api.md:15` does not say what a never-synced source returns.
- **Recommendation**: Add one sentence to data-model.md (`last_sync?`: absent before the first run),
  or always emit the key with `null`. Keep server and clients on the same rule.

### [INFO] The key test does not pin the optional-key behavior of SyncInfo and Source

- **Category**: Test quality
- **File**: `internal/apiproto/types_test.go:56`
- **Problem**: `wantKeys(t, Source{}, ...)` checks only the case without `last_sync`, and line 57
  checks `SyncInfo` only with `FinishedAt` and `Error` set. No test shows that `finished_at` and
  `last_sync` are absent when nil. If the contract changes (see the WARNING above), no test fails.
- **Recommendation**: Add the nil cases, like the `last_sync_at` check in `TestTimeIsRFC3339UTC`.

### [INFO] Wire times use RFC3339Nano, the contract examples have whole seconds

- **Category**: Maintainability
- **File**: `internal/apiproto/types.go:21`
- **Problem**: `MarshalJSON` formats with `time.RFC3339Nano`. A value from `time.Now()` gives
  `2026-11-07T09:30:12.123456789Z`, while `contracts/events.md` and the test show
  `2026-11-07T09:30:12Z`. It is valid RFC 3339, but clients in other languages (the panel) and
  snapshot tests may expect the short form. Possible problem only.
- **Recommendation**: Either use `time.RFC3339` (truncate to seconds) or write in data-model.md that
  fractional seconds can appear.

### [INFO] The `apiproto` leaf rule is not fully enforced by go-arch-lint

- **Category**: Maintainability
- **File**: `.go-arch-lint.yml:58`
- **Problem**: Possible gap. `apiproto` has no `mayDependOn`, but `config` and `logging` are in
  `commonComponents`, so the linter still lets `apiproto` import them. research R12 and
  `internal/apiproto/doc.go` say the package "must not import other project packages". Also,
  `anyVendorDeps: true` repeats the global `depOnAnyVendor: true`.
- **Recommendation**: Keep as is if this is accepted, or add a small test (for example with
  `go list -deps`) that fails when `apiproto` imports a `memortex/internal/...` package.

## Other notes

- `specs/007-local-api/tasks.md:54-57`: T001–T004 are still `[ ]`. Possibly phase-runner marks them
  after the phase merge; check this by hand before the merge.

## Positives

- `api_port` validation is correct and clear: `0` means off, 1024..65535 otherwise, and the error
  message uses the key position (line and column). The table test covers 1, 1023, 65536, -1 and a
  string value, exactly as T002 asks.
- `TokenPath` is a one-line, pure helper. The tests cover folders with spaces and a real Windows
  path with backslashes (skipped on other systems with a clear reason).
- The error codes and HTTP statuses match research R4, plus `paused` 409 from `contracts/http-api.md`.
  `StatusFor` falls back to 500 for unknown codes.
- `APIError.Error()` prints only the code, the fixed message and the field names. The test checks
  that the problem text does not leak (FR-040).
- The `Time` wrapper forces UTC with `Z` for every producer, and the test checks a +02:00 input.
- The event name constants match `contracts/events.md` one to one.
- The architecture components follow research R12: `apiclient` may depend only on `apiproto`.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/007-local-api/reviews/phase-1-workflow-kit-review.md
