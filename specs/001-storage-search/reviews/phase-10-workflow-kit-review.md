# Code Review: Phase 10

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (task commits T036 and T038; T037 and T039 made no file changes)
**Files reviewed**: 2 (`internal/search/perf_test.go`, `specs/001-storage-search/quickstart.md`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Hard p95 timing assertion runs in every `mise run check` and CI

- **Category**: Test quality
- **File**: `internal/search/perf_test.go:191`
- **Problem**: `TestPerfSearchP95` and `TestPerfUnderWrites` skip only with `-short`. `mise run test` (`mise.toml:53`) runs `go test ./...` without `-short`, and CI runs `mise run check`. So every local check and every CI run seeds 10,000 cards (about 40 s, see quickstart step 8) and asserts a wall-clock p95 of 100 ms. SC-001 defines the budget "on the user's normal Windows machine", not on a shared CI runner. A slow or busy runner can fail the gate with no code change (possible flaky test).
- **Recommendation**: Make the hard p95 check opt-in (for example an env var, like `MEMORTEX_STORE_LONG_TEST` in `internal/store/concurrent_test.go:18`), or run `-short` in CI and keep the full perf run as a quickstart/manual step. Keep the benchmark as is.

### [WARNING] `TestPerfUnderWrites` runs 3 s, SC-006 asks for 1 minute

- **Category**: Spec compliance
- **File**: `internal/search/perf_test.go:27`
- **Problem**: `perfWriteTime = 3 * time.Second`. SC-006 (`spec.md:297`) says "one writer adding cards and 4 parallel readers searching for 1 minute" and the SC-001 target still holds. The test proves the target only for 3 s, and there is no opt-in long run. The phase 8 review reported the same gap for `TestConcurrentWriterAndReaders`; there the 60 s run is at least available through `MEMORTEX_STORE_LONG_TEST`.
- **Recommendation**: Reuse the same switch: 60 s when `MEMORTEX_STORE_LONG_TEST` is set, 3 s otherwise. Mention it in quickstart step 8.

### [INFO] Perf queries use `Limit: 10`, SC-001 measures top 8

- **Category**: Spec compliance
- **File**: `internal/search/perf_test.go:165`
- **Problem**: SC-001 (`spec.md:288`) measures "a search for the top 8 cards". `runQueries` asks for 10. The check is a little stricter, so it is not wrong, but it does not measure the exact case the spec names.
- **Recommendation**: Use `Limit: 8` (or `0` to use the `search.top_k` default) so the number matches SC-001.

### [INFO] Possible goroutine leak and late log when a reader fails to open

- **Category**: Correctness
- **File**: `internal/search/perf_test.go:258`
- **Problem**: The writer goroutine starts at line 232. If `store.Open` for a reader fails, `t.Fatalf` exits the test before `stop.Store(true)` and `wg.Wait()`. The writer keeps running, cleanup closes `rw`, and the writer then calls `t.Errorf` after the test ended. Go panics with "Log in goroutine after Test... has completed". This happens only on an error path.
- **Recommendation**: Open the 4 read-only stores before the writer starts, or register `t.Cleanup(func() { stop.Store(true); wg.Wait() })` right after `wg.Go`.

### [INFO] `assertP95` panics on an empty sample list

- **Category**: Correctness
- **File**: `internal/search/perf_test.go:181`
- **Problem**: `samples[len(samples)-1]` panics when `samples` is empty. In `TestPerfUnderWrites` this is possible if every reader's first `Search` fails (`runQueries` returns early). The real error then hides behind an index panic.
- **Recommendation**: Return early with `t.Errorf("%s: no samples", label)` when `len(samples) == 0`.

### [INFO] Template store directory is never removed

- **Category**: Maintainability
- **File**: `internal/search/perf_test.go:88`
- **Problem**: `os.MkdirTemp("", "brain-perf-*")` creates a directory with a 10,000-card SQLite file once per test binary. Nothing deletes it, so each run of the `internal/search` tests leaves a copy in the system temp folder.
- **Recommendation**: Remove the directory in a `TestMain` after `m.Run()`, or document the leak in the comment above `perfStore`.

### [INFO] Phase 10 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/001-storage-search/tasks.md:173`
- **Problem**: T036–T039 still show `- [ ]` (lines 173–176), but the work is done (T036, T038 committed; T037 measured 96.5% coverage; T039 checks pass).
- **Recommendation**: Mark T036–T039 as `[X]` when the phase merges (phase-runner or task-git step).

## Positives

- The data generator is deterministic (fixed PCG seed), and it covers mixed RU/EN words, a prefix query (`stor snap`) and mixed-script queries, as T036 asks.
- Seeding runs once per test binary into a template file, and each test gets its own copy. This keeps the two tests and the benchmark independent and avoids triple seeding.
- `TestPerfUnderWrites` uses real `ReadWrite` and `ReadOnly` stores (US-6) and checks that the writer added cards, so the test cannot pass with an idle writer.
- The benchmark uses a warm-up and `b.ResetTimer()`, so it measures only the queries.
- The quickstart fix makes every `-run` filter match real test names (checked: `TestScore`, `TestSortCandidatesTieBreaks`, `TestSearch*Beats*`, `TestSearchPinnedOldCardKeepsRank`, `TestFixtureHitRate`, `TestSearchUnusualInputs`, migration, settings, concurrent and read-only tests all exist) and documents the 60 s opt-in for the concurrency test.
- T037: coverage of `internal/search` is 96.5%, above the 80% NFR-08 target.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/001-storage-search/reviews/phase-10-workflow-kit-review.md
