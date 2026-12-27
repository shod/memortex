# Code Review: Phase 1

**Date**: 2026-12-07
**Feature**: specs/tiny/261207-internal-sources
**Scope**: git diff feat/internal-sources...HEAD (T001–T006, 6 commits)
**Files reviewed**: 17
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The same seed data is built by hand in two test packages

- **Category**: Test quality
- **File**: `internal/api/sources_internal_test.go:37` and `internal/app/status_internal_sources_test.go:35`
- **Problem**: `newInternalSourcesEnv` and `seedInternalStatus` have the same block. Each block
  records a note, defines a local `card` closure, records an outcome with two cards and upserts
  a `claude_code` source (about 25 lines each). `AGENTS.md` → "Tests" says: "Build test data
  with shared helpers, not by hand in each test. A new field or check then changes one helper,
  not ten tests." A change of `NoteRecord` or `OutcomeRecord` now needs the same edit in both
  packages. The package `internal/store/storetest` already holds shared seed helpers
  (`SeedCards`, `SeedProjectSpread`).
- **Recommendation**: Add one helper, for example
  `storetest.SeedInternalSources(t, s, at) (noteSourceID, outcomeSourceID int64)`. Use it in
  both tests. The store test (`internal/store/internalsources_test.go`) can keep
  `outcomeRecord`, or use the new helper too.

### [INFO] Hidden counts look the same as an empty source

- **Category**: Spec compliance
- **File**: `internal/app/status.go:1359`, `internal/panel/web/templates/sources.html:57`,
  `internal/panel/web/templates/summary.html:9`
- **Problem**: Requirements 3 and 6 hide the counts in team-only mode when the bundle state is
  not `ok`. The fields are left out, but the clients print default values in their place. The
  status line prints `last write never, 0 cards` (the test
  `TestStatusInternalSourcesHiddenInTeamOnly` asserts this text). The panel prints `0` in the
  Cards column and `no writes yet`. A user cannot tell "hidden" from "no data". This is the
  same confusion the feature removes for collectors. The existing `stored:` line has the same
  pattern (`docs/setup.md:332` says the counts "are zero"), so this is consistent with the
  project, not a regression. Also, the status text says `last write never` and the panel says
  `no writes yet` for the same state.
- **Recommendation**: Optional. Print a fixed marker (for example `counts hidden`) when the
  counts are hidden, or document the zero values for internal sources next to the `stored:`
  line in `docs/setup.md`. Use one wording for "no write" in the status text and the panel.

### [INFO] Possible: the internal source writes query runs on every GET /status

- **Category**: Performance
- **File**: `internal/app/status.go:1166`
- **Problem**: `fillStoreStatus` now calls `InternalSourceWrites`. `statusSource.Status`
  (`internal/app/api.go:444`) calls `fillStoreStatus` for every `GET /status`, and the panel
  and the tray poll this endpoint. `apiStatusFromReport` (`internal/app/api.go:661`) reads only
  the warnings of `r.Sources`, so the new counts are computed and then dropped on this path.
  The query aggregates every item and card of the internal sources. A `brain_sync` source can
  hold many cards. The joins use indexes (`UNIQUE (source_id, external_id)`,
  `UNIQUE (item_id, seq)`), so the cost is probably small.
- **Recommendation**: Optional. Skip the query on the `GET /status` path (for example a flag
  in `StatusReport`), or measure it with a large `brain_sync` source and accept it.

### [INFO] The internal kind list exists in two places

- **Category**: Maintainability
- **File**: `internal/store/internalsources.go:48`
- **Problem**: `IsInternalSource` (line 31) holds the rule, as requirement 1 asks. The SQL
  filter `WHERE s.kind IN ('manual', 'outcome', 'case', 'brain_sync')` repeats the kind list.
  If a new kind is added to `IsInternalSource` only, the source gets `internal: true` but never
  gets `cards` or `last_write_at`, and no test fails.
- **Recommendation**: Keep one list of kinds (a package variable). Pass it to the query as a
  JSON argument with `json_each(?)` (the `AGENTS.md` pattern), and use it in
  `IsInternalSource`. Or add a test that checks each internal kind against the query.

### [INFO] The API and status docs do not list the new fields

- **Category**: Maintainability
- **File**: `docs/openapi.yaml:1031`, `docs/dashboard-api.md:249`, `docs/setup.md:327`
- **Problem**: `GET /sources` now sends `internal`, `cards` and `last_write_at`, and
  `memortex status` prints a new line form for internal sources. The `SourceList` schema in
  `docs/openapi.yaml`, the field list of `GET /sources` in `docs/dashboard-api.md` and the
  "What `memortex status` shows" list in `docs/setup.md` do not mention them. Only
  `docs/design/panel-visual.md` changed. (`disabled_by_config` is also missing from
  `openapi.yaml`, so the drift is older than this change.)
- **Recommendation**: Add the three optional fields to `SourceList` in `docs/openapi.yaml` and
  to `docs/dashboard-api.md`. Add the internal line and its example to `docs/setup.md`.

## Positives

- One store function (`store.IsInternalSource`) decides "internal". The API, the panel (through
  the API) and `memortex status` all use it, so the three views agree.
- The new SQL is a constant query with no string building (gosec G202). `ctx` goes down the
  call chain. The query uses existing indexes, and the change needs no migration.
- Fail closed is correct in both paths. `handleSources` uses `hidesAll`, and `fillStoreStatus`
  uses the same `hideCounts` rule as the `stored:` counts. Both keep `internal: true` and drop
  `cards` and `last_write_at`. Tests cover the hidden case in the API and the none, invalid
  and ok states in status.
- The wiring is real. `GET /sources` and `fillStoreStatus` fill the fields from a real store,
  and the API and status tests seed data through the real writers (`RecordNote`,
  `RecordOutcome`). The panel and the summary read the fields from the API answer.
- Backward compatibility holds. `interval_s` stays, all new fields are `omitempty`, and tests
  assert that a collector source has none of the three keys.
- The panel acceptance test checks the negative cases too: only the collector has "Sync now"
  and an interval, and the internal panel has no `never synced`, no Interval and no Last sync.
- Date handling is explicit. The store returns UTC, the status test checks the `Z` suffix, and
  the panel tests use the same `formatDate` as the template.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/tiny/261207-internal-sources/reviews/phase-1-workflow-kit-review.md
