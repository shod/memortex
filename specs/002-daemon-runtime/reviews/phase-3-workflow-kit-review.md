# Code Review: Phase 3

**Date**: 2026-11-04
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (tasks T017–T022, User Story 1)
**Files reviewed**: 11
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] JSON status omits `last_sync_at` and `sources` when the store is present

- **Category**: Spec compliance
- **File**: `internal/app/status.go:80`
- **Problem**: `LastSyncAt` and `Sources` use `omitempty`. A present store with no finished sync or with no sources gives JSON without `last_sync_at` or `sources`. data-model.md "Status report" lists both fields and says the store counters are omitted only when `store_present` is false. Spec US1 scenario 2 names "last sync time" as one of the main counters. A JSON consumer cannot tell "never synced" from "field not supported". `TestBuildStatusWithStore` covers only the synced case, so the gap is not tested.
- **Recommendation**: Always emit `last_sync_at` (as `null`) and `sources` (as `[]`) when `store_present` is true, for example with a custom `MarshalJSON` or a separate store sub-struct. Add a test case for a fresh store with no sync runs.

### [INFO] A stale run.json reports "running" until T026

- **Category**: Spec compliance
- **File**: `internal/app/status.go:98`
- **Problem**: `runInfoProbe.Held` treats any readable `run.json` as a held lock. After a crash, `status` reports `running: true` and exit 0, which breaks US1 scenario 3 in that case. The doc comment states this and T026 replaces the probe with `platform.ProbeLock`.
- **Recommendation**: No change in this phase. Make sure T026 removes `runInfoProbe` and that a subprocess test covers a killed daemon.

### [INFO] Possible: `status` fails on an older store instead of showing counters

- **Category**: Spec compliance
- **File**: `internal/app/status.go:171`
- **Problem**: Possible. `store.Open(ReadOnly)` rejects any schema version other than `store.SchemaVersion` with `ErrSchemaMismatch`. After a program update, before `run` upgrades the store, `status` exits 1 with "database version N, build expects M". The spec defines this behavior only for a newer store; for an older store, scenario 3 expects counters.
- **Recommendation**: Decide the expected behavior for an older store (for example `store_present: true` with `schema_version` and a note "needs upgrade by run"), then record it in the spec or the contract.

### [INFO] Run info is not flushed to disk before rename

- **Category**: Correctness
- **File**: `internal/app/runinfo.go:50`
- **Problem**: `WriteRunInfo` writes the temp file and renames it without `tmp.Sync()`. After a power loss, the rename can survive while the data does not, so `run.json` can be empty. `status` then ignores the details, so the impact is small.
- **Recommendation**: Call `tmp.Sync()` before `tmp.Close()` if run.json must survive a power loss; otherwise leave as is.

### [INFO] Subprocess test does not check the stop reason

- **Category**: Test quality
- **File**: `cmd/memortex/run_test.go:88`
- **Problem**: The test checks only that a `stopped` record exists. The `reason="signal"` branch of `stopReason` (`internal/app/run.go:144`) has no test; the unit test covers only `reason="context"`.
- **Recommendation**: Assert `reason == "signal"` on the `stopped` record after `p.Stop`.

### [INFO] status_test.go has no doc comments or traceability tags

- **Category**: Test quality
- **File**: `internal/app/status_test.go:121`
- **Problem**: The test functions and helpers in this file have no doc comments and no `@created-by` / `@spec` tags. The sibling files `runinfo_test.go`, `run_test.go` and `cli_test.go` use these tags on every test.
- **Recommendation**: Add `@created-by T017` and `@spec FR-004` tags to match the sibling test files.

### [INFO] The `autostart_command` line breaks the text alignment

- **Category**: Maintainability
- **File**: `internal/app/status.go:219`
- **Problem**: The key column is `%-17s`, but `autostart_command:` has 18 characters. This line is one column wider than the others. contracts/cli.md asks for aligned `key: value` lines.
- **Recommendation**: Widen the column to 18 or compute it from the longest key.

### [INFO] The `--json` flag is read by string compare

- **Category**: Maintainability
- **File**: `internal/app/status.go:311`
- **Problem**: `statusCommand` finds the flag by name and compares `f.Value.String() == "true"`. This works, but it is a second, fragile way to read a parsed flag value.
- **Recommendation**: Use `f.Value.(flag.Getter).Get().(bool)` or pass parsed command options to the command function.

## Positives

- The `run` command follows the stop order of T020: close the store, remove `run.json`, log `stopped` with a reason. Every failure path writes a one-line message to stderr and returns exit 1.
- `SchemaTooNewError` keeps `errors.Is(err, ErrSchemaTooNew)` and also carries the file version. `run` and `status` both print `store schema version N is newer than this program`, and the test checks that the file stays unchanged.
- `BuildStatus` never creates the data folder or the store. It opens the store read-only only when the file exists, and `TestBuildStatusNoStore` checks this.
- `WriteRunInfo` uses a temp file in the same folder plus rename, and it removes the temp file on error.
- The tests check exact JSON key sets against data-model.md and use a data folder path with spaces and Cyrillic characters.
- Deferred work (lock, second signal, console logs, rotation) is clearly marked in comments and matches later tasks (T026, T030, T047).

REVIEW_RESULT: critical=0 warning=1 info=7 report=specs/002-daemon-runtime/reviews/phase-3-workflow-kit-review.md
