# Code Review: Phase 7

**Date**: 2026-11-28
**Feature**: specs/031-markdown-source
**Scope**: git diff 031-markdown-source...HEAD (branch `phase/7-031-markdown-source`, tasks T044–T047)
**Files reviewed**: 9
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md (US5, FR-029…FR-034, NFR-06, SC-009), tasks.md (Phase 7), research.md (R16, R17),
data-model.md ("Counters per source", `sources.cursor`), contracts/status-search-mcp.md, the scheduler
(`internal/app/scheduler/scheduler.go`, busy flag per source), the markdown job and watcher wiring
(`internal/app/markdown.go`), the walk and dirty scan (`internal/collector/markdown/walk.go`,
`changes.go`), the warning store (`internal/store/warnings.go`), the general status code
(`internal/app/status.go`, `internal/api/handlers_read.go`), CLAUDE.md, AGENTS.md and the Phase 6
review. The full test suite was not run (another run was in progress). The CRITICAL finding and
several WARNING and INFO findings were proven with throwaway tests that were added to the packages
only through `go test -overlay` (no file was written to the repository).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 2 | 2 |
| Correctness | 0 | 3 | 2 |
| Security | 0 | 1 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **7** | **7** |

## Must fix (CRITICAL)

### [CRITICAL] The time of the last full check is never written, so `status` always shows "checked never"

- **Category**: Spec compliance (contracts/status-search-mcp.md `checked 14:02` and `last_check_at`;
  data-model.md `sources.cursor` = "time of the last full check"; T045 "checked time")
- **File**: `internal/app/status.go:759`, `internal/collector/markdown/collector.go:180`,
  `internal/app/markdown.go:474`
- **Problem**: `markdownStatus` reads the last check time from `sources.cursor`. No production code
  writes the cursor of a markdown source. The only callers of `SetSourceCursor` are the Claude Code
  rebuild (`internal/collector/claudecode/rebuild.go:95`) and the profile collector
  (`internal/collector/profile/collector.go:138`). The scheduler and `markdownJob.Run` do not write it,
  and `Sync` does not write it. The only other SQL that touches the column is `SetSourceCursor`
  itself (checked twice, by a grep for every `cursor` write in `internal/`).
- **Failure scenario**: Proven with an overlay test in `internal/collector/markdown`: after a
  successful `SyncFull` of a root with one good file, `SourceCursor` returns an empty string. In the
  daemon, every markdown line of `memortex status` ends with `checked never`, and `/status` never has
  `last_check_at`, also after hours of full checks. The tests do not see this: `newMdStatusEnv`
  (`internal/app/status_markdown_test.go:141`, `:152`) seeds the cursor with `SetSourceCursor`
  directly.
- **Recommendation**:
  1. Write the cursor at the end of a successful full pass: in `Collector.Sync`, when
     `mode == SyncFull` and the pass got past `checkRoot` and returned no error, call
     `SetSourceCursor(ctx, SourceID, now.UTC().Format(time.RFC3339))` (add the method to `docStore`).
     Do not write it for a dirty pass or for a missing root (the root was not checked).
  2. Add a collector test: the cursor is empty before the first full pass, set after it, unchanged
     after a dirty pass and after a pass with a missing root.
  3. Add one end-to-end status test that runs a real markdown job (or `Collector.Sync` plus the
     scheduler record) and then reads `status`, instead of seeding the cursor and the sync runs.
- **Resolution**: Fixed. A successful full pass writes the cursor (UTC, RFC 3339); a dirty pass, a
  missing root and an unreadable root do not. Tests: `TestFullPassWritesCheckCursor` and
  `TestStatusMarkdownShowsCheckTimeOfARealPass` (a real markdown job, then `status` and `/status`).

## Findings

### [WARNING] Skipped and error counters come from the last run of any trigger, so a watcher pass resets them to 0

- **Category**: Correctness (data-model.md "Counters per source": "of the last full `sync_runs` row")
- **File**: `internal/store/docs.go:619`, `internal/store/docs.go:621`
- **Problem**: `DocCounters` takes `segments_skipped` and `parse_errors` from the last finished
  `sync_runs` row of the source. It does not filter on `trigger`. A watcher run is a dirty pass: it
  counts only the files it looked at. The bad files that the pass did not see stay in `c.bad`, and
  their warnings stay active.
- **Failure scenario**: Proven with an overlay test: a full pass over `ok.md` and a binary `bin.md`
  gives `ParseErrors = 1`; the user then saves `ok.md`, and the watcher pass gives `ParseErrors = 0`
  while `md_not_text` is still raised. `status` then prints `0 skipped  0 errors` with a
  `warning: md_not_text: bin.md: ...` line below it. The numbers jump back after the next full pass
  (up to 2 minutes), and back to 0 after the next save. The panel and the tray show the same flicker.
- **Recommendation**: Add `AND trigger <> 'watcher'` to both subqueries (the scheduler stores
  `watcher` for a dirty pass), or store the counters of the last full pass in the cursor value.
  Add a store test with a full run followed by a watcher run.
- **Resolution**: Fixed. `DocCounters` reads the last finished run with a trigger other than
  `watcher`, through the `(source_id, started_at)` index. Test: `TestDocCountersIgnoreWatcherRuns`.

### [WARNING] Frontmatter errors count only in the pass that reads the file, so `errors` drops while the warning stays

- **Category**: Correctness (contracts/status-search-mcp.md: `md_frontmatter` → counter "errors";
  US5 scenario 5)
- **File**: `internal/collector/markdown/collector.go:516`, `internal/collector/markdown/collector.go:592`
- **Problem**: `res.ParseErrors++` for a frontmatter problem runs only after the file was read. A
  full pass returns early for an unchanged file (`unchanged(known, cand)`), so the file is not
  counted. Not-text files are counted on every pass (`sameBad`, line 508), and too large files are
  counted on every pass (line 500), so the counters mix two meanings.
- **Failure scenario**: Proven with an overlay test: a file with an unclosed frontmatter list gives
  `ParseErrors = 1` on the first full pass and `ParseErrors = 0` on the second full pass;
  `md_frontmatter` is still raised. `status` shows `0 errors` with an active `md_frontmatter` warning
  from the second full check on (about 2 minutes after the daemon start).
- **Recommendation**: Count frontmatter errors from the store, not from the pass: in `DocCounters`,
  add the number of active files with a stored frontmatter error (the data that `FrontmatterErrors`
  reads), or count them in every full pass from the same store query. Then define "errors" as "files
  that are bad now", for every kind, and write that rule in data-model.md.
- **Resolution**: Fixed in code. Every full pass adds the stored frontmatter-error count to
  `ParseErrors`, without double counting the files read in that pass. Test:
  `TestFrontmatterErrorsCountOnEveryFullPass`. Still open: the "files that are bad now" rule is not
  yet written in data-model.md.

### [WARNING] Only the first 8 KB are checked, so a file in a wrong encoding is indexed with replacement characters

- **Category**: Spec compliance (FR-030 "a file that is not valid text (… an unknown encoding) MUST
  make no card"; spec assumption "Other encodings count as not valid text")
- **File**: `internal/collector/markdown/collector.go:364`
- **Problem**: `textProblem` validates only the head (research R16). The whole file is already in
  memory (`raw`, at most `max_file_bytes`, default 1 MiB), so the 8 KB limit saves no read. Bytes that
  are not UTF-8 after the head go on: the pipeline turns them into U+FFFD, so nothing crashes, but the
  text is damaged and no counter or warning tells the user.
- **Failure scenario**: Proven with an overlay test: a file with about 11 KB of ASCII text and one
  Latin-1 byte at the end gives an item, `ParseErrors = 0`, no `md_not_text`, and a segment that holds
  U+FFFD in place of the accented letter. Real case: a long English note exported from an old tool in
  Windows-1252 with a name or a quote with an accent on page 3. The card and the search text hold
  broken words, and the LLM gets them.
- **Recommendation**: Run `utf8.Valid(raw)` on the whole file (about 0.1 ms per MiB) and keep the NUL
  check on the head. Update R16. Add a test with the bad byte after 8 KB and a test with a rune cut at
  the 8 KB border.
- **Resolution**: Fixed in code. `textProblem` validates UTF-8 on the whole file and keeps the NUL
  check on the first 8 KB; a BOM still works. Test: `TestTextProblemChecksWholeFile`. Still open: R16
  in research.md still describes the 8 KB UTF-8 check.

### [WARNING] The read-error log line holds the absolute path from the OS error

- **Category**: Security (privacy; T044 "warnings and log lines hold only the masked relative path and
  the error class"; contract log line `path=bin/data.md`)
- **File**: `internal/collector/markdown/collector.go:422`
- **Problem**: After `skipBad` logs the correct line, a second line `markdown read error` logs
  `c.mask(err.Error())`. `os.ReadFile` returns a `*fs.PathError` whose text holds the absolute path.
  `redact.Default()` has no rule for home folders, so the user folder name stays. The same line also
  logs store errors (any error of `syncFile`), not only read errors.
- **Failure scenario**: Proven with an overlay test with a realistic `*fs.PathError` (a sharing
  violation, as Windows gives for a file that another program holds open). The log got
  `error="read file: open C:\Users\<user>\AppData\Local\Temp\[REDACTED:high_entropy]\002\locked.md: The process cannot access the file …"`.
  The warning itself is correct (`locked.md: read error`). With a file in a folder named after a
  customer or a project, the log holds that name in full, outside the relative path rule. The test
  in `badinput_test.go` uses `errors.New("simulated sharing violation")`, which has no path, so it
  cannot see this.
- **Recommendation**: Log only the error class: unwrap `*fs.PathError` and log `pe.Op` and
  `pe.Err` (for example `errors.Is(err, fs.ErrPermission)` → "permission denied"; else the
  `syscall.Errno` text), never `err.Error()`. Merge the two lines into the one `markdown file skipped`
  line of the contract. Change the test to return a `*fs.PathError` with the absolute name and to
  check that the log has no part of the root.
- **Resolution**: Fixed. Read errors log one `markdown file skipped` line with the masked relative
  path and an error class (`not found`, `permission denied`, an OS error number, or `other`). The
  missing-root log line no longer holds the absolute root. Tests: `TestReadErrorLogHasNoAbsolutePath`
  (with a `*fs.PathError`) and `TestMissingRootLogHasNoAbsolutePath`.

### [WARNING] An unreadable root or subfolder fails the whole pass and gives no warning

- **Category**: Spec compliance (FR-033 "a configured source path that does not exist **or cannot be
  read** MUST give a warning in `status`"; US5 "Everything else keeps working")
- **File**: `internal/collector/markdown/walk.go:67`, `internal/collector/markdown/collector.go:258`
- **Problem**: `checkRoot` tests only `os.Stat` + `IsDir`. A root that exists but cannot be listed
  passes the check. `Walk` then returns the first `ReadDir` error (`if err != nil { return err }`,
  before the root test), so `Sync` returns an error: no file is synced, no `root_missing` warning is
  raised, and the job is only "failed". The same happens for one unreadable subfolder: one folder
  without the read right stops every full pass and every dirty pass that walks the root
  (`addDirCandidates`).
- **Failure scenario**: A user points a source at `Documents`; it has a subfolder with an ACL that
  denies the user (a folder copied from another machine or a profile folder). From then on, no new or
  changed note in any other folder is indexed, and `status` shows only a failed sync, not a warning
  that names the folder. No card is marked stale (good), but the source is dead.
- **Recommendation**: In `Walk`, skip a subfolder whose `ReadDir` fails (`filepath.SkipDir`), record
  it as a bad entry (kind `md_read_failed`, reason "folder cannot be read") and keep walking. In
  `checkRoot`, also open the root (`os.ReadDir` with a limit of 1 or `os.Open` + `Readdirnames(1)`);
  on failure raise `root_missing` with "root folder cannot be read: <path>" and stop the pass without
  an error. Important: a full pass that skipped a folder must not mark the files under it gone —
  treat them like the missing-root case (add the folder to an "unknown" set that `goneFiles` skips).
- **Resolution**: Fixed. A root that cannot be listed raises `root_missing` ("root folder cannot be
  read"), the pass returns nil and nothing becomes stale. An unreadable subfolder is skipped, counted,
  and raised as `md_read_failed` with the masked relative folder path; `goneFiles` skips the files
  under it. Tests: `TestUnreadableRootRaisesRootMissing` and `TestUnreadableSubfolderIsSkippedNotStale`
  (full and dirty pass each).

### [WARNING] Warnings of a removed source stay forever

- **Category**: Correctness
- **File**: `internal/store/docs.go:537`, `internal/app/status.go:954`, `internal/api/handlers_read.go:387`
- **Problem**: `DisableMarkdownSource` disables the row, marks files gone and items stale, but does
  not delete the `source_warnings` rows of the source. After the start, no collector exists for that
  source, so nothing ever clears them. The new markdown block hides a disabled source (correct per
  contract), but the general `sources:` block of `status` and the `warnings` array of `/status` list
  every warning of every source.
- **Failure scenario**: The notes drive is disconnected, so the source has `root_missing` and a few
  `md_not_text` rows. The user removes the entry from the config and restarts. `status` keeps
  printing `warning root_missing: root folder not found: …` under the disabled source, and the panel
  and tray keep a warning state, with no way to clear it except a database edit. Before this phase,
  only `md_frontmatter` and `watch_failed` had this problem; the four new kinds make it common.
- **Recommendation**: In the `DisableMarkdownSource` transaction, run
  `DELETE FROM source_warnings WHERE source_id = ?`. Add the check to the existing removed-source test.
- **Resolution**: Fixed. `DisableMarkdownSource` deletes the source's warnings in the same
  transaction. Test: `TestDisableMarkdownSourceClearsWarnings`.

### [WARNING] The tests miss the state machine of `c.bad` and the production status path

- **Category**: Test quality (AGENTS.md "core logic is test-first"; constitution VI)
- **File**: `internal/collector/markdown/badinput_test.go:130`, `internal/collector/markdown/badinput_test.go:315`,
  `internal/app/status_markdown_test.go:127`, `internal/app/status_markdown_test.go:139`
- **Problem**:
  - T044 has one full-pass test per kind. No test covers a dirty pass (`mergeBad`): a bad file that
    becomes good, a bad file that is deleted, a deleted folder with bad files under it, a dirty pass
    that does not touch the bad file (the warning must stay), or a restart.
  - No test covers the "(+N more)" message, the quiet skip of an unchanged not-text file without a new
    read (`sameBad`), the BOM, a rune cut at 8 KB, or a UTF-16 file.
  - `TestBadInputMissingRootRaisesWarningWithoutError` starts with a missing root. It never indexes
    files first, so the most important property of FR-033 is not kept by a test: a root that goes
    away (a disconnected drive, OneDrive offline) must not make any card stale. It works today
    (checked with an overlay test: full pass and dirty pass with the root renamed away give 0 stale
    items and 0 gone files), but a refactor can break it silently.
  - The read-error test uses an error without a path (see the log WARNING).
  - The status tests seed `sync_runs` and the cursor directly, so no test goes from a real pass to
    `status`. This hid the CRITICAL finding and the watcher-run WARNING.
  - `DocCounters`, `textProblem` and `mergeBad` have no unit test.
  - T047 changed the T045 red test from 3 files to 2. The change is correct (data-model.md: a gone
    file is not counted, and `MarkDocsStale` makes `a.md` gone), but the setup comment at
    `status_markdown_test.go:127` still says "three indexed files". `displayRoot` is correct and
    matches the Phase 6 rule (stored with `redact.Secrets()`, shown with `redact.Default()`), but it
    copies the production expression, so it checks the composition and not the result.
- **Recommendation**: Add table tests for `textProblem` (BOM, cut rune at the border, NUL after the
  head, UTF-16 with a BOM, bad byte after 8 KB) and for the `c.bad` transitions above, including a
  restart (a second `Collector` on the same store). Add "index, then remove the root, then full and
  dirty pass: nothing stale, nothing gone". Add a `DocCounters` store test with a watcher run, a gone
  file, a file without a hash and two sources. Add one status test that runs a real pass. For
  `displayRoot`, assert one literal expected value for a fixed test path as well.
- **Resolution**: Partly fixed. The fixes above add tests for `textProblem`, `DocCounters` with a
  watcher run, an unreadable root and subfolder, and a real pass through to `status`. The setup comment
  is corrected. Still open: the `c.bad` dirty-pass and restart transitions, the "(+N more)" message,
  UTF-16, "index, then remove the root", and a literal value for `displayRoot`.

### [INFO] A restart whose first pass is a watcher pass clears the warnings of files it did not see

- **Category**: Correctness
- **File**: `internal/collector/markdown/collector.go:426`, `internal/collector/markdown/collector.go:313`
- **Problem**: After a restart, `c.bad` is empty. If the first pass is a dirty pass, `mergeBad`
  keeps it almost empty, and `syncBadWarnings` clears every kind in the store (the first
  `setWarning` per kind always writes).
- **Failure scenario**: Proven with an overlay test: `bin.md` is bad, a new collector runs a dirty pass
  for `ok.md`, and `md_not_text` is gone; the next full pass raises it again. A warning flickers for up
  to 2 minutes after a restart, and the warning hook fires twice.
- **Recommendation**: Skip `syncBadWarnings` until the first full pass of this collector has run (a
  `fullDone` flag), or run the first pass after start as a full pass.

### [INFO] Kind and counter do not match for a path conflict and for store errors

- **Category**: Correctness (contract table: `md_read_failed` → counter "errors")
- **File**: `internal/collector/markdown/collector.go:493`, `internal/collector/markdown/collector.go:415`
- **Problem**: A path conflict raises `md_read_failed` but adds to `SegmentsSkipped` ("skipped").
  Any error of `syncFile` that is not a cancel (a store write that fails with `SQLITE_BUSY`, a failed
  `GetItem`) is recorded as `md_read_failed` with the reason "read error", although the file was read.
- **Recommendation**: Count the conflict in `ParseErrors`, or give it its own reason and write the
  mapping in the contract. Record only real read errors (`readFile` failures) as `md_read_failed`;
  return a store error from the pass or log it under its own message.

### [INFO] A stored file that turns bad keeps its old cards active

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/collector.go:500`, `internal/collector/markdown/collector.go:529`
- **Problem**: When an indexed file grows above `max_file_bytes` or is saved in UTF-16, the pass skips
  it and keeps the stored row as it is. Its old cards stay active, not stale, and rank as current.
- **Failure scenario**: A user opens `plan.md` in a tool that saves UTF-16 and adds a new decision.
  Search keeps returning the old plan as a fresh card, with no stale mark, while `status` says the file
  is skipped.
- **Recommendation**: Get a decision: either mark the item stale while the file is bad (and revive it
  when the file is good again; the hash path already handles this), or write the current rule in the
  user guide (T051).

### [INFO] Status display: duplicate warnings, no padding, time without a date

- **Category**: Maintainability
- **File**: `internal/app/status.go:954`, `internal/app/status.go:959`, `internal/app/status.go:790`,
  `internal/app/status.go:792`
- **Problem**:
  - Every markdown warning is printed twice: once under the `sources:` block and once in the
    `Markdown sources:` block.
  - The contract shows aligned columns; the format pads only the name (`%-10s`), so the scope and the
    counters move with the root length.
  - `checked 14:02` has no date. When the last full check was days ago (the root was missing), the
    line looks current.
- **Recommendation**: Do not print the warnings of markdown sources in the general block, or point to
  the markdown block. Pad the root column (or put it last). Show the date when the check is not from
  today.

### [INFO] `DocCounters` scans more than its comment says, and `sync_runs` has no retention

- **Category**: Performance
- **File**: `internal/store/docs.go:607`, `internal/store/docs.go:613`
- **Problem**: `EXPLAIN QUERY PLAN` (overlay test) shows: `source_files` uses `idx_source_files_state
  (state=?)`, so it reads the active files of every source, not `(source_id, path)` as the comment
  says; each of the two `sync_runs` subqueries reads every run of the source through
  `idx_sync_runs_source_time` and sorts them in a temporary B-tree (`ORDER BY id` does not match the
  index). `sync_runs` is never pruned, and a markdown source adds at least 720 timer rows per day plus
  the watcher rows. The `status` command and every `/status` poll from the panel and the tray run this
  once per source. The existing `LastSyncRuns` already scans the whole table, so the new cost is not
  the largest, but it grows with every day of uptime.
- **Recommendation**: Use one subquery with `ORDER BY started_at DESC LIMIT 1` (it matches the index)
  and the trigger filter of the first WARNING; force the `(source_id, path)` unique index for the file
  count or add `(source_id, state)`; fix the comment. Add `sync_runs` retention to the backlog
  (GitHub issue with the `backlog` label).

### [INFO] Possible: the root is masked for display with `redact.Default()`, so a long folder name is hidden

- **Category**: Spec compliance (FR-033 "a warning in `status` that names the path")
- **File**: `internal/collector/markdown/collector.go:264`, `internal/app/status.go:736`
- **Problem**: Possible problem. The `root_missing` message and the status root use
  `redact.Default()`, which includes the `high_entropy` rule. The Phase 6 review measured that plain
  long folder names with a digit (for example a 40-character project name with a year) are masked.
  The warning then reads `root folder not found: <parent>\[REDACTED:high_entropy]` and does not name
  the folder that is missing. This follows the Phase 6 decision (mask at display time), and it is
  fail safe.
- **Recommendation**: Show the source name next to the path in the `root_missing` message (the user
  knows the name from the config), so the warning names the source even when the path is masked.

### [INFO] Stale comment, unclear UTF-16 reason, and a lock that ignores the context

- **Category**: Maintainability
- **File**: `internal/collector/markdown/collector.go:122`, `internal/collector/markdown/collector.go:382`,
  `internal/collector/markdown/collector.go:181`
- **Problem**:
  - The comment of `warned` names a `warnInit` field that does not exist.
  - A UTF-16 file (PowerShell 5.1 `>` redirection and old Notepad "Unicode" save) gets the reason
    "not a text file (NUL byte)" (checked with an overlay test). The rule follows the spec, but the
    reason does not tell the user what to do.
  - `syncMu.Lock()` does not watch `ctx`. Today this is safe: the scheduler never starts a second run
    of a busy source, and `Sync` checks `ctx` early, so a waiter that gets the lock after a cancel
    returns fast. It matters only if a second caller (a CLI sync or a test) waits behind a long first
    full pass.
- **Recommendation**: Fix the comment. Detect a UTF-16 BOM (`FF FE` or `FE FF`) and use the reason
  "UTF-16 text; save the file as UTF-8". Keep the lock, and write in its comment that the scheduler
  busy flag is the main guard.

## Positives

- FR-033 safety: a missing root stops the pass before any scan. Nothing is marked stale or gone, a
  dirty pass puts its paths back, and `Sync` returns nil (checked with an overlay test: index two
  files, rename the root away, run a full pass and a dirty pass → 0 stale items, 0 gone files).
  `findVanished` → `fileVanished` returns false when the other source's root is missing, so a
  disconnected source cannot lose its items to a copy in another source. A root that disappears in the
  middle of a walk makes `Walk` fail, so the pass returns an error and marks nothing.
- `c.bad` transitions work for the common cases (overlay tests): a bad file fixed with the same size
  is read again and the warning clears; deleting a folder with a bad file clears the warning in the
  dirty pass (prefix delete on the masked path); a full pass replaces the whole set, so excluded or
  renamed files clear after at most one full check; a canceled pass does not touch `c.bad`.
- `setWarning` writes once per kind after start (clears rows of an earlier run) and then only on a
  change, so an idle pass costs no write. No other writer clears the four kinds, so the cache cannot
  go out of sync with the table in the running daemon.
- Lock order is safe: `Sync` takes `syncMu` and then `mu` (through `MarkDirty`, `takeDirty`,
  `markFrontmatterDirty`); nobody takes them in the other order, and the watcher uses only `mu`.
- `textProblem` handles a BOM and a rune cut at the 8 KB border correctly; the size limit uses the
  stat and reads nothing; an unchanged not-text file is not read again.
- Warning messages hold the masked relative path and a fixed reason, never file text; the path
  conflict test checks that no raw token reaches the log or the warning.
- `/status` keeps `markdown` out when there is no source (SC-009), uses `[]` for an empty warning
  list, and old clients ignore the field. A disabled source is not listed in the markdown block.

REVIEW_RESULT: critical=1 warning=7 info=7 report=specs/031-markdown-source/reviews/phase-7-workflow-kit-review.md
