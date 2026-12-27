# Code Review: Phase 7

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (commits f28245f T029, 618e92b T030, eda2806 T031)
**Files reviewed**: 4 (`internal/search/search.go`, `internal/search/settings_test.go`, `internal/store/settings.go`, `internal/store/settings_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

`go test ./internal/store/ ./internal/search/` passes.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Phase tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/001-storage-search/tasks.md:141`
- **Problem**: T029, T030 and T031 are implemented and their tests pass, but they still show `- [ ]` in `tasks.md:141-143`. Progress tracking from `tasks.md` shows the phase as not started.
- **Recommendation**: Mark T029-T031 as `[x]` when the phase merges (if phase-runner does not do it already).

### [INFO] Possible warning flood: an invalid setting logs a WARN on every search call

- **Category**: Correctness
- **File**: `internal/store/settings.go:56`
- **Problem**: Possible. `SettingInt` logs a warning each time it falls back (lines 56, 60, 65, 69). `Searcher.Search` calls it up to three times per query (`internal/search/search.go:124,131,133`). One bad value in the `settings` table gives one WARN line per search, for as long as the value stays. FR-019 asks for "a warning", and this meets it, but on a busy MCP server the log can grow fast.
- **Recommendation**: Accept as is for now, or log each (key, raw value) fallback once (for example, remember the last bad value per key) and log again only when the value changes. Keep the no-cache rule for the value itself.

### [INFO] Three extra SQL queries per search

- **Category**: Performance
- **File**: `internal/search/search.go:133`
- **Problem**: Each search now runs up to three single-row `SELECT value FROM settings WHERE key = ?` queries on a `WITHOUT ROWID` primary key. This is cheap and matches FR-018 ("read at use time", no cache in `contracts/store.md`). It is noted only for the performance budget (SC for search latency).
- **Recommendation**: No change needed. If the latency test gets close to the limit, read the three keys with one `WHERE key IN (...)` query.

### [INFO] Store tests do not check SetSetting in ReadOnly mode

- **Category**: Test quality
- **File**: `internal/store/settings.go:36`
- **Problem**: `SetSetting` returns `ErrReadOnly` for a read-only store, but `internal/store/settings_test.go` has no test for this branch. Card write methods have such a test (`internal/store/cards_test.go:342`).
- **Recommendation**: Add a `SetSetting` check to the ReadOnly test, or include it in T032, which tests "every write method" in ReadOnly mode.

### [INFO] Candidates test does not prove a per-call read

- **Category**: Test quality
- **File**: `internal/search/settings_test.go:105`
- **Problem**: `TestSearchCandidatesSetting` sets `search.candidates` once and searches once. It does not change the value between two calls on the same `Searcher`, so it does not prove the "read on every call" rule for this key. It also does not test an invalid value. The half-life and top_k tests do cover both cases.
- **Recommendation**: Search once with the default, then set `search.candidates` to `4` and search again; optionally add one invalid value.

### [INFO] Range limits are magic numbers in search.go

- **Category**: Maintainability
- **File**: `internal/search/search.go:131`
- **Problem**: The comment at `internal/search/search.go:20` says "Setting keys and valid ranges", but the const block holds only the keys. The upper limits `500` (line 131) and `3650` (line 133) are inline literals. The same limits also live in the tests and in `tasks.md:141`.
- **Recommendation**: Add constants such as `maxCandidates = 500` and `maxHalfLifeDays = 3650` next to the keys, or change the comment to "Setting keys".

## Positives

- Settings are read from the database on every call with no cache, as `contracts/store.md` and FR-018 require. The half-life test changes the value on an open store and checks that the ranking flips (SC-005).
- `SettingInt` has one clear fallback path for missing, unreadable, non-numeric and out-of-range values, and logs a structured warning with the key, value and default (FR-019). It never returns an error to search.
- An explicit `Query.Limit` still overrides `search.top_k`, and the test-only `candidates` hook still takes priority, so the earlier behavior and tests stay correct.
- `SetSetting` respects `ErrReadOnly` and uses an upsert, so a missing key is created and an existing key is replaced.
- The store tests are table-driven, check inclusive bounds and assert the WARN log text. The search test fixture is built so the order depends only on the half-life value.
- Logged values are configuration values, not collected text, so constitution principle II (redaction) is not affected.

REVIEW_RESULT: critical=0 warning=0 info=6 report=specs/001-storage-search/reviews/phase-7-workflow-kit-review.md
