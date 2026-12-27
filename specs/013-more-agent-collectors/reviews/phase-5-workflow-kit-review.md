# Code Review: Phase 5

**Date**: 2026-12-02
**Feature**: specs/013-more-agent-collectors
**Scope**: git diff 013-more-agent-collectors...HEAD (T025, T026; T027 had no code change)
**Files reviewed**: 2 (plus the callers and helpers they use)
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 3 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Verification notes

- **T027 "nothing to fix" holds for the daemon path.** The app creates the default codex source
  with `ConfigJSON: codex.DefaultConfigJSON` (`internal/app/collectors.go:59`). `"{}"` has no
  `roots`, so `ParseConfig` uses `defaultRootList`, which holds both
  `$CODEX_HOME/sessions` and `$CODEX_HOME/archived_sessions` (and the `$HOME/.codex` pair)
  (`internal/collector/codex/config.go:54-68`). `config_test.go:15-23` pins this list. The
  roots in `useClockWithArchive` (`archive_test.go:23-42`) are the same two folders in the same
  order as default roots 1 and 2. The hand-over (`claudecode/collector.go:413-435`) and
  `primaryFile` (`claudecode/idle.go:251-268`) pick the next file by the lowest row ID, not by
  root, so the test config and the production config give the same behavior.
- **Assertions are strong.** The move tests check one item (second connection count), the same
  item ID, the old path `gone`, the archive path `active`, no repeated seq or content hash, and
  segment equality (seq, status, skip reason, UUIDs, hash, text) against the segments before the
  move and against one clean read of the whole file (`oneShot`). The appended-lines test proves
  that the new lines reach the database once. A broken engine that duplicates the item, drops
  or repeats a segment, or keeps the old path `active` fails these tests.
- **Claude Code isolation (US3 scenario 3)** compares a full snapshot (source row, item,
  segments, card, source files) with `reflect.DeepEqual` and checks the Claude Code progress.
- **Hygiene.** `newE2EEnv` uses `os.MkdirTemp("", "kb")`; `HOME`, `USERPROFILE` and
  `CODEX_HOME` come from an injected `Getenv` map, so the real home folder is never read. No
  port, no sleep, no real external program. `fixtureStart` and the seed times use `time.UTC`.
  `itemCount` closes its second connection with `defer` (`archive_test.go:85`).

## Findings

### [WARNING] No test imports a session that exists only in the archive root

- **Category**: Test quality
- **File**: `internal/collector/codex/backfill_test.go:22-31`
- **Problem**: The phase goal says "all Codex sessions already on disk, including archived
  ones, are imported once", and spec US3 scenario 2 says an archived session "is imported like
  any other session". The 50-session backfill puts every file in day folders under `sessions/`.
  Every archive test first reads the session from `sessions/` (or has a copy there), so the
  archive file is always a mirror or a hand-over target. No test proves that a session found
  only in the flat `archived_sessions` root on the first start gets an item and segments.
- **Recommendation**: Add some archive-only sessions to the backfill test (for example, put
  every fifth session through `putArchive`) with the default config, and check that each one has
  an item, segments and counts in the `N of M` progress.

### [WARNING] User Story 3 has no end-to-end test through the daemon and `status`

- **Category**: Test quality
- **File**: `internal/collector/codex/backfill_test.go:120-153`
- **Problem**: The memortex rule asks for one end-to-end test per User Story
  (config → daemon → store → status). Scenario 1 says "the daemon reports the progress as the
  number of processed sessions out of the total". The backfill test calls the collector `Sync`
  and `store.BackfillProgress` directly. It does not go through `runDaemonWith` or the status
  builder (`internal/app/status.go:1066`, text at line 1458). The Phase 3 daemon test
  (`internal/app/run_codex_test.go:84`) uses one session and does not check status or the
  archive root.
- **Recommendation**: Extend a daemon test (for example `TestRunCreatesAndSyncsCodexSource`)
  with a few sessions in `$CODEX_HOME/sessions` and `$CODEX_HOME/archived_sessions`, and check
  the codex `backfill` block of the status report (`Processed == Total`).

### [INFO] Progress counts files, so a mirror counts as a second session

- **Category**: Spec compliance
- **File**: `internal/store/collector.go:534-536`
- **Problem**: Possible. `BackfillProgress` counts `source_files` rows that are not `gone`, and
  status prints them as "N of M sessions processed" (`internal/app/status.go:85-86`, `1458`).
  A session that is in both roots (the case of `TestArchiveSessionInBothRootsIsMirror`) counts
  as two sessions. Codex moves files, so this is rare, and the behavior comes from feature 004.
- **Recommendation**: Accept and document it, or count distinct `item_id` values later. No
  change needed in this phase.

### [INFO] The mirror assertion accepts any state except `gone`

- **Category**: Test quality
- **File**: `internal/collector/codex/archive_test.go:236`
- **Problem**: The test checks `f.State == "gone"` only. A mirror row with a wrong state or no
  `ItemID` link to the session item still passes.
- **Recommendation**: Assert `State == "active"` and `*f.ItemID == item.ID` for the mirror row.

### [INFO] The "copy first, delete later" hand-over is not tested for Codex

- **Category**: Test quality
- **File**: `internal/collector/codex/archive_test.go:204-247`
- **Problem**: The move tests make the archive file appear in the same sync in which the old
  path disappears. The other hand-over order (the archive copy is already a mirror with its
  offsets at the end, and a later sync finds the primary `gone`) goes through the offset reset
  in `handOver` (`internal/collector/claudecode/collector.go:430`). Codex tests do not cover it;
  feature 004 tests cover it for Claude Code.
- **Recommendation**: Optional: after the mirror test, remove the primary file, append a line
  to the archive copy, sync, and compare the segments with `oneShot` of the full file.

### [INFO] The Claude Code snapshot does not count all rows of the source

- **Category**: Test quality
- **File**: `internal/collector/codex/backfill_test.go:179`
- **Problem**: The snapshot reads the seeded rows by ID. It checks that only `uuid(1)` is not
  stored under the Claude Code source. A bug that adds other items, segments or queue entries
  to the Claude Code source is not caught.
- **Recommendation**: Count the items of the Claude Code source (the `itemCount` pattern with
  `srcID`) before and after the sync.

### [INFO] `useClockWithArchive` repeats the default roots by hand

- **Category**: Maintainability
- **File**: `internal/collector/codex/archive_test.go:23-42`
- **Problem**: The helper copies `useClock` and writes the two roots as explicit config. The
  archive tests therefore do not use `DefaultConfigJSON`, the config the daemon uses. If the
  default list loses `archived_sessions`, only `config_test.go` fails, not the archive tests.
- **Recommendation**: Give `useClock` a raw-config parameter and pass `DefaultConfigJSON` in
  the archive tests (the env map already sets `CODEX_HOME` to the temp home).

## Positives

- The tests compare whole segment rows against a clean one-pass read, not only counts.
- `noDuplicateSegs` checks both the sequence number and the content hash.
- The Claude Code isolation test uses a deep row snapshot and checks the progress of the other
  source.
- Shared helpers (`newE2EEnv`, `oneShot`, `viewSegs`) build the test data; no hand-built rows
  in each test.
- Test hygiene follows `AGENTS.md`: short temp dirs, injected environment, explicit UTC, no
  ports, closed second connection.

## Fixed after this review

Test-only commit by the phase runner, after this report:

- WARNING (no archive-only import on the first start): fixed. New test
  `TestArchiveOnlySessionsAreImportedOnFirstSync` in `internal/collector/codex/archive_test.go`.
- WARNING (no end-to-end test through the daemon and the status output): fixed. New test
  `TestRunCodexBackfillProgressInStatus` in `internal/app/run_codex_backfill_test.go`. The status
  shows `backfill: N of M sessions processed` only while a source is incomplete; this generic
  rule is the same for Claude Code, so it stays unchanged.

The counts in the line below are the counts of this review, before these fixes.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/013-more-agent-collectors/reviews/phase-5-workflow-kit-review.md
