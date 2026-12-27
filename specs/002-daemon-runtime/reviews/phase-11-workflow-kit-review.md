# Code Review: Phase 11

**Date**: 2026-11-05
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (commits 277007f, 21e8b61, 7cd2385, 2362ca1; tasks T051–T054)
**Files reviewed**: 6 (`README.md`, `docs/design/architecture.md`, `internal/app/idle_test.go`, `internal/app/run.go`, `mise.toml`, `specs/002-daemon-runtime/quickstart.md`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Quickstart Scenario 3 still uses a key that the config contract does not have

- **Category**: Spec compliance
- **File**: `specs/002-daemon-runtime/quickstart.md:36`
- **Problem**: Step 2 tells the tester to write `log_format = "xml"`. The key `log_format` does not exist in `contracts/config.md`. The T054 results (lines 109–110) note this and test two files instead, but the scenario text stays wrong, so the next tester meets the same confusion.
- **Recommendation**: Change step 2 to an invalid value of a real key, for example `log_level = "xml"`, and keep the unknown-key case as a second example.

### [INFO] Phase tasks are not marked done, and T055 has no evidence in the diff

- **Category**: Spec compliance
- **File**: `specs/002-daemon-runtime/tasks.md:225`
- **Problem**: T051–T055 are still `- [ ]` (lines 225–229). T055 (`graphify update .` and `mise run check`) has no commit or result record in the phase diff. This is possible if phase-runner marks tasks and runs CHECKS after the review.
- **Recommendation**: Mark T051–T054 as `[x]` and confirm that T055 (graphify update and a green `mise run check`, now with `build:cross`) runs before the phase merge.

### [INFO] Heap assertion measures the whole test process

- **Category**: Test quality
- **File**: `internal/app/idle_test.go:70`
- **Problem**: `runtime.ReadMemStats` reads the heap of the full `internal/app` test binary, not only the daemon. Possible flakiness later: if other tests in the package keep large live data (for example package-level fixtures), the 32 MiB limit can fail for reasons unrelated to the idle daemon. Today the margin looks large.
- **Recommendation**: Optionally take a `HeapAlloc` baseline before the daemon starts and assert the growth, or keep the absolute limit and document the assumption in the test comment.

### [INFO] Goroutine check compares only the end state with the ready state

- **Category**: Test quality
- **File**: `internal/app/idle_test.go:54`
- **Problem**: The baseline is taken in `afterReady`, and the count is compared once after 5 ticks. This matches the task text (≤ start + 2), but a slow leak of one goroutine per tick would pass only if it stays ≤ 2 in 5 ticks; a leak of one goroutine every few ticks may go unseen. Possible weakness, not a bug.
- **Recommendation**: Optionally sample `runtime.NumGoroutine()` in `afterTick` and assert that the count after tick 5 equals the count after tick 1.

### [INFO] Commit type `test:` for a change that also changes production behavior

- **Category**: Maintainability
- **File**: `internal/app/run.go:122`
- **Problem**: Commit 277007f is `test(t051): ...`, but it also adds `debug.SetMemoryLimit(idleMemoryLimit)` to the `run` command, which changes runtime behavior. A changelog built from Conventional Commits will hide this change.
- **Recommendation**: No action for this commit. For similar future tasks, use `feat:` or `perf:` when production code changes, or split the test and the production change.

## Positives

- The memory limit is set in `runCommand`, not in `runDaemonWith`, with a clear comment why: the limit is process-wide, so other unit tests stay unaffected. `TestRunCommandSetsMemoryLimit` checks both sides and restores the old limit.
- The idle test uses the new `afterTick` hook (`scheduler.WithAfterTick`) to count ticks instead of `time.Sleep`, with bounded timeouts, so it is deterministic and fast.
- `build:cross` builds both targets with `CGO_ENABLED=0` through task `env` (works on Windows, no shell syntax), writes to the ignored `bin/.cross/`, and runs in `mise run check`, so CI enforces NFR-04/SC-010.
- README and `architecture.md` match `contracts/cli.md` (commands and exit codes 0–5, 130) and `contracts/config.md` (default paths, flag > env > file).
- The T054 results are honest: steps that could not run in this shell (Ctrl+C, real rotation, ranked rows) name the automated tests used as evidence, and Scenarios 5 and 6 are marked for the owner as the task asks. The real `%APPDATA%`/`%LOCALAPPDATA%` folders were not written.

REVIEW_RESULT: critical=0 warning=0 info=5 report=specs/002-daemon-runtime/reviews/phase-11-workflow-kit-review.md
