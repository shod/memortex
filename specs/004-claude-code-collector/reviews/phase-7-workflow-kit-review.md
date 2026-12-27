# Code Review: Phase 7

**Date**: 2026-11-06
**Feature**: specs/004-claude-code-collector
**Scope**: git diff 004-claude-code-collector...HEAD (T040–T045; commits 39ad432, 86e6dab, 19e7e70, c18adf9, 9578075, 9964a64)
**Files reviewed**: 10
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 3 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Raised warnings are not written to the log

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/discover.go:121`, also `internal/collector/claudecode/collector.go:288` and `internal/collector/claudecode/retention.go:109`
- **Problem**: FR-026 says the format and retention warnings "MUST be visible in the daemon status
  output and in the log". US5 acceptance scenario 5 says "a warning is logged for that root".
  `checkRoots`, `checkFormat` and `checkRetention` only call `Store.RaiseWarning`. No code path
  writes these warnings to the logger (the watcher does it for `watch_failed`, `watcher.go:163`).
  A user who reads only the daemon log never sees a format, retention or root_missing problem.
- **Recommendation**: Log one `Warn` line when a warning is raised (kind and message; the messages
  already hold only numbers, root paths and error classes). Add a test with a capturing logger.

### [INFO] Per-file failure log carries the full error chain, not an error class

- **Category**: Security
- **File**: `internal/collector/claudecode/collector.go:236`
- **Problem**: T043 says a file error "logs only the path and the error class". The log line
  passes the full wrapped `err` (for example `claudecode: read file: reader: open: open <path>:
  Access is denied`). The reader errors carry no line content, so this is possibly safe today,
  but a future store or parse error text can reach the log without `internal/redact`.
- **Recommendation**: Log a fixed class (for example `open`, `read`, `store`) derived with
  `errors.Is`/`errors.As`, or pass the error through `internal/redact` before the log.

### [INFO] Format warning text differs from the spec wording

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/collector.go:287`
- **Problem**: US5 acceptance scenario 2 quotes the warning as "the Claude Code format may have
  changed". The message is "N of M lines in the last run were not readable (...)". It is correct
  and holds no collected text, but it does not tell the user the probable cause.
- **Recommendation**: Prefix the message with "the Claude Code format may have changed: ".

### [INFO] Unrecognized lines do not reach the sync run record

- **Category**: Spec compliance
- **File**: `internal/app/collectors.go:207`
- **Problem**: FR-026 asks for a bad-line count in the sync run. `claudeCodeJob.Run` copies
  `ParseErrors` but not the new `SyncResult.Unrecognized`, so the stored run under-reports the
  lines that drive the format warning (R14 counts both).
- **Recommendation**: Either add `Unrecognized` to `scheduler.Result`/`sync_runs`, or document
  that the run stores only parse errors.

### [INFO] Leading time-less events of an incremental pass take the next stamp, not the previous one

- **Category**: Correctness
- **File**: `internal/collector/claudecode/build.go:135`
- **Problem**: The doc comment says an event takes the time of the previous stamped event. In an
  incremental pass (`from = open_offset > 0`) the previous event is the stored last line
  (`sf.LastLineAt`), but the code prefers the next stamped event of the pass. The segment start
  of the open segment moves later than the real time. Order is kept (no reorder, no zero bound).
- **Recommendation**: When `from > 0` and `sf.LastLineAt != nil`, use `LastLineAt` before the
  next stamp; keep the current order for a read from 0.

### [INFO] Possible early idle close when a pass has only time-less events

- **Category**: Correctness
- **File**: `internal/collector/claudecode/build.go:138`
- **Problem**: A pass where no event has a timestamp takes `sf.LastLineAt` before the file
  mtime. `buildFile` then keeps `LastLineAt` at the old value, and `closeIdle` (`idle.go:106`)
  can close the open segment at once, although the file changed just now. Real Claude Code lines
  of type `user`/`assistant` carry a timestamp, so this is possible only with a format change.
- **Recommendation**: Use `max(sf.LastLineAt, mtime)` as the fallback when the pass has no stamp,
  or keep the current rule and note the trade-off in the comment.

### [INFO] Retention root match is case-sensitive; a UTF-8 BOM gives a false "not valid JSON"

- **Category**: Correctness
- **File**: `internal/collector/claudecode/retention.go:75`, also `internal/collector/claudecode/retention.go:54`
- **Problem**: On Windows, `C:\Users\me\.Claude\Projects` is the same folder, but
  `isClaudeProjects` compares names case-sensitively and skips the check. A `settings.json` saved
  with a UTF-8 BOM (for example by Notepad) fails `json.Unmarshal` and raises a retention warning
  with "settings.json is not valid JSON". A missing root also gets a second retention warning
  ("settings.json is missing") next to `root_missing`. All are possible noise, not data loss.
- **Recommendation**: Use `strings.EqualFold` on Windows, strip a leading BOM before decoding,
  and skip the retention check for a root that `rootExists` reports as missing.

### [INFO] Tests do not cover two counter rules

- **Category**: Test quality
- **File**: `internal/collector/claudecode/collector_test.go:2339`
- **Problem**: `TestSyncFormatRuleNeedsTwentyLines` checks that a run with fewer than 20 lines
  raises nothing, but no test checks that such a run leaves an existing `format` warning in place.
  No test checks the counters on the rebuild paths (normalization rebuild, mirror takeover after
  `handOver`, gone file that returns). Code review shows these paths count each line once per run
  (`process.go:93-96`: `countFrom = 0` only when the run reads from 0), but no test locks it.
- **Recommendation**: Add one test: raise `format`, then run a dirty sync with < 20 lines and
  check that the warning stays. Add counter assertions to the existing T029/T039 rebuild tests.

## Positives

- `readFrom` counts only lines that start at or after `byte_offset`, so the open segment re-read
  never counts twice; all rebuild paths (`gone`, truncation, `checkNorm`, `handOver`) set
  `countFrom = 0` together with `from = 0`, so no line is lost or doubled within a run.
- The format rule is per run across all files, uses integer math (`bad*100 <= lines*20`), and a
  run with < 20 lines leaves the warning as it is.
- `retentionProblem` opens the file read-only, bounds the read to 1 MiB, and reports only error
  classes; tests check that bytes and mtime do not change and that no file is created.
- `markGone` and `checkRoots` agree: a file under a missing root is not marked gone, and the root
  goes to `root_missing` instead.
- A failed file sets `Partial`, keeps its position and is not added to the counters.
- Status `warnings` matches `contracts/status-output.md`: always present (`[]`), one
  `warning <kind>: <message>` text line per warning.

REVIEW_RESULT: critical=0 warning=1 info=7 report=specs/004-claude-code-collector/reviews/phase-7-workflow-kit-review.md
