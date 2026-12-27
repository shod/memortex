# Code Review: Phase 3

**Date**: 2026-11-28
**Feature**: specs/031-markdown-source
**Scope**: git diff 031-markdown-source...HEAD (branch `phase/3-031-markdown-source`, tasks T012–T022)
**Files reviewed**: 34
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md, tasks.md (Phase 3, and Phases 4–7 to separate planned work from gaps),
research.md (R4–R6, R9–R17), data-model.md, contracts/config-markdown.md,
contracts/status-search-mcp.md, CLAUDE.md, AGENTS.md. Quality gates were already green before this
review (36 packages ok, lint 0 issues); this review ran no tests. Known items that are not
re-reported: a doc update can delete a `processing` segment (Phase 2 review, planned for T028);
MCP `get_card` and API `/cards/{id}` keep the existing `source` object instead of a
`markdown:<name>` string (user decision). Size/mtime short-cut, moves, stale marks, watcher,
frontmatter, `md_*` warnings and `root_missing` are planned in T029–T046 and are not findings.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 4 | 3 |
| Correctness | 0 | 2 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **7** | **6** |

## Must fix (CRITICAL)

### [CRITICAL] A source nested inside another source skips all its own subfolders

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/walk.go:161`, `internal/app/markdown.go:84`
- **Problem**: `markdownOptions` puts the root of every other entry into `OtherSources`, also the
  root of a parent entry. `skipDir` skips a folder when `insideAny(p, rules.OtherSources)` is true.
  Example: source A = `C:\Notes`, source B = `C:\Notes\team`. When B walks, every subfolder of B
  (for example `C:\Notes\team\guides`) is inside A, so B skips it. Only the files directly in the
  root of B are indexed. A skips `C:\Notes\team` correctly, so the files in the subfolders of B are
  indexed by no source. This breaks spec FR-006 and the contract ("the paths of a more specific
  entry belong to that entry"). The config accepts nested entries (`internal/config/markdown.go`
  checks only duplicates and the data folder). The walk test (`walk_test.go:145`) uses an `OtherSources` root
  inside the walked root, and `TestMarkdownOptionsOtherSources` uses two separate temp folders, so the
  case is not tested.
- **Recommendation**: In `markdownOptions`, keep only the roots of other entries that are strictly
  inside the root of `entry` (use the same Windows case rule as `insideRoot`). Alternatively, make
  `Walk` ignore an `OtherSources` root that equals or contains `root`. Add a test with a parent
  and a child source: the child indexes `sub/x.md`, the parent does not.
- **Resolution**: fixed before the phase merge. `Walk` now drops every `OtherSources` root that
  equals or contains the walk root (`nestedRoots` in `walk.go`); `TestWalkNestedSourceOverlap`
  covers both the parent and the child walk.

## Findings

### [WARNING] One unreadable folder or one vanished file stops the walk of the whole source

- **Category**: Correctness
- **File**: `internal/collector/markdown/walk.go:63`, `internal/collector/markdown/walk.go:99`
- **Problem**: The `WalkDir` callback returns every `err` it gets, and returns the error of
  `d.Info()`. A folder that cannot be listed (permissions, a locked folder on Windows) or a file that
  is deleted between the folder listing and `Info` (editor temp files, `git checkout`) ends the walk.
  `Sync` then returns the error, the run fails, and no file of the source is indexed in that pass.
  Spec FR-032 and NFR-06 want a skip with a warning, and the other files indexed.
- **Recommendation**: For an entry other than the root, log the masked relative path and return
  `filepath.SkipDir` (folder) or `nil` (file); count it in `ParseErrors`. Return the error only for
  the root (T046 turns it into `root_missing`). Treat `fs.ErrNotExist` from `d.Info()` as "file
  gone". Add a walk test with a folder without read rights (skip on Windows when chmod has no
  effect) and a test hook for the `Info` error.

### [WARNING] `markdown.max_segment_chars` and `markdown.max_file_bytes` from the config are never used

- **Category**: Spec compliance
- **File**: `internal/app/markdown.go:49`, `internal/app/markdown.go:103`
- **Problem**: `config.Config` has `MarkdownMaxSegmentChars` and `MarkdownMaxFileBytes` (T007), but
  `syncMarkdownSources` writes only `root` and `exclude` to `config_json`, and `markdownFactory`
  passes `markdown.ParseConfig(src.ConfigJSON)` to the collector. `ParseConfig` then fills the
  defaults 8000 and 1048576. Nothing writes the two `markdown.*` settings either. A user value is
  validated and then ignored. This breaks spec FR-011, FR-031 and data-model.md ("the config values
  override the two `markdown.*` settings at start"). No later task covers the wiring.
- **Recommendation**: In `markdownFactory`, set `mcfg.MaxSegmentChars = cfg.MarkdownMaxSegmentChars`
  and `mcfg.MaxFileBytes = int64(cfg.MarkdownMaxFileBytes)` when they are positive (or write them to
  the settings at start, as data-model.md says). Add an app test: a config with
  `max_segment_chars = 1000` gives a collector threshold of 1000.

### [WARNING] Repository root and origin are masked with the high-entropy rule

- **Category**: Correctness
- **File**: `internal/collector/markdown/collector.go:237`
- **Problem**: The collector masks `RepoRoot` and `Origin` with `c.mask`, which is
  `redact.Default()` in production (`internal/app/markdown.go:125`). The Claude Code collector masks
  the same values with `redact.Secrets()` (`internal/collector/claudecode/scope.go:131`), because
  "the value must stay usable as a key". When a root or an origin has a high-entropy part (a hash or
  ULID folder name, a long generated repository name), the two collectors write different keys to
  `scope_repos`. Then one repository gets two rows, and the scope runner cannot read the origin
  from the masked root on disk. An allowlisted team repository can then stay `personal` (Phase 6,
  FR-026).
- **Recommendation**: Mask `RepoRoot` and `Origin` with `redact.Secrets()` (export a shared
  `redactKey` helper or pass a key redactor in `Options`). Add a collector test with a root that
  holds a high-entropy segment: the stored root equals the Claude Code key.

### [WARNING] Possible: OneDrive and other cloud placeholder files are skipped as links on Windows

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/walk.go:140`
- **Problem**: Possible problem. `isLink` treats every entry with `fs.ModeIrregular` as a link. In Go
  1.23 and later (`os/types_windows.go`, `Mode()`), every reparse point that is not a symlink, a Unix
  socket or a dedup file gets `ModeIrregular`. This includes junctions (wanted), but also
  OneDrive / cloud-files placeholders (`IO_REPARSE_TAG_CLOUD_*`), folders and files. A notes folder
  under OneDrive (a common place for `Documents` on Windows) can then index no file, with no warning.
  `d.Type().IsRegular()` at line 91 has the same effect for files.
- **Recommendation**: Skip only real links: `ModeSymlink`, or a name-surrogate reparse point
  (junction / mount point). On Windows, read the reparse tag (`Lstat(...).Sys()` with
  `FILE_ATTRIBUTE_REPARSE_POINT` and the tag check, or compare `os.Stat` with `os.Lstat` and
  `filepath.EvalSymlinks`). Check this case in the manual scenarios (T052) on a OneDrive folder.

### [WARNING] The content hash includes the `File:` path line, so a path change re-cards every segment

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/collector.go:275`
- **Problem**: Each part text starts with `File: <masked path>`, and `ApplyDocUpdate` hashes the full
  text (`internal/store/docs.go:117`). The path is part of every `content_hash`. After a move
  (`MoveDoc`, T028, keeps the old segments), the next text edit sends the new path, so no old segment
  matches and every section is deleted and carded again, with new LLM calls. The same happens for a
  rename with a text change in one section. Spec FR-014 ("segments with unchanged text spend no LLM
  call") and SC-003 expect only the changed section to cost a call. The old segment text also keeps
  the old path after a move.
- **Recommendation**: Decide before T028/T029: either hash the body part without the `File:` line
  (keep the header in the text for the LLM, or build it at prompt time), or let `MoveDoc` rewrite the
  header and the hash of the kept segments in the same transaction. Add the case to the T024 tests
  ("a moved file, then one edited section, adds exactly one segment").

### [WARNING] Case is ignored only on Windows, the contract says Windows and macOS

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/collector.go:98`, `internal/collector/markdown/walk.go:219`
- **Problem**: `CompileGlobs` gets `foldCase = runtime.GOOS == "windows"`, and `insideRoot` lowers
  the case only on Windows. contracts/config-markdown.md ("Glob syntax") says "Case is ignored on
  Windows and macOS". On macOS, `Drafts/x.md` is not excluded by `drafts/**`, and a `SkipRoots`
  folder written in another case is walked.
- **Recommendation**: Use one helper `foldCase() bool` that is true for `windows` and `darwin`, and
  use it in both places. Or change the contract to "Windows only" if macOS is out of scope.

### [WARNING] No tests for the new fields of the local API

- **Category**: Test quality
- **File**: `internal/api/handlers_read.go:143`, `internal/api/handlers_read.go:233`
- **Problem**: `/search` now returns `path`, `section` and `source`, and `/cards/{id}` returns `path`
  and `section`, plus a new error path when `MarkdownFieldsByID` fails. The diff has no test in
  `internal/api/`. The search and MCP tests cover the store query, but not the JSON of the API.
  AGENTS.md: "Write tests in the same change".
- **Recommendation**: Add one API test with a markdown card: `/search` hit has the three fields,
  `/cards/{id}` has `path` and `section`, and a plain card has none of them (`omitempty`).

### [INFO] Store errors are counted as file read errors and the run still ends `ok`

- **Category**: Correctness
- **File**: `internal/collector/markdown/collector.go:127`
- **Problem**: Every error of `syncFile` (also `GetItem` and `ApplyDocUpdate` errors, such as a busy
  or full database) is logged as `md_read_failed` and counted in `ParseErrors`, and `Sync` returns
  no error. A broken store looks like many bad files, and the scheduler records a successful run.
- **Recommendation**: Return store errors from `Sync` (or count them apart), and keep
  `md_read_failed` for read errors of the file. T046 is a good place for this split.

### [INFO] Log lines and counters differ from the contract

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/collector.go:170`, `internal/collector/markdown/collector.go:177`,
  `internal/collector/markdown/collector.go:207`
- **Problem**: The log message is the kind itself (`md_read_failed`, `md_file_skipped`) and has no
  `source` attribute; the contract line is
  `msg="markdown file skipped" source=<name> kind=<kind> path=<path>`. A file above the size limit
  uses `md_file_skipped`, not `md_too_large`. A masking conflict counts in `SegmentsSkipped`, but the
  contract counts `md_read_failed` under errors. A blank file also counts in `SegmentsSkipped`, so
  the `skipped` number of `status` will include empty files (FR-034 says they are not errors, and
  US5 uses the skip counter for too-large files).
- **Recommendation**: Align the messages, the kinds and the counters with
  contracts/status-search-mcp.md in T046; do not count blank files.

### [INFO] Title fallback keeps the file extension

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/collector.go:313`
- **Problem**: `titleOf` returns `path.Base(rel)` (for example `plan.md`). data-model.md says "the
  file name without extension". T015 only says "the file name".
- **Recommendation**: Use `strings.TrimSuffix(base, path.Ext(base))`, or update data-model.md.

### [INFO] A bad exclude glob is logged on every pass, without the source or a config position

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/collector.go:99`
- **Problem**: `CompileGlobs` runs at the start of each `Sync` (every 120 s), so a bad pattern gives
  one `md_glob_invalid` log line per pass. The line has the index but no source name. The contract
  row says `markdown.sources[N].exclude[K]: bad pattern`, reported as a config error.
- **Recommendation**: Compile the globs once in `New` (or in the factory), log the problem once with
  the source name and `exclude[K]`, and keep the compiled `Globs` in the collector.

### [INFO] `MarkdownFieldsByID` has no store-level test and runs on every search

- **Category**: Test quality
- **File**: `internal/store/candidates.go:212`
- **Problem**: The SQL is safe (only `?` placeholders are built; ids go in as arguments) and the
  correlated subquery uses `idx_segments_batch`. The query is tested only through `search` with one
  markdown card and one plain card. There is no direct test for an empty id list, unknown ids, or a
  card without a `doc` segment (empty section). The query also runs for every search when no
  markdown source exists (SC-009: no change in behavior, but one more query).
- **Recommendation**: Add a small table test in `internal/store/` for the cases above. Optionally
  skip the query when the store has no `markdown` source.

### [INFO] `@spec FR-014` tags point at the content hash requirement

- **Category**: Maintainability
- **File**: `internal/store/candidates.go:199`, `internal/app/search.go:242`, `internal/mcpserver/format.go:56`
- **Problem**: In this feature, FR-014 is "compare segments by content hash". The new path, section
  and source fields implement FR-036 (and FR-012). The same wrong tag is in
  `internal/store/candidates.go:211`, `internal/search/markdown_fields_test.go:13`, `:97`, `:129` and
  `internal/mcpserver/markdown_test.go:11`, `:72`, `:107`.
- **Recommendation**: Change these tags to `@spec FR-036` (or `FR-012, FR-036`).

## Positives

- The whole body is masked once before `Split` (research R15), so a secret across a part border stays
  masked. Paths, titles, headings, repository facts and error texts in log lines are masked. No
  log line carries file text.
- `Split` follows R6 closely: BOM and CRLF/CR normalization, `##` only outside fenced code with the
  marker kept per fence type, paragraph packing, a last-space cut with a hard cut as the last resort,
  and blank parts dropped. The tests use the `large/` fixtures and check the threshold for each part.
- The glob engine is small and clear: `**` matches zero or more segments, folder patterns
  (`/`, `/**`) match the folder and everything under it, unanchored patterns match at any depth, and
  a bad pattern is reported with its index and dropped while the others work.
- `Walk` uses the masked path for the compare and marks masking conflicts; the result is sorted by
  `Rel` and stable on Windows and Linux.
- `ApplyDocUpdate` now stores `items.url` (Phase 2 WARNING fixed), with an assertion for the first
  update and for a later path change.
- `MarkdownFieldsByID` runs for the final top-K only, so the hot BM25 candidate query is unchanged;
  the existing 100 ms search performance test still passes.
- The `markdown` source kind is registered with the scheduler, and an app test proves that a real
  run of the kind finishes with status `ok`. No config entry means no source row (SC-009).

REVIEW_RESULT: critical=1 warning=7 info=6 report=specs/031-markdown-source/reviews/phase-3-workflow-kit-review.md
