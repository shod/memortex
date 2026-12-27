# Code Review: Phase 6

**Date**: 2026-11-14
**Feature**: specs/020-brain-sync
**Scope**: git diff 020-brain-sync...phase/6-020-brain-sync (T049–T058, User Story 4)
**Files reviewed**: 30
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md (US4, FR-020, FR-021, FR-022), data-model.md (`exchange_state`,
`exchange_warnings`), contracts/exchange-cli.md, tasks.md Phase 6, AGENTS.md, CLAUDE.md.
Tests were not run (short memory on this machine); the findings come from reading the code.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 2 | 0 | 2 |
| Correctness | 0 | 1 | 3 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 1 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **2** | **3** | **8** |

## Must fix (CRITICAL)

1. Stale exchange warnings are never removed (known gap 1, and more cases than deleted files) — `internal/app/exchange.go:202`
2. An unavailable sync folder gives exit code 0 and HTTP 200 — `internal/app/exchange_cli.go:207`

## Findings

### [CRITICAL] Stale exchange warnings are never removed

- **Category**: Spec compliance
- **File**: `internal/app/exchange.go:202` (also `internal/brainsync/exchange.go:124-128`)
- **Problem**: `recordExchange` clears only the rows of files that the import stored in this run
  (`rep.Read`) plus the `("", "")` row. data-model.md says "The row is removed when the file imports
  well or is gone", T049 says the same, and FR-021 asks for the *current* warnings. These rows stay
  forever:
  - a file that was deleted from the sync folder (known gap 1);
  - a `conflict_copy` row when the conflict ends by a change of the winner: the loser copy is unchanged,
    so it has no new `SyncFile` row and is never in `rep.Read` (`scan.go:555-560`);
  - folder rows `bad_header` and `own_instance_folder` (`RelPath ""`, `scan.go:185-193`) after the header
    is fixed;
  - `bad_tombstone` rows (`tombstones/*.json` never go into `batch.Files`) and `unreadable` folder rows
    (`RelPath "cards"`, `"tombstones"`).

  Conflict copies and placeholders are common in cloud-synced folders, so `status`, the panel and the
  TUI collect old warnings that the user cannot clear.
- **Recommendation**: Replace the whole warning set after a completed run. Every completed run
  re-raises every current problem: bad notes get no state row and are read again each run
  (`scan.go:562-587`), conflict copies are reported each run (`scan.go:375-377`), and headers and
  tombstones are read each run. Add `store.SetExchangeWarnings(ctx, ws)` (one transaction:
  `DELETE FROM exchange_warnings`, then insert `ws`). Call it when the run is not skipped and has no
  error. For a skipped run, keep the current upsert of the `("", "")` row only. Then `Report.Read` and
  the `cleared` argument can go. Add a test in `internal/app/exchange_test.go`: raise a warning, delete
  the file (and fix a header), run again, expect no warning.

### [CRITICAL] An unavailable sync folder gives exit code 0 and HTTP 200

- **Category**: Spec compliance
- **File**: `internal/app/exchange_cli.go:207`, `internal/app/api.go:438-441`,
  `internal/app/exchange_cli.go:154-157`
- **Problem**: contracts/exchange-cli.md, exit codes: code 1 when "the sync folder is not available".
  `runExchange` returns `Report{Skipped: true}` with a nil error (`exchange.go:246-248`).
  `exchangeAPI.Exchange` and `exchangeLocalRun` map it to a normal result, and `printExchangeResult`
  returns `ExitOK` because `Import.Failed` is 0. A script that runs `memortex exchange` sees success
  while nothing was exported or imported. No test covers this case.
- **Recommendation**: Carry the skipped state to the CLI. Option A: add `Skipped bool
  json:"skipped,omitempty"` to `apiproto.ExchangeResult`, set it in `exchangeResult`, and return
  `ExitFailure` in `printExchangeResult` when it is true (still print the lines and the
  `folder_unavailable` warning). Option B: answer 409 with a new code `folder_unavailable` and map it to
  exit 1 in `reportExchangeError`. Update the contract with the chosen form. Add a CLI test for the
  daemon path and for the in-process path.

### [WARNING] POST /exchange glue and the real in-process run have no tests

- **Category**: Test quality
- **File**: `internal/app/api.go:424-442`, `internal/app/exchange_cli.go:128-160`
- **Problem**: `internal/api/exchange_test.go` uses a fake `ExchangeRunner`, and every CLI test replaces
  `exchangeLocal` with a stub. So no test checks that `exchangeAPI.Exchange` maps `platform.ErrLocked`
  to `ErrExchangeBusy`, records the trigger `manual`, or that `exchangeLocalRun` opens the store,
  records the state and maps the report. A wrong trigger or a missing record would pass all tests.
- **Recommendation**: Add `internal/app` tests: (1) `exchangeAPI{r: runner}` with a fake `run` that
  returns `platform.ErrLocked` gives `api.ErrExchangeBusy` and writes no state row; (2) a successful fake
  run writes `exchange_state` with trigger `manual`; (3) `exchangeLocalRun` with a temp data dir and a
  temp sync folder writes the state row and returns the counts.

### [WARNING] The warning list is unbounded in status, the panel and the TUI

- **Category**: Performance
- **File**: `internal/store/exchange.go:187`, `internal/app/status.go:375`,
  `internal/panel/page_summary.go:77`, `internal/tui/status.go:188`
- **Problem**: `ExchangeStatus` reads all rows, and every view prints one line per row. A cloud folder
  with many placeholder or partial files (normal right after a new device joins) gives hundreds or
  thousands of lines in `memortex status`, `GET /status` (polled by the panel and the TUI) and the
  summary page.
- **Recommendation**: Read at most N rows (for example 20, newest first) plus `COUNT(*)`. Add
  `WarningsTotal int json:"warnings_total,omitempty"` to `apiproto.ExchangeStatus`, and print
  "… and N more warnings" in the three views. `POST /exchange` can keep the full list.

### [WARNING] The in-process fallback reports "another exchange run holds the lock" when the daemon runs without the API

- **Category**: Correctness
- **File**: `internal/app/exchange_cli.go:62-64`, `internal/app/exchange_cli.go:174`
- **Problem**: `apiclient.Discover` returns `ErrNotRunning` also when the daemon runs but has no
  `api_addr` (API off or bind failed, `apiclient/client.go:90-92`). The command then waits 60 s for the
  daemon lock, which the daemon holds for its whole life, and prints "another exchange run holds the
  lock". The exit code 1 follows the contract, but the message is wrong and the 60 s wait cannot succeed.
- **Recommendation**: Before the wait, call `platform.ProbeLock` on the daemon lock. When it is held and
  `run.json` exists, print "memortex runs without the API; enable the API or stop the daemon" and
  return `ExitFailure` at once. Keep the 60 s wait for a lock held by another `exchange` command.

### [INFO] Possible: a manual run is not tracked by the daemon stop sequence

- **Category**: Correctness
- **File**: `internal/app/api.go:431`
- **Problem**: Possible. `exchangeAPI.Exchange` calls `a.r.run` outside `r.wg`, so `lc.Stop` /
  `exchangeRunner.Wait` do not wait for it. When `apiSrv.stop` hits `shutdown_timeout`
  (`run.go:509-512`), the handler can still run while `lc.Stop` closes the writer store. The import
  transaction then fails and rolls back; data stays safe, but the log gets a store error.
- **Recommendation**: Run the manual exchange through the runner: `r.wg.Add(1)` / `defer r.wg.Done()`
  in `exchangeAPI.Exchange`, or send the request to the runner loop and wait for its result.

### [INFO] The state is not recorded when the client disconnects after the run

- **Category**: Correctness
- **File**: `internal/app/api.go:435-436`, `internal/app/exchange_cli.go:150`
- **Problem**: The record step runs only when `ctx.Err() == nil`. When the CLI is stopped with Ctrl+C
  after `run` finished, the import is applied but `exchange_state` keeps the old run.
- **Recommendation**: When `run` returned without an error, record with
  `context.WithoutCancel(ctx)` and a short timeout.

### [INFO] `tombstones` is approximated from `RemovedCardKeys` (known gap 2)

- **Category**: Spec compliance
- **File**: `internal/app/exchange.go:178`, `internal/app/api.go:454`
- **Problem**: `writeTombstones` (`brainsync/export.go:141-172`) skips a tombstone that already exists,
  while `RemovedCardKeys` also lists a note whose removal failed in an earlier run (its tombstone was
  written then) and a note whose file was already gone (`removed == false`). The count can be higher
  than the files written. The difference is small and only in rare cases.
- **Recommendation**: Return the count from `writeTombstones`, store it in
  `brainsync.ExportReport.TombstonesWritten`, and use that field in both mappings.

### [INFO] The kind `write_failed` is never raised

- **Category**: Spec compliance
- **File**: `internal/app/exchange.go:179-182`
- **Problem**: Export failures go into `failed` (`Export.Notes.Failed`), but no warning names the note,
  although `write_failed` is in the data model. The status shows "failed 1" with no cause line.
- **Recommendation**: Map `rep.Export.Notes.Failures` to `write_failed` warnings (own folder name, the
  note path, the error class only). Or note in tasks.md that a later task adds this.

### [INFO] Folder-level warnings render as "warning: /: …"

- **Category**: Maintainability
- **File**: `internal/app/status.go:375-377`, `internal/panel/page_summary.go:77-79`,
  `internal/tui/status.go:188-190`, `internal/app/exchange_cli.go:203-205`
- **Problem**: For `folder_unavailable` (`Folder ""`, `Path ""`) the line is
  `warning: /: sync folder is not available, run skipped`; for `bad_header` it is `warning: cloudpc--…/: …`.
- **Recommendation**: Join only the non-empty parts. Print `warning: sync folder: …` when both are empty.

### [INFO] The exchange block is formatted three times

- **Category**: Maintainability
- **File**: `internal/app/status.go:353-379`, `internal/panel/page_summary.go:52-81`,
  `internal/tui/status.go:164-192`
- **Problem**: The same header, short id, count lines and warning lines are built in three packages.
  A wording change must be made three times, and the copies can drift apart.
- **Recommendation**: If `.go-arch-lint.yml` allows it, add one formatter (for example
  `apiproto.ExchangeStatus.Lines()` or a small shared text package) and use it in the three views.

### [INFO] Possible: foreign file and folder names are stored and printed without redaction

- **Category**: Security
- **File**: `internal/app/exchange.go:194-198`
- **Problem**: Possible. `Folder` and `RelPath` come from another machine and go to
  `exchange_warnings`, the API and the log-free views as they are. AGENTS.md asks that collected text
  passes `internal/redact` before the database. Note names are normally uids, but any `.md` name is
  scanned. The messages themselves are fixed text (checked: `note.go` `badKey`, `scan.go` header errors).
- **Recommendation**: Pass `Folder` and `RelPath` through `redact.Default().Redact` in `recordExchange`
  (or in `brainsync` when the warning is built), and add a case to the planned T061 log safety test.

## Positives

- The lock rules hold: the daemon runner, `POST /exchange` and a second process all take the same
  exchange lock file (`flock` per descriptor on Unix, `LockFileEx` on Windows), and `ErrLocked` maps to
  `busy` / a skipped timer run without a state record.
- `SkipUnavailable` runs before `MkdirAll`, so a missing (unmounted) sync folder is never created, and
  the runner keeps its schedule (tested in `TestExchangeRunnerKeepsScheduleWhenFolderUnavailable`).
- No error text, path or token leaks: the API logs the class and answers `internal`; the CLI prints
  `errorClass`; `exchange_state.error` holds only the class; warning messages are fixed text.
- Store writes are validated (trigger, status, kind, empty message) and the warning batch is atomic,
  with good store tests (`TestReplaceExchangeWarningsRejectsBatchAtomically`).
- The panel escapes warning text and the test checks it; the off state encodes as `{"enabled":false}`
  as the contract asks.

REVIEW_RESULT: critical=2 warning=3 info=8 report=specs/020-brain-sync/reviews/phase-6-workflow-kit-review.md

## Fix round 1

Commit `d065e50` fixed both CRITICAL findings, all WARNING findings and one INFO finding before the merge.

- CRITICAL 1: new `store.SetExchangeWarnings` replaces the whole warning table after every run that is not skipped and has no error. A skipped run keeps the file warnings and upserts the `folder_unavailable` row. A failed run keeps all warnings. `Report.Read` is removed.
- CRITICAL 2: `ExchangeResult.Skipped` (`skipped`) marks a skipped run; the API answers 200 with it and the CLI exits 1.
- WARNING 1: new tests for `exchangeAPI.Exchange` (busy, off, manual trigger) and the real `exchangeLocalRun`.
- WARNING 2: `ExchangeStatus` returns at most 20 warnings plus `warnings_total`; status, panel and TUI print "... and N more warnings".
- WARNING 3: the CLI probes the daemon lock first and reports a daemon without the API at once (exit 1).
- INFO: `ExchangeWarning.Location()` prints the folder, the path or `sync folder` instead of `/`.
- The contract `contracts/exchange-cli.md` documents `skipped`, `warnings_total` and the warning replace rules.

CHECKS after the fix round (`go test -p 2 ./...`): all packages ok, golangci-lint 0 issues, go-arch-lint OK.
