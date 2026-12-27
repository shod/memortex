---

description: "Task list for feature 004 Claude Code Session Collector"
---

# Tasks: Claude Code Session Collector

**Input**: Design documents from `specs/004-claude-code-collector/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (source-config.md,
segment-text.md, status-output.md, collector-api.md), quickstart.md

**Tests**: Required. Constitution VI makes parsers, segmentation and redaction test-first with
fixtures in `testdata/`. Write each test task first and make sure it fails before its implementation
task. When a test task needs exported API that does not exist yet, add a compiling stub in the same
task (bodies return zero values or `errors.New("not implemented")`), so the pre-commit lint passes
with red tests.

**Secret scanner rule (research R19)**: Never write a synthetic secret as one string literal in a Go,
JSONL or Markdown file. Build secrets at run time from parts or reuse the helpers of
`internal/redact` tests by copying the builder pattern. `betterleaks` runs in the pre-commit hook and
in CI.

**Log rule (FR-021)**: No log record, error text, `JobError.SafeMsg` or warning message may contain
collected text (user or assistant text, commands, tool output). Ids, counts and file paths are
allowed.

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US5)

## Path Conventions

- Collector package: `internal/collector/claudecode/` (component `collector`, may depend on `store`
  and `redact` only)
- Fixtures: `internal/collector/claudecode/testdata/` (generated, research R19)
- Store: `internal/store/`; migration `internal/store/migrations/0002_collector.sql`
- Wiring: `internal/app/`, `internal/app/scheduler/`, `internal/config/`

---

## Phase 1: Setup

**Purpose**: Dependency, package skeleton, fixture builder

- [x] T001 Add `github.com/fsnotify/fsnotify` v1.10.x to `go.mod`/`go.sum` with `mise exec -- go get`; create `internal/collector/claudecode/doc.go` with the package comment (what the package does, "never logs collected text", links to `docs/design/spec-collector-claude-code.md` and `specs/004-claude-code-collector/contracts/collector-api.md`); keep `.go-arch-lint.yml` unchanged and confirm `mise run check` passes (fsnotify is a vendor dep, `depOnAnyVendor: true`)
- [x] T002 Create the fixture builder in `internal/collector/claudecode/fixtures_test.go` (package `claudecode`): a small Go builder API that writes JSONL lines in the Claude Code shape of research R14 (`userText`, `userToolResult(id, text, isError)`, `assistantText`, `assistantThinking`, `assistantToolUse(name, input)`, `metaLine`, `sidechainLine`, `slashCommand(name)`, `compactSummary`, `systemLine`, with `uuid`, `sessionId`, `timestamp`, `cwd`, `gitBranch`, `version`); a test `TestGenerateFixtures` that runs only with the flag `-update` and writes `testdata/dialog_short.jsonl` (1 message "hello"), `testdata/dialog_bugfix.jsonl` (4 user messages, 1 failed tool result, 1 fix), `testdata/run_night.jsonl` (1 user message "implement tasks.md", 300 tool calls incl. TodoWrite at start and end, 3 `git commit` Bash calls, 5 errors with retries, long assistant notes, final message), `testdata/resume.jsonl` + `testdata/resume_appended.jsonl`, `testdata/partial_line.jsonl` (ends inside a line), `testdata/garbage_5pct.jsonl` and `testdata/garbage_25pct.jsonl` (≥ 40 lines each), with CRLF in at least one file; run it once and commit the generated files. Do not create a secrets fixture file (it is built in memory, T037)

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: Schema version 2, store API, scheduler and config hooks, config parsing, tolerant parser
and incremental reader. All stories need them.

**⚠️ CRITICAL**: No user story work starts before this phase is complete.

- [x] T003 Write store tests `internal/store/collector_test.go` and `internal/store/warnings_test.go` and add compiling stubs `internal/store/collector.go` and `internal/store/warnings.go` with the exact API of `contracts/collector-api.md` (`FileUpdate`, `FileUpdateResult`, `ApplyFileUpdate`, `ListSourceFiles`, `MarkSourceFilesGone`, `OpenSegment`, `ListOpenSegments`, `SegmentClose`, `CloseSegments`, `GetItemByExternalID`, `EnsureSource`, `SourceWarning`, `RaiseWarning`, `ClearWarning`, `ListWarnings`, `Progress`, `BackfillProgress`). Cover: schema version is 2 after `Open`; `source_files.open_offset` default 0; the four new `sync_runs` counters round-trip through `FinishSyncRun`/`GetSyncRun`; segment status `open` is accepted; `ApplyFileUpdate` inserts or updates the item by `(source_id, external_id)`, deletes only `open` and `pending` segments with `seq >= ReplaceFromSeq`, never deletes `processing`/`carded`/`skipped`/`failed`, inserts new segments, upserts the source file, and rolls back everything when one insert fails (inject a duplicate `seq`); `CloseSegments` moves `open` → `pending` or `skipped` with `skip_reason` and fails for other statuses; `MarkSourceFilesGone` sets `state='gone'` and keeps items and segments; `EnsureSource` creates a row only when no source of the kind exists and returns `created=false` otherwise without change; `RaiseWarning` upserts by `(source_id, kind)`, `ClearWarning` deletes, `ListWarnings` lists for read-only stores too; `BackfillProgress` counts `mtime IS NOT NULL` of rows not `gone`
- [x] T004 Create `internal/store/migrations/0002_collector.sql` per `data-model.md` ("`source_files.open_offset INTEGER NOT NULL DEFAULT 0`", "`sync_runs.segments_new`, `segments_skipped`, `lines_total`, `parse_errors` `INTEGER NOT NULL DEFAULT 0`", table `source_warnings` with "`UNIQUE (source_id, kind)`" and `ON DELETE CASCADE`), forward-only; add `OpenOffset` to `SourceFile` and the four counters to `SyncRun` in `internal/store/sources.go` (read and write them in `UpsertSourceFile`, `GetSourceFile`, `FinishSyncRun`, `GetSyncRun`); add `open` to `segmentStatuses` in `internal/store/items.go`; update `internal/store/schema_test.go` expectations for version 2
- [x] T005 Implement `internal/store/collector.go` and `internal/store/warnings.go` until T003 passes: one `BeginTx` per `ApplyFileUpdate` and per `CloseSegments`, no I/O outside SQL, allowed warning kinds `format`, `retention`, `root_missing`, `watch_failed`; error texts hold no segment text
- [x] T006 [P] Write tests in `internal/app/scheduler/scheduler_test.go` (or a new `trigger_test.go`) and implement in `internal/app/scheduler/job.go` and `scheduler.go`: constant `TriggerWatcher Trigger = "watcher"`; method `TriggerWith(sourceID int64, trig Trigger)` (non-blocking like `Trigger`; `Trigger(id)` calls it with `TriggerManual`); `handleTrigger` starts the run with the requested trigger, and `sync_runs.trigger` stores it; `Result` gets `SegmentsNew`, `SegmentsSkipped`, `LinesTotal`, `ParseErrors`, and `execute` writes them to the sync run
- [x] T007 [P] Write a test and implement `config.LLMWorkDir(dataDir string) string` (returns `filepath.Join(dataDir, "llm-workdir")`) in `internal/config/paths.go` and `internal/config/paths_test.go`
- [x] T008 [P] Write tests `internal/collector/claudecode/config_test.go` and a stub, then implement `internal/collector/claudecode/config.go`: `Config{Roots, ExcludeCwd, ExcludeProjectsGlob []string}`, `ParseConfig(configJSON string) (Config, error)` per `contracts/source-config.md` (defaults when keys are missing, unknown keys ignored, wrong types → error `config: invalid claude_code source config` without the JSON text), `DefaultConfigJSON(goos string) string` (Windows `%USERPROFILE%\.claude\projects`, Linux `$HOME/.claude/projects`), and `expandEnv(s string, getenv func(string) string) (string, bool)` for `%NAME%`, `$NAME`, `${NAME}` (false when a variable is unknown, research R11); `normPath` helper for R12 (slashes to `\` for Windows-style paths, trailing separator removed, lower-case) and `isUnder(path, dir string) bool` that matches only at a separator
- [x] T009 [P] Write tests `internal/collector/claudecode/parse_test.go` and a stub, then implement `internal/collector/claudecode/parse.go`: `Event` struct and `parseLine([]byte) (Event, lineKind)` per research R14 (`lineOK` for `user`/`assistant`, `lineIgnored` for the known, ignored types `system`, `summary`, `file-history-snapshot`, `queue-operation`, `progress`, `attachment` kept in one variable `ignoredTypes`, `lineUnrecognized` for any other or missing `type`, `lineParseError` for invalid JSON or an undecodable `message` of a `user`/`assistant` line; `lineIgnored` never counts toward the format warning); content as string or block array (`text`, `thinking`, `tool_use` with `name`/`input`, `tool_result` with `content` string or blocks and `is_error`); flags `isMeta`, `isSidechain`, `isCompactSummary`; missing fields get zero values; never panic (add a `FuzzParseLine` fuzz test with a seed corpus from the fixtures)
- [x] T010 [P] Write tests `internal/collector/claudecode/reader_test.go` and a stub, then implement `internal/collector/claudecode/reader.go`: `readLines(path string, from int64, fn func(line []byte, start, end int64) error) (next int64, err error)` per research R13: reads only complete lines from `from`, strips a trailing `\r`, stops before an incomplete last line, skips lines over 32 MB as `errLineTooLong` (counted by the caller) and still moves past them, returns the offset right after the last `\n`; tests use `partial_line.jsonl`, a CRLF file, a file with a 33 MB line built in a temp dir, a path with spaces and Cyrillic letters

**Checkpoint**: Schema v2 and all shared building blocks exist; user stories can start.

---

## Phase 3: User Story 1 - Finished sessions reach the database without user action (Priority: P1) 🎯 MVP

**Goal**: A sync turns transcript files into session records and clean dialog segments; short and
command-only sessions are skipped; text is redacted before storage.

**Independent Test**: Process `dialog_bugfix.jsonl` from a temp root; check 1 session record, 1–2
dialog segments with `USER:`/`ASSISTANT:` lines, the `TOOL ERROR:` tail and one-line tool markers,
without tool output or thinking.

### Tests for User Story 1 ⚠️

- [x] T011 [P] [US1] Write table tests `internal/collector/claudecode/normalize_test.go` and a stub `normalize.go` for every row of `contracts/segment-text.md` "Dialog segment" and research R15: user text in full; assistant text in full; thinking dropped; successful tool result dropped; failed tool result (`is_error: true`, or a line starting with `Error`, `Traceback`, `panic:`, `FAIL`) → `TOOL ERROR:` + last 20 lines; markers `[Edit <rel path>]` for `Edit`/`Write`/`MultiEdit`/`NotebookEdit` (path relative to cwd when inside it), `[Read <path>]`, `[Bash: <command cut to 160 characters>]`, `[Task: <description>]` for `Task`/`Agent`, `[TodoWrite: <done>/<total> done]`, `[<name>]` otherwise; slash command → `[/<name>]` and its output dropped; meta, side-chain, system lines dropped; `isCompactSummary` → `SUMMARY: <text>`; stats `tool_calls`, `files_changed` (unique Edit/Write paths), `errors`, `commits` (Bash containing `git commit`), `todo_first`, `todo_last`, `duration_min`
- [x] T012 [P] [US1] Write tests `internal/collector/claudecode/segment_test.go` and a stub `segment.go` for boundaries: a segment starts at a real user message (text, not meta, not only `tool_result`, not slash output) and runs until the next one; tool results in user lines do not start a segment; lines before the first user message are attached to segment 1; `from_uuid`/`to_uuid`, `started_at`/`ended_at` from the first/last line; `seq` is 1, 2, 3 …; the last segment is reported as open
- [x] T013 [P] [US1] Write tests `internal/collector/claudecode/project_test.go` and a stub `project.go`: `matchProject(cwd string, projects []store.Project) *int64` per research R12: case-insensitive, normalized slashes, prefix must end at a separator (`C:\Projects\scribe2` does not match `C:\Projects\scribe`), longest prefix wins, empty `local_path` ignored, no match → nil
- [x] T014 [P] [US1] Write tests `internal/collector/claudecode/filter_test.go` and a stub `filter.go`: `skipReason(seg, session, cfg) string` returns `too_short` when the session so far has fewer than `cc.min_user_turns` (2) user messages **and** fewer than `cc.min_chars` (500) characters, `commands_only` when the segment has only slash commands and no text, `excluded` when the cwd is in `exclude_cwd` or under it (the `LLMWorkDir` always counts), else `""`; priority `excluded` > `too_short` > `commands_only`
- [x] T015 [US1] Write integration tests `internal/collector/claudecode/collector_test.go` and a stub `collector.go` with the API of `contracts/collector-api.md` (`Options`, `New`, `Discover`, `Process`, `Sync`, `SyncMode`, `SyncFull`, `SyncDirty`, `SyncResult`, `FileResult`, `MarkDirty`, `HasOpenSegments`), using a temp root with project folders and a real store from `storetest`: `Discover` returns only `*.jsonl` directly in project folders (not files under `<uuid>/subagents/` or `<uuid>/tool-results/`), honors `exclude_projects_glob`; a `SyncFull` over `dialog_bugfix.jsonl` gives 1 item (`external_id` = `sessionId`, kind `session`, title = first real user message cut to 120 runes, `url` = absolute path, `meta_json` with `cwd`, `gitBranch`, `cli_version`, `root`, `started_at`/`occurred_at`) linked to the matching project, closed segments `pending`, the last one `open`; `dialog_short.jsonl` → segments `skipped/too_short` when closed; every stored text equals the redacted text, `text_chars` = rune count, `content_hash` = hex SHA-256 of the text; `SyncResult` counts `ItemsSeen`, `ItemsNew`, `SegmentsNew`, `SegmentsSkipped`, `LinesTotal`

### Implementation for User Story 1

- [x] T016 [P] [US1] Implement `internal/collector/claudecode/normalize.go` until T011 passes
- [x] T017 [P] [US1] Implement `internal/collector/claudecode/project.go` until T013 passes
- [x] T018 [P] [US1] Implement `internal/collector/claudecode/filter.go` until T014 passes
- [x] T019 [US1] Implement boundaries in `internal/collector/claudecode/segment.go` until T012 passes (a `builder` that takes normalized events in order and returns closed segments plus the open one; all segments are `dialog` in this story)
- [x] T020 [US1] Implement `internal/collector/claudecode/collector.go` and `discover.go` until T015 passes: `Discover` walks each expanded root → project folders → `*.jsonl`; `Process` reads from `open_offset` with `readLines`, parses, normalizes, builds segments, redacts text, title and string values of `meta_json` with `redact.Default()`, sets `redactions`, `text_chars`, `content_hash`, closes every segment except the last one with the filters of T018 (`pending` or `skipped`), stores the last one as `open`, moves `open_offset` to the first line of the open segment and `byte_offset` after the last complete line, and writes everything with one `store.ApplyFileUpdate`; `Sync(SyncFull)` processes every discovered file (the "skip unchanged file" rule comes in T027); settings `cc.*` are read with `store.SettingInt` once per sync
- [x] T021 [US1] Write tests and implement the app wiring in `internal/app/collectors.go` and `internal/app/collectors_test.go`, and call it from `internal/app/run.go`: `EnsureSource` with name `claude-code`, kind `claude_code`, `enabled=true`, `config_json` = `claudecode.DefaultConfigJSON(runtime.GOOS)` after the store opens (an existing row stays unchanged); register the `claude_code` factory in the scheduler registry (decode config with `ParseConfig`, build the `Collector` with `LLMWorkDir(cfg.DataDir)`, `os.Getenv`, the daemon logger); the adapter maps `TriggerTimer`/`TriggerManual` → `SyncFull`, `TriggerWatcher` → `SyncDirty` and copies the counters into `scheduler.Result`; a config error becomes a `*scheduler.JobError{Kind:"config"}`; replace the comment "The registry is empty in this feature" in `run.go`

**Checkpoint**: MVP. Running the daemon indexes existing sessions into records and segments.

---

## Phase 4: User Story 2 - New work is picked up fast and only once (Priority: P1)

**Goal**: Incremental reading, open/idle close, resume, truncate rebuild, watcher freshness,
backfill progress.

**Independent Test**: Process `resume.jsonl`, append `resume_appended.jsonl`, process again: only new
segments with the next `seq`; a third sync creates nothing.

### Tests for User Story 2 ⚠️

- [x] T022 [P] [US2] Add incremental tests to `internal/collector/claudecode/collector_test.go`: a second `SyncFull` without file change creates 0 segments and 0 queue entries and does not read the file (size and mtime equal); `resume.jsonl` then appended `resume_appended.jsonl` → only new segments with the next `seq`, old segments unchanged (same `id`, `content_hash`, status); a `carded` segment (set directly in the store) is never changed; `partial_line.jsonl` → no error, the incomplete line is not stored, after the rest of the line is appended it is read in full; a daemon restart (new `Collector` on the same store) continues from the saved positions; the same session file in two roots gives one item (same `external_id`) and two `source_files` rows, without duplicate segments
- [x] T023 [P] [US2] Add idle-close tests to `internal/collector/claudecode/collector_test.go` with an injected `Now`: an `open` segment whose `last_line_at` is older than `cc.idle_minutes` (30) becomes `pending` (or `skipped` per filters) on the next `Sync` of any mode, without a file read; a younger one stays `open`; `HasOpenSegments` reports true/false
- [x] T024 [P] [US2] Add truncate tests to `internal/collector/claudecode/collector_test.go`: a file rewritten shorter than `byte_offset` is read again from 0; `open` and `pending` segments are rebuilt with the same `seq` numbers; `carded`/`skipped` segments are not changed and a rebuilt segment with the same `from_uuid` as a kept one is not inserted again (research R7)
- [x] T025 [P] [US2] Write watcher tests `internal/collector/claudecode/watcher_test.go` and a stub `watcher.go` with the API of `contracts/collector-api.md` (`Watcher`, `NewWatcher`, `WatcherOption`, `Run`) using a temp root, a fake clock option and a counting `trigger` func: a write to `<project>/<id>.jsonl` marks it dirty and calls `trigger` once after 5 s of quiet; several fast writes give one call; a new project folder created after start is watched; files in `<uuid>/` sub-folders are ignored; while the collector has open segments, `trigger` is called every 60 s; `Run` returns after the context is cancelled and closes the fsnotify watcher; a root that cannot be watched raises the `watch_failed` warning and `Run` keeps working for other roots
- [x] T026 [P] [US2] Write tests in `internal/store/warnings_test.go` (extend) and `internal/collector/claudecode/collector_test.go` for backfill: discovery inserts new files with `mtime` NULL before processing; `BackfillProgress` shows `processed < total` during a sync interrupted by context cancel and `processed == total` after a full sync

### Implementation for User Story 2

- [x] T027 [US2] Implement incremental reading, restart continuation and "skip unchanged file" in `internal/collector/claudecode/collector.go` until T022 passes; register discovered files with `mtime` NULL first (T026)
- [x] T028 [US2] Implement idle close in `internal/collector/claudecode/collector.go` until T023 passes, using `store.ListOpenSegments` and `store.CloseSegments`; run it at the end of every `Sync`
- [x] T029 [US2] Implement the truncate rebuild in `internal/collector/claudecode/collector.go` until T024 passes (`ReplaceFromSeq` in `FileUpdate`); add the normalization version of research R21: constant `normVersion = 1`, stored in `sources.cursor` as `{"norm_version":1}`; a `SyncFull` that finds a different or missing value on a source with tracked files resets `byte_offset` and `open_offset` of every file to 0 and rebuilds through the same path; add a test in `collector_test.go` (change the stored value, sync, check that only `open`/`pending` segments are rebuilt and `carded` ones are unchanged)
- [x] T030 [US2] Implement `internal/collector/claudecode/watcher.go` until T025 passes: fsnotify on each root and project folder, dirty set in the `Collector` (`MarkDirty`), 1 s check loop, 5 s debounce, 60 s idle tick while `HasOpenSegments`; `Sync(SyncDirty)` processes and clears only dirty paths that were quiet for 5 s
- [x] T031 [US2] Start one `Watcher` per enabled `claude_code` source in `internal/app/collectors.go` with the daemon context and `trigger = func() { sched.TriggerWith(id, scheduler.TriggerWatcher) }`; stop it on shutdown before the store closes; add a test in `internal/app/collectors_test.go` that a file write in a temp root leads to a `watcher` sync run within 10 s (fake or short clock)
- [x] T032 [US2] Add `backfill` to `SourceStatus` in `internal/app/status.go` from `store.BackfillProgress` (present only while `processed < total`), in JSON and text form per `contracts/status-output.md`; extend `internal/app/status_test.go`

**Checkpoint**: Fresh, duplicate-free, restart-safe collection.

---

## Phase 5: User Story 3 - Long autonomous runs become one short digest (Priority: P2)

**Goal**: Run detection and the deterministic digest.

**Independent Test**: `run_night.jsonl` gives exactly 1 run segment ≤ 12 000 characters with all
digest blocks.

### Tests for User Story 3 ⚠️

- [x] T033 [P] [US3] Write tests `internal/collector/claudecode/digest_test.go` and a stub `digest.go`: kind rule (`run` when `tool_calls >= cc.run_min_tool_calls` (40), or `duration >= cc.run_min_minutes` (30) and `tool_calls >= 10`; else `dialog`, with boundary cases 39/40 and 9/10 calls); digest block order and format of `contracts/segment-text.md` "Run segment" (empty blocks left out except `TASK`, `FINAL MESSAGE`, `STATS`); limits of research R16 ("15 notes × 400 chars", "10 errors", "20 commits", "30 plan items", top 10 folders, cut `TASK` and `FINAL MESSAGE` to 3 000 chars and then notes when > 12 000); note selection (assistant text > 200 chars or containing «решил», «вместо», «не получилось», «отклон» (Russian: "decided", "instead", "did not work", "rejected"), "decided", "instead", "blocked"); "attempts until fix" per research R16; golden file `testdata/run_night.digest.golden` (updated with `-update`)
- [x] T034 [P] [US3] Add a collector test in `internal/collector/claudecode/collector_test.go`: `run_night.jsonl` → exactly 1 segment, kind `run`, `text_chars <= 12000`, `stats_json` has all keys of `contracts/segment-text.md` with `tool_calls=300`, `commits=3`, `errors=5`

### Implementation for User Story 3

- [x] T035 [US3] Implement `internal/collector/claudecode/digest.go` until T033 passes
- [x] T036 [US3] Use the kind rule and the digest in `internal/collector/claudecode/segment.go` and `collector.go` at close time (an open segment keeps dialog text until close) until T034 passes; `stats_json` always has every key

**Checkpoint**: Night runs produce one compact segment.

---

## Phase 6: User Story 4 - The history is safe: no secrets, no loss, no self-indexing (Priority: P2)

**Goal**: Proof of redaction, `gone` handling, self-exclusion.

**Independent Test**: The in-memory secrets fixture leaves no secret in segments, items or logs; a
deleted file becomes `gone` with all data kept.

### Tests for User Story 4 ⚠️

- [x] T037 [P] [US4] Write `internal/collector/claudecode/secrets_test.go`: build a session in memory (written to a temp file) with one synthetic secret of every type of `redact.Default().Types()` (build each value at run time from parts, per the secret scanner rule) in user text, assistant text, a Bash command, a failed tool result, the first user message (title) and `gitBranch`; after `Sync`, no secret value is in any `segments.text`, `items.title`, `items.meta_json`, or in the captured log output (a `slog` handler that records all attributes); every segment has `redactions` equal to the count of masked values in it; the test fails when a new type is added to `redact` and not covered (loop over `Types()`)
- [x] T038 [P] [US4] Add tests to `internal/collector/claudecode/collector_test.go`: a processed file deleted from disk → after `SyncFull` its `source_files.state` is `gone`, the item, segments and a test card stay; the file created again → `state` back to `active`; a session with cwd equal to or under `LLMWorkDir` (not listed in `exclude_cwd`) and one under a configured `exclude_cwd` → all segments `skipped/excluded`, none `pending`

### Implementation for User Story 4

- [x] T039 [US4] Implement `gone` handling in `internal/collector/claudecode/collector.go` (`store.MarkSourceFilesGone` for tracked paths not found in a `SyncFull` whose root exists; back to `active` when found again) until T038 passes; fix any leak found by T037 in `collector.go` or `normalize.go`

**Checkpoint**: Secrets, loss and self-indexing are covered by tests.

---

## Phase 7: User Story 5 - Format changes and risky settings are visible, not fatal (Priority: P3)

**Goal**: Counters, format warning, retention warning, missing roots, status output.

**Independent Test**: `garbage_5pct` → processed, no warning; `garbage_25pct` → processed and a
`format` warning; missing `cleanupPeriodDays` → `retention` warning in `status`.

### Tests for User Story 5 ⚠️

- [x] T040 [P] [US5] Add tolerance tests to `internal/collector/claudecode/collector_test.go`: `garbage_5pct.jsonl` → valid lines processed, `ParseErrors` counted, no `format` warning; `garbage_25pct.jsonl` → processed and a `format` warning raised; the rule is "(parse errors + unrecognized) / lines > 20% with at least 20 lines in the run" (research R14); a file of 40 valid lines where half are known, ignored types (`system`, `file-history-snapshot`, `summary`) raises no warning; a later clean run clears the warning; unknown `type` and missing fields never stop the file; a file that cannot be opened (simulate with a directory named `x.jsonl` or a removed permission) keeps its position, sets `Partial`, and other files are processed
- [x] T041 [P] [US5] Write tests `internal/collector/claudecode/retention_test.go` and a stub `retention.go`: for a root ending in `.claude/projects` (or `\`), read `<root>/../settings.json`; missing file, missing key, invalid JSON or `cleanupPeriodDays < 365` → `retention` warning with the root path in the message; `>= 365` → warning cleared; the settings file is opened read-only and its bytes and mtime do not change; a root that does not exist → `root_missing` warning, other roots still processed, cleared when the root appears
- [x] T042 [P] [US5] Extend `internal/app/status_test.go` for `warnings` per `contracts/status-output.md`: always present (`[]` when none) in JSON, one `warning <kind>: <message>` line per warning in text form

### Implementation for User Story 5

- [x] T043 [US5] Implement counters, the `format` warning and per-file error handling in `internal/collector/claudecode/collector.go` until T040 passes; a file error becomes `Partial`, never a failed run, and logs only the path and the error class
- [x] T044 [US5] Implement `internal/collector/claudecode/retention.go` and the `root_missing` check in `discover.go` until T041 passes; run retention in the first `Sync` after start and in each `SyncFull`
- [x] T045 [US5] Add `warnings` to `SourceStatus` in `internal/app/status.go` from `store.ListWarnings` until T042 passes

**Checkpoint**: All five stories work and are independently tested.

---

## Phase 8: Polish & Cross-Cutting Concerns

- [x] T046 [P] Add `BenchmarkReopenOpenSegment` in `internal/collector/claudecode/bench_test.go`: a 20 MB open segment (built in a temp dir) re-read and rebuilt; add a timing test skipped in CI (`CI` env set) that fails above 300 ms (research R4)
- [x] T047 [P] Add a backfill test in `internal/collector/claudecode/backfill_test.go` (skipped with `-short`): 1 000 generated small sessions in a temp root → one `SyncFull` finishes without error, every file has `mtime` set, heap growth stays bounded (check `runtime.MemStats.HeapInuse` < 100 MB after the sync) (SC-010)
- [x] T048 [P] Check coverage of `internal/collector/...` with `mise exec -- go test -cover ./internal/collector/...`; add tests until it is ≥ 80% of lines (constitution VI)
- [x] T049 [P] Update `docs/design/architecture.md` (collector section: watcher, open segment, migration 0002) and add a "Status: implemented by feature 004; deviations" note at the top of `docs/design/spec-collector-claude-code.md` listing: fixtures path `internal/collector/claudecode/testdata/`, no shared `Collector` interface yet (R20), status `open` and `open_offset` (R4), `source_warnings` table (R8)
- [x] T050 Run the automated part of `specs/004-claude-code-collector/quickstart.md` (`mise run test`, `mise run check`), run `graphify update .`, and record the result in the phase review

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies
- **Foundational (Phase 2)**: depends on Phase 1; blocks all stories
- **US1 (Phase 3)**: depends on Phase 2 — MVP
- **US2 (Phase 4)**: depends on US1 (extends `collector.go`, `app/collectors.go`)
- **US3 (Phase 5)**: depends on US1 (`segment.go`); independent of US2
- **US4 (Phase 6)**: depends on US1; `gone` uses discovery of US2 (T027)
- **US5 (Phase 7)**: depends on US1; status parts depend on T032 (same file `status.go`)
- **Polish (Phase 8)**: after all stories

### Within Each User Story

- Test tasks first; they must fail before the implementation task.
- Stubs ship with the test task (red tests, green lint).
- `collector.go` is touched by many tasks: run them in ID order, never in parallel.

### Parallel Opportunities

- Phase 2: T006, T007, T008, T009, T010 in parallel after T003–T005 (different packages and files).
- US1: T011, T012, T013, T014 in parallel; then T016, T017, T018 in parallel.
- US2: T022–T026 (tests) in parallel.
- US3 and US4 test tasks can run in parallel with each other.
- Polish: T046–T049 in parallel.

### Parallel Example: User Story 1

```text
Task: "T011 normalization table tests in internal/collector/claudecode/normalize_test.go"
Task: "T012 segment boundary tests in internal/collector/claudecode/segment_test.go"
Task: "T013 project match tests in internal/collector/claudecode/project_test.go"
Task: "T014 filter tests in internal/collector/claudecode/filter_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate: run the daemon on a copy of real transcripts; check records and segments.

### Incremental Delivery

1. US1 → existing sessions are indexed (MVP).
2. US2 → fresh, no duplicates, restart-safe.
3. US3 → night runs as one digest.
4. US4 → secrets, loss and self-exclusion proven.
5. US5 → warnings in `status`.

## Notes

- Every task ends with `mise run check` green and one commit (Conventional Commits, lower-case scope,
  for example `feat(t020): ...`).
- No collected text in logs, errors or warnings.
- Do not edit generated Spec Kit files.
