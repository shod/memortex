# Code Review: Phase 4 (User Story 2, T022–T032)

**Date**: 2026-11-05
**Feature**: specs/004-claude-code-collector
**Scope**: git diff 004-claude-code-collector...HEAD (branch `phase/4-004-claude-code-collector`)
**Files reviewed**: 22
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 3 |
| Correctness | 1 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **3** | **3** |

## Must fix (CRITICAL)

1. Idle close leaves `open_offset` at the closed segment; the next pass duplicates it — `internal/collector/claudecode/idle.go:66`

## Findings

### [CRITICAL] Idle close does not move `open_offset`: a resumed session duplicates the idle-closed segment

- **Category**: Correctness
- **File**: `internal/collector/claudecode/idle.go:66` (with `internal/collector/claudecode/process.go:76` and `internal/collector/claudecode/build.go:37`)
- **Problem**: `closeIdle` changes only `segments.status` (open → pending/skipped); `source_files.open_offset` still points at the start of that segment. When new lines arrive later (the normal "user comes back after 30 min" case), `processFile` reads again from `open_offset`, `nextSeq` finds no open segment and numbers from `max+1`, so the old segment is stored a second time as a new `pending` segment. This breaks US2 ("fast and only once"), acceptance scenario 4 and the cost goal, because the duplicate goes to the card queue. Reproduced in a scratch copy: after idle close and an append, the item has `seq=1 pending "USER: first"`, `seq=2 pending "USER: first"`, `seq=3 open "USER: second"`.
- **Recommendation**: When `closeIdle` closes a segment, set `open_offset = byte_offset` of the files of that item (in the same transaction as `CloseSegments`), or make the non-rebuild path skip events whose segment `from_uuid` is already stored as final. Add a test: idle close, append a new user turn, sync, expect exactly one copy of the first segment.

### [WARNING] (a) SC-001: a watcher trigger merged into an active run is lost; dirty paths wait for the next trigger

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/watcher.go:254` (with `internal/app/scheduler/scheduler.go:378`)
- **Problem**: `check` deletes the path from `lastSeen` before `trigger()` and never fires again for it. If the source already runs (`handleTrigger` skips a busy source: "merged into the run that is active"), or `send` drops the request (queue full), the file stays in the dirty set but nothing asks for a new `SyncDirty`. It is processed only by the next file event, the 60 s idle tick (only while open segments exist), or the 15-minute timer. A `SyncFull` that is active does not help either if it already read the file. So the watcher does **not** re-trigger while dirty paths remain; SC-001/FR-003 (≤ 10 s) fail exactly while a backfill or long sync runs. Likelihood is medium: every new session during the first backfill hits it.
- **Recommendation**: In `check`, also fire when `Collector` still has dirty paths and no trigger fired for them in the last `watcherQuiet` (for example a `HasDirty()` method), or let the scheduler remember one pending trigger per busy source and start it when the run ends.

### [WARNING] Interrupted normalization rebuild + a dirty sync duplicates all segments of a file

- **Category**: Correctness
- **File**: `internal/collector/claudecode/rebuild.go:67` (with `internal/collector/claudecode/process.go:75`)
- **Problem**: `checkNorm` persists `byte_offset = open_offset = 0, mtime = NULL` for every tracked file at the start of a `SyncFull`, but the "rebuild" flag lives only in `run.rebuild` (memory). If that sync stops before a file (daemon stop, context cancel) or the file fails (Partial, for example a locked file on Windows), a later `SyncDirty` reads the file from 0 with `rebuild=false`: `nextSeq` numbers from `max+1` and every final and pending segment is stored again. Reproduced in a scratch copy: seq 1–2 pending, then seq 3–4 duplicates and seq 5 open. data-model.md says a rebuild may only delete/rebuild `open`/`pending` rows and `seq` is never reused; this path adds duplicates instead.
- **Recommendation**: Treat "offset 0 with stored segments" (or `mtime IS NULL` with `item_id` set) as a rebuild in `processFile`, or run `checkNorm` in `SyncDirty` too, so the rebuild decision does not depend on in-memory state.

### [WARNING] No test covers the two duplicate paths above

- **Category**: Test quality
- **File**: `internal/collector/claudecode/collector_test.go:998`
- **Problem**: The idle tests (`TestSyncIdleOpenSegmentBecomesPending` and siblings) stop after the close, and `TestSyncNormVersionChangeRebuildsOnlyOpenAndPending` (line 1448) runs the rebuild to completion; neither appends lines after an idle close nor interrupts the rebuild, so both defects pass `mise run check`.
- **Recommendation**: Add "idle close then append" and "norm reset then SyncDirty" tests with a no-duplicate assertion (`oneShotSegments` comparison).

### [INFO] (b) New project folder: a file written before the watch is added waits for the next trigger

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/watcher.go:193`
- **Problem**: `addProject` adds the watch on the folder Create event but does not list the folder, so a `.jsonl` file created (and written) before `fs.Add` returns gets no event. In practice Claude Code appends more lines soon, and the next Write event marks the file, so the delay is usually one more write; a session with a single write waits for the 15-minute full sync. Low impact, but it is a gap against FR-003 "start to watch new project folders without a restart" within 10 s.
- **Recommendation**: After `watchDir` succeeds in `handle`, list the new folder once and `record` every session file in it.

### [INFO] `SyncDirty` takes all dirty paths, not only the quiet ones

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/collector.go:266`
- **Problem**: T030 says `Sync(SyncDirty)` "processes and clears only dirty paths that were quiet for 5 s"; `takeDirty` returns every marked path, so a file still under writes is read early when another file triggers. The result is correct (a later write marks it again), so this is only a deviation from the task text.
- **Recommendation**: Either update the task/research text or keep non-quiet paths in the set.

### [INFO] Root that cannot be watched at start is never retried

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/watcher.go:151`
- **Problem**: When a root does not exist yet (for example `~/.claude/projects` before the first Claude Code run), `addRoot` raises `watch_failed` and returns; the watcher never adds the root later, and the warning is never cleared as data-model.md "Warning" asks ("delete when the condition is gone in a later run"). The full sync still collects the files, so only freshness is lost.
- **Recommendation**: Possible follow-up: retry unwatched roots on the idle tick and clear the warning on success.

## Checked without findings

- **Data races (watcher vs `Sync`)**: the dirty set is the only shared mutable state; `MarkDirty` and `takeDirty` both hold `Collector.mu` (`collector.go:257`, `collector.go:266`). `lastSeen`/`lastIdle` are touched only by the `Run` goroutine. `Options` is read-only after `New`. `claudeCodeSet.collector` is guarded by its own mutex, and the scheduler `busy` flag prevents two `Sync` calls on one source at once. A `-race` run was not possible (no cgo toolchain on this machine); the conclusion is from reading the code.
- **Truncate rebuild vs data-model.md**: `rebuildPlan` keeps every final segment (`carded`, `skipped`, ...), the store deletes only `open`/`pending` rows from `ReplaceFromSeq`, and `freeSeq` never reuses a kept seq. It matches "a rebuild may delete only open and pending rows".
- **Idle close filters**: session-wide totals use `priorTotals` + stored `user_turns`, plus the commands-only check on stored text; no file is opened (FR-015, FR-019).
- **Register-first and backfill**: `register` stores discovered files with `mtime NULL` before processing; `backfill` appears in status only while `processed < total`.
- **Two roots**: `isMirror` keeps the copy at end offsets and adds no segments; `checkNorm` does not rebuild mirrors.
- **Shutdown order**: `stopWatchers()` runs before `lc.Stop`, so watchers stop before the store closes (`internal/app/run.go`).

## Positives

- One shared `Collector` per source (`claudeCodeSet`) makes the watcher → `SyncDirty` hand-off simple and is covered by `TestClaudeCodeSetSharesCollectorPerSource`.
- The watcher has an injectable clock and hooks, so the debounce and idle-tick tests are deterministic.
- The skip-unchanged check compares `mtime` at millisecond precision, the same as the store.
- `writeNorm` keeps other cursor keys and runs only when the sync was not partial.

REVIEW_RESULT: critical=1 warning=3 info=3 report=specs/004-claude-code-collector/reviews/phase-4-workflow-kit-review.md
