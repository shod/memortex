# Code Review: Phase 4

**Date**: 2026-11-28
**Feature**: specs/031-markdown-source
**Scope**: git diff 031-markdown-source...HEAD (branch `phase/4-031-markdown-source`, tasks T023–T032)
**Files reviewed**: 32
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md (FR-013…FR-021, SC-003), tasks.md (Phase 4), research.md (R5, R8–R13),
data-model.md, contracts/status-search-mcp.md, contracts/config-markdown.md, CLAUDE.md, AGENTS.md,
the Phase 3 review. This review ran no tests (another run was in progress). Decisions taken by the
orchestrator are not reported as defects: `MoveDoc` rewrites the `File:` header and the hash of kept
segments; `FindDocByHash` prefers the same base name, then the oldest; option A for orphan cards;
one long-lived Collector per source (`markdownSet`) with `TriggerWatcher` → `SyncDirty`. Their
implementation was checked and is correct, with the side effects listed below (W2, I3).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 2 | 2 | 0 |
| Correctness | 0 | 5 | 6 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **2** | **8** | **9** |

## Must fix (CRITICAL)

### [CRITICAL] The daemon never calls `DisableMarkdownSource`: a removed source is still read, watched and carded

- **Category**: Spec compliance
- **File**: `internal/app/run.go:463`, `internal/app/markdown.go:80`
- **Problem**: `disableRemovedMarkdownSources` exists, but only the test helper
  `mdLifeEnv.start` (`internal/app/markdown_lifecycle_test.go:189`) calls it. `runDaemonWith` calls
  only `syncMarkdownSources`, which upserts rows of the current entries and never touches the other
  rows. T032 says "call `DisableMarkdownSource` for source rows without a config entry at start".
  `TestMarkdownLifecycleRemovedEntryDisablesSource` passes because it calls the function directly.
- **Failure scenario**: The user removes the `[[markdown.sources]]` entry `wiki` (for example, the
  folder holds private notes) and restarts the daemon. The `markdown:wiki` row stays `enabled = 1`
  with its old `config_json`. The scheduler `plan` starts its job every 120 s,
  `markdownSet.collector` builds a collector from the old root (the entry lookup finds nothing, so
  every current entry becomes an "other source"), and `startMarkdownWatchers` starts a watcher for
  it. New and changed files of the removed folder keep going to the LLM. Its cards stay active, not
  stale. This breaks FR-021 and the user's intent to stop indexing the folder.
- **Recommendation**: In `runDaemonWith`, call
  `disableRemovedMarkdownSources(ctx, st, cfg, time.Now().UTC())` right after `syncMarkdownSources`,
  with the same error handling. Add a daemon-level test (or a test of the start sequence that
  `runDaemonWith` uses) so the wiring itself is covered, not only the helper.
- **Resolution**: fixed before the phase merge. The new `prepareMarkdownSources` runs
  `syncMarkdownSources` and then `disableRemovedMarkdownSources`; `runDaemonWith` and the lifecycle
  test helper both call it. `TestPrepareMarkdownSourcesDisablesRowWithoutEntry` covers it.

### [CRITICAL] A folder move seen by the watcher is carded again as new files; the old cards become stale duplicates

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/watcher.go:214`, `internal/collector/markdown/watcher.go:293`,
  `internal/collector/markdown/changes.go:386`, `internal/store/docs.go:452`
- **Problem**: `handle` marks a `Remove` or `Rename` path only when `reportable` is true, and
  `reportable` needs a `.md` or `.txt` extension. The old path of a moved or renamed folder has no
  extension, so it is never marked. The new folder gets a `Create` event, and `addTree` marks every
  file under it. The dirty pass then sees only new paths: `sc.Missing` is empty, so `goneFiles`
  returns nothing and the pool is empty. `FindDocByHash` finds only `gone` files or stale items, and
  the old rows are still `active`. So `findMove` finds no move, and `syncFile` calls
  `ApplyDocUpdate` with an empty `ExternalID` for each file. `scanDirty` can already handle a
  missing folder (`underMissing`), but the watcher never sends one.
- **Failure scenario**: The user renames `notes/proj` (100 files) to `notes/archive/proj` in
  Explorer or with `mv`. After the 2 s debounce, the dirty pass creates 100 new items with pending
  segments, and the carder makes 100+ LLM calls. The next 120 s full check finds the 100 old paths
  gone; the new paths are now known and unchanged, so nothing takes the old items, and
  `MarkDocsStale` marks them stale. Search now returns every note twice (one active, one stale).
  This breaks FR-015 and SC-003 ("a move of 100 files makes 0 LLM calls and keeps 100% of the
  cards") in the normal live path. The T027 SC-003 test uses one full sync, so it does not catch
  this. The same order problem hits a single-file move between two folders when the `Create`
  event is flushed before the `Remove` event (two folder watches, no fixed order).
- **Recommendation**: Fix it in two places. (1) Watcher: keep the set of watched folders (or use
  `fsw.WatchList()`). On `Remove` or `Rename` of a watched folder, mark the folder path, so
  `scanDirty` puts it into `Missing`. (2) Collector: before a new path becomes a new item, also look
  for an `active` stored file with the same `file_hash` whose file no longer exists on disk
  (`os.Lstat` gives `fs.ErrNotExist`). Treat it as a move source. This also fixes W1 and the event
  order case. Add a watcher test (rename a folder: the old folder path is reported) and an app-level
  test (rename a folder of N files with the watcher on: 0 new items, 0 LLM calls).
- **Resolution**: fixed before the phase merge. The watcher reports a removed or renamed folder
  path (`reportableFolder`), and `scanDirty` treats it as a missing prefix. A new path with no gone
  match also checks `Store.FindActiveDocsByHash` for an active row whose file is gone on disk
  (`findVanished`), so the result does not depend on the event order. Tests:
  `TestWatcherReportsOldFolderPathOnRename`, `TestIncrementalFolderRenameSyncDirtyWithOldFolderPath`,
  `TestIncrementalFolderRenameSyncDirtyOnlyNewPaths`, `TestIncrementalRealCopyStaysNewItem`.
  Known limit: the old file is checked at its stored masked path, so a path changed by masking
  looks vanished.

## Findings

### [WARNING] A move between two sources is found only when the old source runs first

- **Category**: Correctness
- **File**: `internal/collector/markdown/changes.go:393`, `internal/store/docs.go:452`,
  `internal/collector/markdown/collector.go:167`
- **Problem**: Source A marks its gone files stale only at the end of its own pass. Source B finds
  a moved file only through `FindDocByHash`, which needs the old row to be `gone` or its item to be
  stale. The scheduler runs the jobs of different sources in parallel goroutines, in no fixed
  order. `TestIncrementalMoveToOtherSourceCallsMoveDoc` always syncs A first.
- **Failure scenario**: The user moves `notes/a.md` to `team/a.md`. Both watchers fire. If the
  `team` job runs before the `notes` job (or both run at the same time), `team` creates a new item
  and cards it again. Then `notes` marks the old item stale. The result is one stale and one new
  card, and extra LLM calls. Nothing repairs it later. This breaks FR-015 for moves between sources.
- **Recommendation**: Use the same fix as the second CRITICAL: an `active` row with the same hash
  whose file is gone on disk is a move source, in any markdown source. Add a test that syncs B
  before A.
- **Resolution**: fixed with the second CRITICAL (`findVanished`).
  `TestIncrementalMoveToOtherSourceNewSourceFirst` syncs B before A.

### [WARNING] A dropped card result loses its `llm_calls` rows, so the daily budget does not count the spend

- **Category**: Correctness
- **File**: `internal/store/cardresult.go:59`
- **Problem**: When `batchSegmentsExistTx` reports a gone segment, `ApplyCardResult` releases the
  segments and commits. It skips the `insertLLMCallTx` loop over `r.Calls`. The LLM call was made
  and paid. The daily budget (`internal/store/carder.go:188`) and the cost reports read
  `llm_calls`.
- **Failure scenario**: The user edits a large file several times while the carder works on it.
  Each edit drops the result of the batch in progress. The calls are not counted, so
  `budget.daily_usd` and `budget.daily_cards` allow more calls than the limit, and the cost report
  is too low. `TestApplyCardResultAfterDocUpdateRemovedSegment` passes `Calls` but does not check
  them.
- **Recommendation**: In the drop path, insert the `r.Calls` rows before the commit (the batch id
  stays valid as a reference). Assert the `llm_calls` row count in the race test.

### [WARNING] `MoveDoc` between sources keeps the old namespace on the cards

- **Category**: Correctness
- **File**: `internal/store/docs.go:333`
- **Problem**: `cards.namespace` is copied from the source at card time
  (`internal/store/cardresult.go:43`), and search filters by it (`internal/store/candidates.go:107`).
  `MoveDoc` changes `items.source_id`, but not `cards.namespace`. A markdown source can have the
  namespace `personal` or `work` (contracts/config-markdown.md).
- **Failure scenario**: The user moves `a.md` from a `personal` source to a `work` source. The item
  now belongs to the `work` source, but its cards stay in `personal`. A search in `work` does not
  find the note. A search in `personal` finds it with a `work` source path. New sections of the
  same file get cards in `work`, so one file has cards in two namespaces.
- **Recommendation**: In `MoveDoc`, when the namespace of the new source differs, update
  `cards.namespace` of the item in the same transaction (the FTS rows follow by trigger, if the
  namespace is indexed). Add the case to `TestMoveDocToAnotherSource`.

### [WARNING] A path that comes back with other text leaves the old stale item without a file row

- **Category**: Correctness
- **File**: `internal/collector/markdown/collector.go:280`, `internal/store/collector.go:268`,
  `internal/store/docs.go:303`
- **Problem**: R12 wants "a stale item plus a new item". `syncFile` sets `known` to the zero value
  and calls `ApplyDocUpdate` for a new item. `upsertFileTx` then hits `ON CONFLICT(source_id, path)`
  and points the existing `gone` row to the new item. The old item keeps `stale_at`, but it has no
  `source_files` row and no `file_hash` any more. `FindDocByHash` joins `source_files`, so the old
  item can never be revived. `MoveDoc` has the same effect: it deletes a `gone` row of another item
  at the target path (`DELETE ... AND item_id IS NOT ?`).
- **Failure scenario**: The user deletes `plan.md` (item X becomes stale), writes a new `plan.md`
  (item Y), and later restores the old text from git as `plan-old.md`. FR-018 says X becomes active
  again. Instead, `FindDocByHash` finds nothing, a new item Z is carded with LLM calls, and X stays
  a stale duplicate in search forever.
- **Recommendation**: Keep the file facts of a stale item apart from the path row. For example,
  store `file_hash` on the item (or keep a gone row under a tombstone path) and let
  `FindDocByHash` search stale items by that value. Add a test: delete, new text at the same path,
  then restore the old text at another path → the old item revives.

### [WARNING] A file that becomes blank or too large keeps its old active cards and is read on every pass

- **Category**: Correctness
- **File**: `internal/collector/markdown/collector.go:292`, `internal/collector/markdown/collector.go:243`
- **Problem**: For a known file whose new text is blank, `syncFile` returns after `Split` gives no
  part, with no store call. For a known file that grows above `max_file_bytes`, it returns before
  the read. In both cases the old segments and cards stay active, and the file row keeps the old
  size, mtime and hash.
- **Failure scenario**: The user empties `todo.md`. Search keeps returning the old tasks as active
  cards, with no stale mark. Each 120 s full check reads and hashes the file again, because size and
  mtime never match the stored row.
- **Recommendation**: For a known item, treat "blank now" like a delete of its content: mark the
  item stale (or delete its segments and cards), and store the new size, mtime and hash. Decide the
  rule for "too large now" in T046 (`md_too_large`); at least update the stat so the file is not
  read again. Add both cases to the incremental tests.

### [WARNING] `watch_failed` is never cleared, and a watcher that fails at start is not retried

- **Category**: Spec compliance
- **File**: `internal/app/markdown.go:271`, `internal/app/markdown.go:296`, `internal/app/markdown.go:313`
- **Problem**: `raiseMarkdownWatchFailed` writes the warning row, but no code deletes it. The
  Claude Code watcher clears the warning when the watch works again
  (`internal/collector/claudecode/watcher.go:207`). The `source_warnings` row survives a restart.
  When `w.Run` fails at start (for example, the root on a network drive is not there yet), the
  goroutine ends and the source has no watcher until the next restart.
- **Failure scenario**: One `ErrEventOverflow` during a large `git checkout` raises `watch_failed`.
  The full check repairs the state, but `status` shows "file watcher lost events" for this source
  for ever, also after restarts. Users learn to ignore the warning, so a real watcher failure is
  missed.
- **Recommendation**: Clear `watch_failed` after a successful `addTree` of the root at start, and
  after the full sync that an overflow requested has ended. Retry a failed start with a backoff (as
  the Claude Code watcher retries its roots). Add tests for both.

### [WARNING] The card view text shows no stale mark

- **Category**: Spec compliance
- **File**: `internal/mcpserver/format.go:194`
- **Problem**: FR-017 says the stale mark shows "in search results, in the card view and in MCP
  answers". `formatShortCard` adds `[stale <date>]`, but `formatCardText` (the text of MCP
  `get_card` and of CLI `memortex card`) writes only `c.Date, c.Title`. The JSON has `stale_since`,
  the text has nothing.
- **Failure scenario**: An agent calls `get_card` on a card of a deleted file and reads the text
  answer. It sees an active-looking card and acts on outdated notes.
- **Recommendation**: Use `staleTitle(c.ShortCard)+c.Title` in `formatCardText`, and add a golden
  case for a stale card.

### [WARNING] No tests for the watcher wiring of the app

- **Category**: Test quality
- **File**: `internal/app/markdown.go:243`, `internal/app/markdown.go:354`
- **Problem**: Nothing tests `startMarkdownWatchers`, the shared Collector (`markdownSet` gives one
  Collector to the factory and the watcher), the trigger mapping of `markdownJob.Run`
  (`TriggerWatcher` → `SyncDirty`, other → `SyncFull`), the overflow path (`ErrEventOverflow` →
  `watch_failed` + `TriggerManual`), or the stop function. The Claude Code set has a mapping table
  test (`internal/app/collectors_test.go:91`). AGENTS.md: "Write tests in the same change".
- **Recommendation**: Add a table test for `markdownJob.Run` with a fake syncer. Add one test that
  starts `startMarkdownWatchers` on a temp root with a short debounce and a fake trigger sink: a
  write reaches `MarkDirty` of the same Collector the factory returns; an injected overflow raises
  `watch_failed` and asks for a manual run; `stop()` returns.

### [INFO] The stale clause is always in the hot candidate query; search p95 rose

- **Category**: Performance
- **File**: `internal/store/candidates.go:115`, `internal/store/candidates.go:124`
- **Problem**: The hits CTE always has `(? = 0 OR NOT EXISTS (...))`, and the outer query always
  joins `items`. The perf tests went from about 94 ms to 164 ms (search under writes, budget 900 ms)
  and from about 86 ms to 108 ms (10,000 cards, budget 300 ms). Both are within budget. The join by
  primary key over at most the candidate cap should cost less than 1 ms (R13), so part of the rise
  can be noise of parallel test runs.
- **Recommendation**: Add the `NOT EXISTS` clause only when `ExcludeStale` is set, the same way as
  the `/*TYPES*/` clause. Measure again with `-p 1` and compare `EXPLAIN QUERY PLAN` before and
  after.

### [INFO] A watcher trigger during a running job is dropped; the dirty paths wait

- **Category**: Correctness
- **File**: `internal/app/markdown.go:283`, `internal/app/scheduler/scheduler.go:544`
- **Problem**: `handleTrigger` skips a busy source ("merged into the run that is active"). A
  `SyncDirty` run has already taken the dirty set, so paths marked during the run wait for the next
  event or for the 120 s full check. SC-001 (5 minutes) still holds.
- **Recommendation**: After `Sync` in `markdownJob.Run`, if the Collector still has dirty paths,
  ask for one more watcher run (for example, a `HasDirty()` method and a callback to the
  scheduler).

### [INFO] A move while the carder works on the file costs one extra LLM call

- **Category**: Correctness
- **File**: `internal/store/docs.go:353`, `internal/store/cardresult.go:105`
- **Problem**: `rewriteDocHeadersTx` changes `content_hash` of `processing` segments too. The
  result of that batch then fails the hash check, is dropped (and its calls are lost, see W2), and
  the segment is carded again. This is correct by option A, but it spends a call.
- **Recommendation**: Accept it, or skip the header rewrite of `processing` segments and rewrite
  them in `ApplyCardResult`. Write the accepted trade-off in research R11.

### [INFO] A revive at the same path can take another item with the same base name

- **Category**: Correctness
- **File**: `internal/collector/markdown/collector.go:269`, `internal/store/docs.go:470`
- **Problem**: For a `gone` row with the same hash, `syncFile` still goes through `FindDocByHash`,
  which prefers the same base name and then the lowest id, not the same path. With two deleted
  copies `a/x.md` (item 1) and `b/x.md` (item 2), the restore of `b/x.md` takes item 1, and
  `MoveDoc` deletes the gone row of item 2 (see W4).
- **Recommendation**: When `known.State == "gone"` and `known.FileHash == fileHash`, revive
  `known.ItemID` directly with `MoveDoc` to the same path.

### [INFO] A dirty pass treats any `Lstat` error as a deleted file

- **Category**: Correctness
- **File**: `internal/collector/markdown/changes.go:133`
- **Problem**: Every `os.Lstat` error (access denied, a transient lock) adds the path to
  `Missing`, and the file is marked stale. If the text also changed, the next pass makes a new item
  (W4).
- **Recommendation**: Add the path to `Missing` only for `errors.Is(err, fs.ErrNotExist)`; for other
  errors, keep it dirty and log `md_read_failed`.

### [INFO] A masking conflict is not detected in a dirty pass

- **Category**: Correctness
- **File**: `internal/collector/markdown/changes.go:160`
- **Problem**: `markConflicts` runs only over the dirty candidates. When only the second of two
  raw paths with the same masked path is dirty, it is compared with the stored row of the first
  file. The item gets the text of the second file. The next full pass marks the second file as a
  conflict and writes the first text back. Each round re-cards the item.
- **Recommendation**: In `scanDirty`, mark a candidate as a conflict when a stored row has the same
  masked path but the raw file of that row (found by a walk of the parent folder) is a different
  file. Or skip the dirty pass for such paths and leave them to the full check.

### [INFO] Two sources that revive one stale item at the same time leave two file rows for it

- **Category**: Correctness
- **File**: `internal/store/docs.go:308`, `internal/collector/markdown/changes.go:409`
- **Problem**: `moveFile` runs `MoveDoc` and `UpsertSourceFile` in two transactions. When two
  source jobs revive the same stale item in parallel, the second `MoveDoc` moves the row of the
  first, and the first `UpsertSourceFile` then inserts a second row for the item. A later `MoveDoc`
  of that item updates both rows to one `(source_id, path)` and fails on the unique key, every pass.
- **Recommendation**: Move the stat update into `MoveDoc` (pass size, mtime and hash), so a move is
  one transaction. Make `MoveDoc` delete the other rows of the item.

### [INFO] Possible: the read error text in the log holds the raw absolute path

- **Category**: Security
- **File**: `internal/collector/markdown/collector.go:199`
- **Problem**: Possible problem, older than this phase. `os.ReadFile` errors hold the absolute raw
  path (with the user name and folder names). `c.mask` removes secrets, not paths. R15 says log
  lines carry only the masked relative path and the error class. The new errors of this phase
  (`move doc`, `find doc by hash`) carry only masked paths.
- **Recommendation**: Log the error class (`errors.Is(err, fs.ErrPermission)` and so on) and not
  `err.Error()`, or strip the root from the text. T046 is a good place for this.

### [INFO] `@spec` tags point at the wrong requirements

- **Category**: Maintainability
- **File**: `internal/store/docs.go:258`, `internal/store/docs.go:277`, `internal/store/docs.go:404`,
  `internal/store/docs.go:448`, `internal/store/docs.go:485`, `internal/search/rank.go:80`,
  `internal/store/cardresult.go:20`
- **Problem**: In this feature, FR-008 is "one segment per small file" and FR-006 is "overlapping
  sources". The move, stale, revive and disable code implements FR-015, FR-016, FR-018 and FR-021.
  The stale ranking and fields implement FR-017 (tagged FR-016 in `rank.go`, `search.go`,
  `handlers_read.go`, `format.go` and `app/search.go`).
- **Recommendation**: Change the tags to the IDs above.

## Positives

- Every new store method runs in one transaction with a deferred rollback. `MoveDoc` checks the
  item, moves the file row, sets `folder_id` from the new source, sets or clears `repo_id`, clears
  `stale_at` and rewrites the `File:` header and the hash of each segment, all in one commit.
  `DisableMarkdownSource` keeps an earlier `stale_at`.
- Option A is implemented as decided: the segment check uses id, item id and the content hash (it
  catches a reused SQLite rowid), the result is dropped with nil ids and a nil error, and the
  surviving segments go back to `pending` with `batch_id` NULL. The race test proves that
  `NextBatch` returns them again.
- `ExcludeStale` filters in the hits CTE, before `LIMIT`, so `--no-stale` and `include_stale: false`
  keep the result list full. The stale factor reads `search.stale_pct` with a range check and a
  default of 30, and the migration seeds the setting.
- `MarkDirty` and `takeDirty` share one mutex, a failed dirty sync puts its paths back, and the
  scheduler busy flag keeps a full and a dirty run of one source from running at the same time.
- The watchers stop (cancel plus `WaitGroup`) after the API and before `lc.Stop`, so no watcher
  writes to a closing store. `raiseMarkdownWatchFailed` skips the write when the context has ended
  and never logs a path or the cause text.
- The move log line has only the masked path and the two source names. No new log line or
  warning carries file text.
- The stale fields follow the contract: `stale_since` in UTC RFC 3339 with `omitempty` in API, MCP
  and CLI JSON, and the CLI and MCP search lines start with `[stale YYYY-MM-DD]`.

REVIEW_RESULT: critical=2 warning=8 info=9 report=specs/031-markdown-source/reviews/phase-4-workflow-kit-review.md
