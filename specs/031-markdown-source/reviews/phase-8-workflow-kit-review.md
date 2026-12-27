# Code Review: Phase 8

**Date**: 2026-11-28
**Feature**: specs/031-markdown-source
**Scope**: git diff 031-markdown-source...HEAD (branch `phase/8-031-markdown-source`, tasks T048–T051 and T053;
T052 is manual and not done)
**Files reviewed**: 13
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md (FR-007, FR-013, SC-001, SC-005, SC-007, assumptions), tasks.md (Phase 8, T003), research.md
(R16, R17), data-model.md ("Counters per source"), contracts/config-markdown.md, the constitution (II, VI), the
watcher and its app wiring (`internal/collector/markdown/watcher.go`, `internal/app/markdown.go`), the scheduler
trigger path (`internal/app/scheduler/scheduler.go`), the fsnotify v1.10.1 Windows backend (`backend_windows.go`,
`readEvents`), the config resolver (`internal/config/config.go`, `internal/config/markdown.go`), the scope reasons
(`internal/app/scope.go`), the glob compiler, the CI workflows (`.github/workflows/check.yml`), `mise.toml`,
`hk.pkl`, CLAUDE.md, AGENTS.md and the Phase 7 review. The full test suite was not run (another run was in
progress). Both CRITICAL findings were read twice and proven with throwaway tests that were added to the packages
only through `go test -overlay` (no file was written to the repository). Three other overlay probes measured the
watcher under a burst and the secrets places that T049 does not cover.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 2 | 1 | 1 |
| Correctness | 0 | 2 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 3 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **2** | **6** | **6** |

## Must fix (CRITICAL)

### [CRITICAL] `[markdown] max_segment_chars` and `max_file_bytes` have no effect

- **Category**: Spec compliance (spec assumption "Both are config values"; contracts/config-markdown.md lines 10
  and 13; R16 "a file above `markdown.max_file_bytes` … is skipped"; user guide written in T051)
- **File**: `internal/app/markdown.go:38`, `internal/app/markdown.go:52`, `internal/config/config.go:230`,
  `internal/config/config.go:235`, `internal/collector/markdown/config.go:59`, `docs/markdown-source.md:37`,
  `docs/markdown-source.md:95`
- **Problem**: `resolveMarkdown` checks the two values and stores them in `cfg.MarkdownMaxSegmentChars` and
  `cfg.MarkdownMaxFileBytes`. No code outside `internal/config` reads these fields (checked twice, by a grep for
  both names in `internal/` and `cmd/`). `markdownRowConfig` has only `root` and `exclude`, so the `config_json`
  of the source row never holds the limits. `markdown.ParseConfig` then always applies the defaults 8000 and
  1048576. The user guide (T051) documents the two keys as working and tells the user to "raise
  `max_file_bytes`" to fix `md_too_large`.
- **Failure scenario**: Proven with an overlay test in `internal/app`: a config with `MarkdownMaxFileBytes = 1024`
  and `MarkdownMaxSegmentChars = 1000`, a 4 KB file and a 4,600-character file with three `##` sections. After a
  real job run, `config_json` is `{"root":"…"}`, there are 0 `md_too_large` rows, and there are 2 segments (one per
  file, no split). A user with a 3 MB meeting log follows the guide, sets `max_file_bytes = 4194304`, restarts,
  and the file stays skipped with `md_too_large` forever. A user who lowers `max_segment_chars` to get smaller
  cards sees no change.
- **Recommendation**:
  1. Add `max_segment_chars` and `max_file_bytes` to `markdownRowConfig` and fill them from
     `cfg.MarkdownMaxSegmentChars` and `cfg.MarkdownMaxFileBytes` in `syncMarkdownSources` (the JSON names already
     match `markdown.configJSON`).
  2. Add an app test like the probe: a config with low limits gives `md_too_large` and a split.
  3. Decide what a changed threshold does to files that did not change: a full pass does not read them (same size
     and mtime), so they keep the old split until they change. Write that rule in the guide, or re-split when the
     stored threshold differs.
- **Resolution**: Fixed. `markdownRowConfig` carries `max_segment_chars` and `max_file_bytes` from the config;
  `TestMarkdownLimitsReachTheCollector` checks `md_too_large` and the split with low limits. The guide says that
  unchanged files keep their old split until they change.

### [CRITICAL] Markdown config errors are never reported; a broken entry silently makes all its cards stale

- **Category**: Spec compliance (FR-007 "Errors in the markdown source config MUST be reported with the file, the
  line and the column, in the same way as other `config.toml` errors")
- **File**: `internal/config/config.go:242`, `internal/config/markdown.go:183`, `internal/config/markdown.go:261`,
  `internal/app/markdown.go:144`, `internal/app/markdown.go:159`, `docs/markdown-source.md:34`
- **Problem**: `resolveMarkdown` collects every problem in `cfg.MarkdownProblems` and drops the broken entry. No
  code outside `internal/config` reads `MarkdownProblems` (checked twice, by a grep over the whole repository:
  only `internal/config/*.go` and its tests). The daemon, `status` and `doctor` never show it, and no log line
  holds it. At start, `disableRemovedMarkdownSources` builds its `wanted` set from `cfg.MarkdownSources` (the valid
  entries only), so an entry that existed before and is now broken is treated as removed:
  `DisableMarkdownSource` disables the row, marks every file gone and every item stale, and deletes the source's
  warnings. The guide (T051) says "Memortex reports the file, the line and the column."
- **Failure scenario**: A user edits a working entry and writes `namespace = "Personal"` (capital P) or a relative
  path. After the restart, the source is silently disabled, all its cards are stale and rank at 30%, `status`
  hides the disabled source (Phase 7 contract), and nothing anywhere says why. The removed-entry path is proven by
  the existing `TestMarkdownLifecycleRemovedEntryDisablesSource`; the drop of a broken entry is at
  `internal/config/markdown.go:261` (`if bad { continue }`).
- **Recommendation**:
  1. At daemon start, log every `MarkdownProblems` entry at warn level with `Error()` (file:line:column), as the
     other config errors are shown.
  2. Show them in `status` and `doctor` (a config warning line), so the user sees them without the log.
  3. Do not disable a source whose entry is present but broken: pass the names (or positions) of broken entries
     to `disableRemovedMarkdownSources` and skip those rows, so a typo does not make every card stale. Write the
     rule in contracts/config-markdown.md.
  4. Add an app test: a valid entry, a restart with the same entry broken → a reported problem, and the source row
     is not disabled (or, if disabling is kept, the problem is reported).
- **Resolution**: Fixed (report part). The daemon logs every `MarkdownProblems` entry at warn level at start,
  and `memortex status` shows a `config error: file:line:column` line (masked with the key redactor). The disable
  stays, because spec FR-007 says "A broken source entry MUST be disabled"; the guide now says that its cards are
  stale until the entry is fixed. Tests: `TestMarkdownConfigProblemsAreLogged`,
  `TestStatusShowsMarkdownConfigProblems`, `TestMarkdownBrokenEntryIsDisabledAndReported`. Open: `doctor` does
  not show config problems (it has no config check today).

## Findings

### [WARNING] The `watch_failed` warning of a markdown source is never cleared, and the guide gives a wrong fix

- **Category**: Correctness (contracts/status-search-mcp.md line 45 "the watcher cannot start or lost events")
- **File**: `internal/app/markdown.go:433`, `internal/app/markdown.go:445`, `docs/markdown-source.md:94`,
  `docs/design/architecture.md:363`
- **Problem**: `raiseMarkdownWatchFailed` raises `watch_failed`. No markdown code clears it: the collector clears
  only `root_missing` and the `md_*` kinds (`badKinds`, `collector.go:148`, `frontmatter.go:347`). The only delete
  is `DisableMarkdownSource` (`internal/store/docs.go:560`). The row is in the database, so a restart does not clear
  it either. The Claude Code watcher clears its own `watch_failed` when the watches are back
  (`internal/collector/claudecode/watcher.go:207`), so the markdown source behaves differently. The guide says
  "Wait for the next full check. If the warning stays, restart the daemon." Neither step clears it. The
  architecture text says "The collector raises and clears them" for a list that includes `watch_failed`.
- **Failure scenario**: One overflow (made more likely by the 4 KB buffer of T048) or one folder that cannot be
  watched raises `watch_failed`. From then on `status`, `/status`, the panel and the tray (yellow icon, FR-70)
  show a watcher problem forever, also after the next full check that healed the lost events and after a restart.
  The user follows the guide and nothing changes.
- **Recommendation**: Clear `watch_failed` of the source after the next successful full pass that follows an
  overflow (the pass that the overflow asked for), and at watcher start when every watch was added. Keep it while
  the watcher cannot start. Fix the guide row ("the next full check clears it") and the architecture sentence.
  Add an app test: overflow → warning; full pass → no warning.
- **Resolution**: Fixed. A full pass without error clears `watch_failed` when the watcher is up and no watcher
  error came during the pass; a watcher start that added every watch clears it too. A folder that cannot be
  watched keeps it. Guide and architecture text fixed. Tests: `TestMarkdownWatchFailedClearedByFullPass`,
  `TestMarkdownWatchFailedStaysWhileFolderNotWatched`, `TestMarkdownFullPassThatBeganBeforeTheErrorDoesNotClear`,
  `TestWatcherCallsStartedHandlerOnce`.

### [WARNING] The overflow path is not tested end to end, and the full check it asks for can be dropped

- **Category**: Correctness (FR-013; watcher.go comment "An overflow already makes the daemon run a full check")
- **File**: `internal/collector/markdown/watcher.go:19`, `internal/collector/markdown/watcher.go:276`,
  `internal/app/markdown.go:394`, `internal/app/scheduler/scheduler.go:543`,
  `internal/app/scheduler/scheduler.go:432`
- **Problem**:
  - The signal itself is sound. In fsnotify v1.10.1 on Windows, a `ReadDirectoryChangesW` buffer overflow
    completes with 0 bytes, and `readEvents` sends `ErrEventOverflow` (`backend_windows.go:581`). The kernel buffer
    of a folder has the size of the first user buffer, so 4 KB is the real limit. `Events` is unbuffered, so a slow
    Run loop makes overflow more likely, but the overflow is still reported.
  - The full check is not sure. `onErr` calls `sched.TriggerWith(id, TriggerManual)`. `handleTrigger` skips a busy
    source ("merged into the run that is active", `scheduler.go:543`), and a busy run may be a watcher (dirty) run
    that does not walk the root. `send` also drops the request when the queue is full (`scheduler.go:432`). The
    lost events then wait for the timer full check (up to 120 s). This stays inside SC-001 (5 minutes), but the
    comment and `architecture.md:339-341` promise more.
  - fsnotify reports a second kind of loss, "Windows system assumed buffer larger than it is, events have likely
    been missed" (`backend_windows.go:658`), as a plain error. `onErr` raises `watch_failed` for it but asks for no
    full check.
  - The Phase 4 review (W8) asked for a test of the overflow path. The only test is
    `watcher_test.go:198`: it injects `ErrEventOverflow` into the watcher and checks that the handler gets it. No
    test checks `onErr` in `startMarkdownWatchers`: the warning, the full-run trigger, or the busy case.
- **Measured** (overlay probes on the review machine, local NTFS SSD, Windows 11): a burst of 50, 500, 2,000 and
  4,000 new files in one folder (one writer, and 16 parallel writers with two writes per file) gave 0 overflows
  and 0 lost files with the 4 KB buffer, the same as with 64 KB. So the risk on a local disk is lower than the
  comment says; it is still real on a slow or network disk and when the Run loop is busy in `addTree` of a large
  new folder.
- **Failure scenario**: A folder copy of 5,000 notes takes 10 s. After 2 s the first debounced paths start a
  watcher run. An overflow at 3 s asks for a full run; the source is busy, so the request is dropped. The files of
  the lost events become searchable only after the next timer full check, up to 2 minutes later, and
  `watch_failed` stays (see the WARNING above).
- **Recommendation**:
  1. Keep a "full run wanted" flag per source in the scheduler: when a manual or overflow trigger meets a busy
     dirty run, run a full pass right after it ends.
  2. Treat every runtime error from `fsw.Errors` as possible loss: ask for a full run, not only for
     `ErrEventOverflow`.
  3. Export a test seam (or use a fake watcher factory) and add an app test: overflow → `watch_failed` raised, a
     full run starts; overflow during a busy dirty run → a full run follows.
  4. Fix the comment at `watcher.go:22-23` and `architecture.md:339-341`: "asks for a full check; the timer full
     check is the fallback".
- **Resolution**: Partly fixed. Every watcher error now raises `watch_failed` and asks for a full run
  (`markdownErrorHandler`, test `TestMarkdownWatchErrorRaisesWarningAndAsksFullRun` with an overflow and an
  other-error case). The comment and the architecture text now name the timer full check as the fallback. Open:
  the scheduler still merges a full request into an active dirty run (no "full run wanted" flag); the 2-minute
  timer keeps it inside SC-001.

### [WARNING] `TestPerfWatcherHeap` mostly measures the buffer constant, has a thin margin, and gives no signal on Linux

- **Category**: Test quality (R17 "the heap growth of one watcher on 2,000 folders stays below 10 MB")
- **File**: `internal/collector/markdown/perf_test.go:96`, `internal/collector/markdown/perf_test.go:108`,
  `internal/collector/markdown/perf_test.go:169`, `.github/workflows/check.yml:20`
- **Problem**:
  - On Windows, fsnotify allocates `make([]byte, bufsize)` per watch (`backend_windows.go:359`). 2,000 folders ×
    4,096 bytes = 8,192,000 bytes (7.8 MiB) by construction. The measured 8.8 MB means about 1 MB of other watch
    state (watch structs, paths, the `names` maps). The budget leaves about 1.2 MB of slack, so any small change
    (a longer temp path, a fsnotify upgrade, a map that doubles) fails the test.
  - `HeapAlloc` after one `runtime.GC()` is the right base (live heap after a full cycle); `HeapInuse` would be
    worse (span granularity). The noise comes from what else is live at the two points: goroutines of earlier tests
    in the same binary that still run or still hold memory (watchers whose cleanup timed out at 10 s), timers, and
    the probe loop. The test runs alone in its process (it is not `t.Parallel`), but under `mise run check` the
    other package binaries slow it down, so the probe loop and the start of 2,000 watches take longer.
  - On Linux and macOS, inotify and kqueue keep no per-watch Go buffer, so the test passes with almost no growth.
    CI runs only on `ubuntu-latest`, without `-short` (`hk.pkl:45` runs `go test ./...`), so CI never checks the
    Windows number that R17 is about.
  - It honors `-short` but not `perfslack` (a memory budget does not need a time factor, which is fine).
- **Failure scenario**: The test failed under the parallel load of `mise run check` on Windows and passed alone.
  A developer then re-runs it until it passes, and the test stops being a signal.
- **Recommendation**: Measure the slope, not the total: start a watcher on N = 500 folders and on 2N = 1,000
  folders (two roots, each measured as now with `runtime.GC()` twice before reading `HeapAlloc`), compute
  `(growth(2N) - growth(N)) / N` bytes per folder, and assert it is below a per-folder budget (for example 6 KB on
  Windows = 4 KB buffer + 2 KB state; R17 then reads "below 5 MB per 1,000 folders"). This removes fixed noise.
  Skip on other systems with `runtime.GOOS != "windows"` (or log only), and move the test to the `test:perf` mise
  task.
- **Resolution**: Fixed. The test measures the slope between 500 and 1,000 folders, runs on Windows only, and
  asserts below 6 KB per folder; R17 states the per-folder budget. Measured: 4,379 bytes per folder.

### [WARNING] The 10,000-file perf tests run in CI with the real budget and a 2-minute setup

- **Category**: Test quality (project pattern: `skipPerfP95InCI`, `skipPerfUnderWritesInCI`, the `test:perf`
  task "Run alone, not in CI")
- **File**: `internal/collector/markdown/perf_test.go:39`, `internal/collector/markdown/perf_test.go:60`,
  `internal/collector/markdown/perf_test.go:74`, `mise.toml:10`, `mise.toml:107`, `.github/workflows/check.yml:29`
- **Problem**: `TestPerfFullCheckUnchanged` and `TestPerfWatcherHeap` skip only with `-short`. CI runs
  `mise run check` → `go test ./...` without `-short`, and `MEMORTEX_PERF_SLACK` is 1 when `CI` is set, so the 2 s
  budget is strict on a shared runner. The search p95 tests of the same phase use `skipPerfP95InCI`, so the
  markdown tests break the project rule for timing tests. The setup is heavy: on Windows the first sync of 10,000
  files takes about 2 min 20 s (14 ms per file), which is a large part of the default 10-minute `go test` timeout
  of the package and of the 20-minute CI job. The timing itself is measured correctly: only the second pass is
  timed, `ItemsSeen`, `ItemsNew` and `ItemsUpdated` are checked, and the `readFile` hook proves 0 reads (the hook
  covers the only read path of the collector).
- **Failure scenario**: A busy GitHub runner takes 2.3 s for the stat walk and the check job fails on a docs-only
  pull request. On a slow Windows machine, the markdown package passes 10 minutes and panics with a test timeout.
- **Recommendation**: Add a `skipPerfInCI` guard (with a force variable, like the siblings) to both tests, add them
  to the `test:perf` task, and seed the first state faster: write the 10,000 `source_files` rows and items in one
  store transaction (a test helper over `ApplyDocUpdate` in one batch, or a fixture database), so the test spends
  its time on the measured pass.
- **Resolution**: Partly fixed. Both tests skip in CI unless `MEMORTEX_PERF=1`, and the `test:perf` task runs
  them. Open: the first-state seeding is still a real first sync (about 2 min 20 s on Windows).

### [WARNING] The secrets control-set test can pass without the frontmatter or the token file names being indexed

- **Category**: Test quality (SC-005, constitution II, T049)
- **File**: `internal/app/markdown_secrets_test.go:317`, `internal/app/markdown_secrets_test.go:348`,
  `internal/app/markdown_secrets_test.go:434`, `internal/app/markdown_secrets_test.go:442`
- **Problem**:
  - The test checks that no raw token is anywhere and that some tables hold a redaction marker. It does not check
    that `fm.md` was parsed as frontmatter (no `md_frontmatter` row, and the item meta holds the masked `owner_*`
    keys and tags) or that every token-named file and folder became an item (an item count). The marker in `items`
    comes from the masked file names anyway. If a regression makes the frontmatter of `fm.md` fail, the whole file
    is masked as body text and the test still passes, so the frontmatter masking path (`maskValue`, `maskField`)
    is no longer tested by SC-005. If a token in a file name made the file skipped, the test also passes.
  - Places that T049 lists are all scanned (every column of every table, including the FTS shadow tables, the log,
    status text and JSON, the LLM requests, the export output and the exported file names and texts). Tokens are
    built at run time (`apiSecMakers`, the AWS-shaped conflict keys from parts), and every `redact.Default()` type
    must have a maker (the test fails otherwise). Good.
  - Places that are not in the control set: a token in a frontmatter key, a token in a `##` heading that becomes
    the `section` of a split file, a broken frontmatter block, a too large file with a token in its name, and a
    token in the source root path. An overlay probe ran all five through the same real job, carder, status and
    export: the first four leak nowhere (the key is masked, the body is masked before the split, the
    `md_frontmatter` message holds only `path:line:col`, and the `md_too_large` message has the masked name). The
    root path case is in the INFO finding below.
- **Failure scenario**: A refactor of `parseFrontmatter` rejects JSON-quoted values. `fm.md` becomes a broken
  block, its raw text is masked as a body, and SC-005 stays green while the frontmatter fields are never stored.
- **Recommendation**: Assert the item count (every token file and folder file indexed, the two conflict files as
  the contract says), assert there is no `md_frontmatter` row and that the stored meta of `fm.md` has the masked
  keys, and add the frontmatter key, a `##` heading in a file above `max_segment_chars`, a broken block and a too
  large file to the control set.
- **Resolution**: Fixed. The test asserts the item count, exactly one `md_frontmatter` row (for the broken block
  only), and the masked keys and tags in the meta of `fm.md`. The control set now has a token in a frontmatter
  key, in a `##` heading of a split file, in a broken block and in the name of a too-large file. All tokens are
  built at run time.

### [WARNING] The user guide and the architecture text state facts that the code does not do

- **Category**: Spec compliance (T050, T051: "check every factual claim")
- **File**: `docs/markdown-source.md:83`, `docs/markdown-source.md:114`, `docs/markdown-source.md:117`,
  `docs/design/architecture.md:331`
- **Problem** (besides the limits, the config errors and `watch_failed` above):
  - `markdown-source.md:83`: the example `warning: md_frontmatter: guides/setup.md:3:7: mapping values are not
    allowed here` cannot appear. The store builds the message as `path || ':' || frontmatter_error`, and the stored
    error is only `line:col` (`frontmatter.go:274`), plus `(+N more)`. The overlay probe got
    `warning: md_frontmatter: fmbad.md:2:1`. The column is 1 for a YAML error.
  - `markdown-source.md:114-118`: the folder scope reasons are `no bundle`, `allowlist invalid`, `root masked`,
    `folder <name>` and `no match` (`internal/app/scope.go:389-405`). `root missing` is a repository reason only
    (`scope.go:438`); a folder never gets it. `no bundle`, `allowlist invalid` and `folder <name>` are missing.
  - `architecture.md:331`: "selects files by the include and exclude globs". There is no include key
    (`rawMarkdownSource`, `internal/config/markdown.go:42-47`); the extensions `.md` and `.txt` are fixed.
- **Failure scenario**: A user greps the log for `root missing` to find out why a disconnected notes drive gives
  `personal` cards and finds nothing; a user looks for the YAML error text in `status` and gets only a position.
- **Recommendation**: Fix the three statements. Also fix the migration comment in
  `internal/store/migrations/0009_markdown.sql:13`, which names the reason `'bundle invalid'` while the code writes
  `allowlist invalid`.
- **Resolution**: Fixed in the guide and in architecture.md (the `md_frontmatter` example, the folder scope
  reasons, the fixed `.md` and `.txt` extensions). Open: the comment in `0009_markdown.sql` is not changed,
  because applied migrations stay as they are.

### [INFO] The source root is stored raw in `sources.config_json`

- **Category**: Security (constitution II; T049 test text "No raw token may reach any table")
- **File**: `internal/app/markdown.go:52`, `internal/app/markdown_secrets_test.go:304`
- **Problem**: The overlay probe put a GitHub-token-shaped string in the root folder name. `scope_folders`, the
  status text and JSON, the warnings and the log hold the masked root, but `sources.config_json` holds the raw
  root, because the collector needs the real path. The root is user config, not collected text, so constitution II
  does not forbid it, and the Claude Code source does the same. The T049 test uses a plain root, so it does not
  show this exception.
- **Recommendation**: Write the exception in the test comment (and in the guide: "do not put secrets in folder
  names of a source"), or add the root case to the test with an explicit allowance for `sources.config_json`
  only.

### [INFO] More gaps and loose wording in the docs

- **Category**: Spec compliance
- **File**: `docs/markdown-source.md:26`, `docs/markdown-source.md:32`, `docs/markdown-source.md:82`,
  `docs/markdown-source.md:96`, `docs/features.md:34`, `docs/features.md:35`, `docs/prd.md:205`,
  `docs/prd.md:289`
- **Problem**:
  - `markdown-source.md:32-33` and the example `"archive/"`: a pattern with no slash or only a trailing slash
    matches at any depth (`glob.go:49-51`, `:110`), so `archive/` excludes every `archive` folder, not only the
    one under the root. A leading `/` anchors it.
  - `markdown-source.md:96`: a NUL byte counts only in the first 8 KB; invalid UTF-8 counts anywhere
    (architecture.md:362 says it correctly).
  - `markdown-source.md:82`: the real line has one space before the root and one before the scope
    (`status.go:792`, format `"  %-10s %s %s  %d files …"`), as the probe output showed.
  - `features.md:34-35`: "Ready" means "in the main branch" (legend, line 14); the feature is not merged yet. This
    becomes true at the merge, so mark it now only if the merge follows this phase directly.
  - `prd.md` §5 has no status column, so 031 is not marked as planned; the note at line 205 lists open tasks of
    finished features and should name 031 T052 until the manual check is done. The 0.1.18 changelog line leaves
    out the `folder` kind in `scope_changes` that FR-01 names.
- **Recommendation**: Fix the wording; add a short note on glob depth with an anchored example (`/archive/`).
- **Resolution**: Fixed: the glob depth note, the NUL check in the first 8 KB, the status line spacing, the
  T052 note in the PRD changelog line, and a guide line "do not put secrets in the folder names of a source"
  (also for the INFO on `sources.config_json`). The perf test tags now name R17 and intent SC-7.

### [INFO] The stale p95 case checks the time only

- **Category**: Test quality (T048, NFR-01, FR-016)
- **File**: `internal/search/perf_test.go:271`, `internal/search/perf_test.go:284`
- **Problem**: The data is right: one item per card, so `id % 10 = 0` marks 1,000 of 10,000 cards (10%), and the
  row count is checked. The measure is right: top 8, p95 after a warm-up, `perfslack`, `-short` and the CI skip
  as the siblings. It does not check that stale cards take part (for example that at least one query returns a
  stale card), and it has no `IncludeStale = false` case, which is the other SQL path of `--no-stale` and
  `include_stale=false`.
- **Recommendation**: Count stale results over the run and require more than 0; add the `IncludeStale = false`
  case to the same loop.

### [INFO] T053 edge tests: two are real, two are mostly coverage; the deleted fixture is still named

- **Category**: Test quality (constitution VI)
- **File**: `internal/search/settings_edges_test.go:14`, `internal/search/settings_edges_test.go:25`,
  `internal/redact/regexprule_edges_test.go:13`, `specs/031-markdown-source/tasks.md:39`
- **Problem**:
  - Real value: the `RegexpRule` tests (a nil regexp, a bad group number, a group that did not take part → no
    span, no panic) and `TestSearchCardDatedInFutureHasZeroAge` (age is clamped at 0).
  - Mostly coverage: `TestWithLoggerSetsLogger` checks only that a field is set. `TestReadSettingsDefaults`
    checks `TopK > 0` and `HalfLifeDays > 0`; FR-03 names the half-life default (120 days), so the test should
    assert 120 and the real `TopK` default.
  - `testdata/bad/latin1.md` was unused (the tests write their own Latin-1 file at `badinput_test.go:135`), so the
    deletion is safe. But T003 and the Phase 1 review still name it, and the commit message gives no reason.
- **Recommendation**: Assert the literal defaults; drop or merge `TestWithLoggerSetsLogger`; add a note to T003
  ("`latin1.md` replaced by an inline file in T044; removed in T053").

### [INFO] Watcher memory and first-import cost at scale

- **Category**: Performance (intent SC-7 via R17)
- **File**: `internal/collector/markdown/watcher.go:276`, `internal/collector/markdown/perf_test.go:60`
- **Problem**:
  - The 4 KB buffer is a good cut (2,000 folders: about 8 MB instead of about 128 MB). The cost still grows with
    the number of folders: a git repository source with `node_modules` or a large vault with 30,000 folders gives
    about 120 MB of buffers and 30,000 handles. No folder name is excluded by default except `.git`.
    fsnotify v1.10.1 accepts a recursive path on Windows (`backend_windows.go:334`, a path that ends with `\...`):
    one handle and one buffer for the whole tree; the watcher already filters events by its rules.
  - The first sync of 10,000 files takes about 2 min 20 s on Windows (14 ms per file, one writer transaction per
    file). The source is busy for that time, so watcher triggers are merged and dropped. The spec has no budget for
    the first import, and the LLM work after it takes much longer, so it is not a blocker.
- **Recommendation**: Add a backlog issue (label `backlog`) for a recursive watch on Windows and for batching the
  store writes of a first import.

### [INFO] Traceability tags of the markdown perf tests point to the wrong ID

- **Category**: Maintainability (constitution VII)
- **File**: `internal/collector/markdown/perf_test.go:19`, `internal/collector/markdown/perf_test.go:38`,
  `internal/collector/markdown/perf_test.go:94`
- **Problem**: The tests carry `@spec NFR-01`, which is the search speed (PRD line 150). The full-check and watcher
  budgets come from R17, whose rationale is intent SC-7.
- **Recommendation**: Tag them with R17 and intent SC-7 (as the spec's Traceability allows) and keep NFR-01 on
  the search case.

## Positives

- The 4 KB buffer change is small and correct: `AddWith(p, fsnotify.WithBufferSize(4096))` uses the smallest size
  that fsnotify accepts (`backend_windows.go:130`), has no effect on other systems, and a failed add of a subfolder
  is still reported, not fatal. In the burst probes it lost no event on a local disk.
- `TestPerfFullCheckUnchanged` measures the right thing: only the second pass, with the read hook that proves 0
  reads, and with checked counters.
- The stale search data is exact (10% of cards, row count checked) and follows the sibling pattern (`-short`, CI
  skip, `perfslack`).
- The secrets control set scans every column of every table, the log, status text and JSON, the LLM requests and
  the export, builds every token at run time, fails when a new redact type has no sample, and checks markers so
  that "masked" is not confused with "dropped". The extra probe places did not leak.
- R16 and data-model.md now match the Phase 7 fixes (UTF-8 on the whole file, counters of the last run that is not
  a watcher run).
- The user guide is short, task-shaped and correct on most points: the extensions, the 2-minute full check, the
  restart rule for `config.toml`, the always-skipped folders, the stale rules, the `[stale YYYY-MM-DD]` prefix, the
  MCP `include_stale` default `true`, and `root_missing` with no stale cards.

REVIEW_RESULT: critical=2 warning=6 info=6 report=specs/031-markdown-source/reviews/phase-8-workflow-kit-review.md
