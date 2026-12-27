---

description: "Task list for feature 013 Codex Session Collector"
---

# Tasks: Codex Session Collector

**Input**: Design documents from `specs/013-more-agent-collectors/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (source-config.md,
codex-format.md, collector-api.md), quickstart.md

**Tests**: Required. Constitution VI makes parsers, mapping and redaction test-first with fixtures
in `testdata/`. Write each test task first and make sure it fails before its implementation task.
When a test task needs exported API that does not exist yet, add a compiling stub in the same task
(bodies return zero values or `errors.New("not implemented")`), so the pre-commit lint passes with
red tests.

**FR-026 guard**: Every task that touches `internal/collector/claudecode/` must leave the existing
tests of that package passing **without any change to their expectations**. A task may add new test
files there; it must not edit existing assertions or golden files.

**Secret scanner rule (specs/004 research R19)**: Never write a synthetic secret as one string
literal in a Go, JSONL or Markdown file. Build secrets at run time from parts. `betterleaks` runs in
the pre-commit hook and in CI. Fixtures carry no real names, paths of real users, e-mail addresses
or secrets (research R15).

**Log rule**: No log record, error text, `JobError.SafeMsg` or warning message may contain collected
text (user or assistant text, commands, tool output, file content). Ids, counts and file paths are
allowed.

**Organization**: Tasks are grouped by user story (spec.md US1…US6). Every task ends with
`mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US6)

## Path Conventions

- Shared engine: `internal/collector/claudecode/` (the dialect seam, contracts/collector-api.md)
- New package: `internal/collector/codex/` (component `collector`, may depend on `claudecode`,
  `store` and `redact` only)
- Fixtures: `internal/collector/codex/testdata/` (generated, research R15)
- Store rule: `internal/store/projectslug.go`
- Wiring: `internal/app/collectors.go`, `internal/app/run.go`

---

## Phase 1: Setup

**Purpose**: Package skeleton and fixture builder

- [x] T001 Create `internal/collector/codex/doc.go` with the package comment: what the package does (reads Codex `rollout-*.jsonl` session files and feeds them to the shared engine of `internal/collector/claudecode` through a dialect), "never logs collected text", links to `specs/013-more-agent-collectors/contracts/codex-format.md` and `contracts/collector-api.md`; keep `.go-arch-lint.yml` unchanged (the package is inside the `collector` component) and confirm `mise run check` passes
- [x] T002 Create the fixture builder in `internal/collector/codex/fixtures_test.go` (package `codex`): a small Go builder API that writes JSONL lines in the Codex shape of research R2 (envelope `timestamp`, `type`, `payload`, `ordinal`, `metadata`; helpers `sessionMeta(id, cwd, originator, source, version, workspaceRoots)`, `turnContext(cwd)`, `taskStarted(turnID)`, `taskComplete(turnID, durationMs, last)`, `developerMsg(text)`, `envContext(cwd)` (a `response_item` user message with `<environment_context>`), `responseMsg(role, phase, text)`, `userItem(text)`, `agentItem(phase, text)`, `commandItem(argv, cwdURI, exitCode, output)`, `fileChangeItem(map path→{type, content}, status, stderr)`, `webSearchItem(query)`, `reasoningItem()`, `unknownItem(type)` (also used for a compaction-like item, see T014), `tokenCount()`, `worldState(full)`, legacy `userMessageEvent`, `agentMessageEvent`, `execCommandEnd`, `patchApplyEnd`, `planUpdate(steps)`); a test `TestGenerateFixtures` that runs only with the flag `-update` and writes `testdata/codex_dialog.jsonl` (repo folder `C:\Projects\demo-app`, 3 turns, 1 failed command and its retry, 1 file change), `testdata/codex_injected.jsonl` (developer and environment context at the start and a developer tool/skill update between turns), `testdata/codex_resume.jsonl` + `testdata/codex_resume_appended.jsonl`, `testdata/codex_run_night.jsonl` (1 user message "implement tasks.md", 300 commands incl. 3 `git commit -m` commands, 5 failed commands with retries, plan updates at start and end, long agent notes, a final message), `testdata/codex_partial_line.jsonl` (ends inside a line), `testdata/codex_garbage_5pct.jsonl` and `testdata/codex_garbage_25pct.jsonl` (≥ 40 lines each), `testdata/codex_desktop_chat.jsonl` (cwd `C:\Users\demo\Documents\Codex\2026-11-27\new-chat`), `testdata/codex_unknown_items.jsonl` (unknown item type, unknown `event_msg` type, unknown top-level type), `testdata/codex_legacy.jsonl` (only the legacy `event_msg` stream), with CRLF in at least one file, one session whose root and cwd have a space and non-Latin letters (`C:\Projects\демо приложение`, spec Edge Cases), and file names `rollout-<time>-<uuid>.jsonl` under `testdata/sessions/2026/11/27/` where a test needs the real layout; run it once and commit the generated files. Do not create a secrets fixture file (it is built in memory, T030)

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: The dialect seam in the shared engine, and the Codex config, dialect and line parser.
All stories need them.

**⚠️ CRITICAL**: No user story work starts before this phase is complete.

- [x] T003 Write the seam tests in `internal/collector/claudecode/dialect_test.go` (new file, package `claudecode`): the Claude Code dialect returned for a nil `Options.Dialect` has `Name() == "Claude Code"`, `MaxDepth() == 1`, `IsSessionFile` gives the same answers as today's `isSessionPath` for `<root>/<folder>/<file>.jsonl`, deeper files and `exclude_projects_glob` folders, `ExternalID` equals today's `externalID`, and its parser gives the same `Event` and class as `parseLine` for every existing fixture line; a fake test dialect (depth 3, one event per line) proves `Discover` finds `<root>/2026/11/27/x.jsonl`; add compiling stubs for the exported types of contracts/collector-api.md
- [x] T004 Implement `internal/collector/claudecode/dialect.go`: exported `LineKind` with `LineOK`, `LineIgnored`, `LineUnrecognized`, `LineParseError` (rename the unexported `lineKind` and its constants across the package), `ParserSeed{SessionID, Cwd, Version}`, `LineParser.Parse(line []byte, start int64) ([]Event, LineKind)`, the `Dialect` interface (`Name`, `NewParser`, `MaxDepth`, `IsSessionFile(rel []string, cfg Config)`, `ExternalID`, `Retention(root string) string`) and the unexported Claude Code dialect that wraps `parseLine`, the current folder rule, `externalID` and `RetentionProblem`; add `Options.Dialect` (nil = Claude Code) and resolve it in `New` in `internal/collector/claudecode/collector.go`; make T003 pass and keep every existing test of the package green with no expectation change
- [x] T005 Route parsing through the dialect in `internal/collector/claudecode/process.go` (`readFrom`) and `internal/collector/claudecode/idle.go` (`rereadSegment`): create one parser per pass with a `ParserSeed` from the stored item (`meta_json` keys `cwd`, `cli_version` and `item_stream`, the item `external_id`); add `ParserSeed.ItemStream` and a sticky `Event.ItemStream` flag that the engine stores in `meta_json` as `item_stream`, the same way it stores `cwd` (research R3, FR-015a); add the field in T004 with the other seam types, append all events of a line with the same start offset, keep the line counters per physical line; add a test with a fake stateful dialect in `internal/collector/claudecode/dialect_test.go` that proves the seed reaches the parser in a pass that starts at `open_offset` and in the idle re-read (research R5)
- [x] T006 Use `Dialect.MaxDepth` and `Dialect.IsSessionFile` in `Discover` (`internal/collector/claudecode/discover.go`), `isSessionPath` (`internal/collector/claudecode/collector.go`) and the `Watcher` (`internal/collector/claudecode/watcher.go`): walk and watch folders down to the depth, and on a `Create` of a folder whose depth is below the limit add a watch for it and its sub-folders; add `internal/collector/claudecode/dialect_watch_test.go` (fake dialect, depth 3, injected clock): a file written in a day folder created after `Run` started is marked dirty and triggers a sync (FR-005); the Claude Code watcher tests stay unchanged
- [x] T007 Use `Dialect.Name` in the format warning text and the warning and failure log texts in `internal/collector/claudecode/collector.go` and `watcher.go` (the Claude Code texts must stay byte-equal: "the Claude Code format may have changed: ..."), call the retention check only through `Dialect.Retention` in `internal/collector/claudecode/retention.go`, and add `Options.QuietMissingRoots`: when true, `checkRoots` in `internal/collector/claudecode/discover.go` raises no `root_missing` warning and clears an old one; tests in `internal/collector/claudecode/dialect_test.go` for the fake dialect name in the warning, no retention warning when `Retention` returns "", and quiet roots
- [x] T008 [P] Add `Block.Label` in `internal/collector/claudecode/parse.go` and print `[<ToolName>: <Label>]` in the default branch of `toolMarker` in `internal/collector/claudecode/normalize.go` only when `Label` is set; add `Config.ExcludeCwdGlob` in `internal/collector/claudecode/config.go` (never filled by the Claude Code `ParseConfig`) and apply it in `isExcludedCwd` in `internal/collector/claudecode/filter.go` to the last folder name of the cwd with `path.Match` (research R11); table tests in a new file `internal/collector/claudecode/seam_markers_test.go`
- [x] T009 Write `internal/collector/codex/config_test.go` and implement `internal/collector/codex/config.go` per contracts/source-config.md: `ParseConfig(raw, goos string) (claudecode.Config, bool, error)` (empty or `{}` → default roots and `defaultRoots = true`; Windows roots `%CODEX_HOME%\sessions`, `%CODEX_HOME%\archived_sessions`, `%USERPROFILE%\.codex\sessions`, `%USERPROFILE%\.codex\archived_sessions`; other systems `$CODEX_HOME/...`, `$HOME/.codex/...`; `exclude_projects_glob` maps to `Config.ExcludeCwdGlob`; unknown keys ignored; a root given as a WSL path (`\\wsl$\Ubuntu\home\demo\.codex\sessions`) is kept as written, as for Claude Code (FR-003); a wrong type → the error text `config: invalid codex source config` with no input text; this task needs `Config.ExcludeCwdGlob` from T008, so it runs after T008), `const DefaultConfigJSON = "{}"`
- [x] T010 [P] Write the line-class tests in `internal/collector/codex/parse_test.go` (table over contracts/codex-format.md "Line classes": not JSON → `LineParseError`; no `type` or an unknown top-level type → `LineUnrecognized`; `session_meta`, `turn_context`, every `response_item`, `world_state`, `token_usage_record`, `event_msg` `task_started`, `task_complete`, `token_count`, `thread_settings_applied` and an unknown `event_msg` type → `LineIgnored`; a 1 MB `session_meta` with large `base_instructions` is classified without decoding the instructions; line ids `o<ordinal>`, `o<ordinal>#2`, `b<offset>` (research R5); parser state: session id from `session_meta.payload.id`, cwd from `session_meta`, `turn_context` and a `file:///C:/...` command cwd, version, client, and the values of a `ParserSeed`) with a compiling stub
- [x] T011 Implement the stateful parser in `internal/collector/codex/parse.go`: decode the envelope (`type`, `timestamp`, `ordinal`) first and the payload only for the types that need it, keep the state of T010, return `claudecode.LineKind` and events with `Timestamp`, `SessionID`, `Cwd`, `Version` from the state; make T010 pass
- [x] T012 Write `internal/collector/codex/dialect_test.go` and implement `internal/collector/codex/dialect.go`: `NewDialect()` with `Name() == "Codex"`, `MaxDepth() == 3`, `IsSessionFile` true for `rollout-*.jsonl` (case-insensitive extension) at depth 0–3 and false for other names and deeper files, `ExternalID` = the session id of the events or else the uuid at the end of the file name (`rollout-2026-11-27T22-10-54-<uuid>.jsonl`), `Retention` always "" (research R6, R7)
- [x] T013 Implement `New(opts claudecode.Options, rawConfig string) (*claudecode.Collector, error)` in `internal/collector/codex/collector.go`: parse the config (T009), set `opts.Config`, `opts.Dialect = NewDialect()` and `opts.QuietMissingRoots = defaultRoots`, call `claudecode.New`; tests in `internal/collector/codex/collector_test.go`: a collector over an empty temp root (default config) syncs with no error and no warning, even when the default roots do not exist (FR-004); a root that the user configured by hand and that does not exist gives exactly one `root_missing` warning over two syncs (FR-004)

**Checkpoint**: The engine accepts a dialect, the Claude Code suite is unchanged and green, and the
Codex parser classifies lines.

---

## Phase 3: User Story 1 - Finished Codex sessions reach the database without user action (Priority: P1) 🎯 MVP

**Goal**: Codex sessions become session records of the `codex` source with clean segments and the
right project, with no manual step.

**Independent Test**: Sync the fixture `codex_dialog` from a test root; one session record and
dialog segments exist; the text has user and assistant lines, the failed command and one-line
markers, and no injected context, reasoning or successful output (spec US1).

### Tests for User Story 1

- [x] T014 [P] [US1] Item mapping table tests in `internal/collector/codex/items_test.go` per contracts/codex-format.md "Items → events": `UserMessage` → `user` text (parts joined), a user text that starts with `<environment_context>`, `<user_instructions>`, `<turn_aborted>` or `# AGENTS.md instructions` → no event; `AgentMessage` (both phases) → `assistant` text; `CommandExecution` → `tool_use Bash` + `tool_result` with `IsError = exit_code != 0` and the output; command string from `["powershell.exe","-Command",script]`, `["pwsh","-Command",...]`, `["bash","-c",...]`, `["cmd","/c",...]` → the script, other argv → joined with spaces; `FileChange` `add`/`update` → `tool_use Edit` with `file_path` per path, `delete` → `tool_use Delete` with `Label` = path, a failed change → a `tool_result` error with `stderr`, and the file content or diff is in no block; `Extension` `web.search` → `tool_use WebSearch` with `Label` = query; an unknown item type → `tool_use <type>`, also for an item type named like a compaction (`ContextCompaction`, `Compaction`): no compaction item is known from real samples, so it gives the generic marker and never invented summary text (T041 may add a real mapping); `Reasoning` → no event
- [x] T015 [P] [US1] Add the Codex Desktop chat-folder rule tests to `internal/store/projectslug_test.go`: `C:\Users\demo\Documents\Codex\2026-11-27\new-chat`, the same with `/` separators, a sub-folder of it, and `/home/demo/Documents/Codex/2026-11-27/x` → `ok = false`; `C:\Projects\Codex` (a repo named Codex), `C:\Work\2026-11-27\x` (a date folder outside `Codex`) and `C:\Projects\acme-b2c` → the existing results (research R9)
- [x] T016 [US1] End-to-end tests in `internal/collector/codex/collector_test.go` with a temp store: `codex_dialog` under `<root>/2026/11/27/` → one item (`kind = session`, `external_id` = the session uuid, title = the first real user message cut to 120 characters, `meta_json` keys `cwd`, `cli_version`, `originator`, `client_source`, `root`, `cwd_excluded`), project `demo-app`, dialog segments whose text matches a golden file `testdata/codex_dialog.text.golden`; `codex_injected` → no injected text in any segment or the title (SC-006); `codex_desktop_chat` → the item has no project and no new project row (FR-013a); a session whose cwd changes between turns keeps the project of the first cwd (FR-013); the session with a space and non-Latin letters in its root and cwd is found and gets its project; a short session → `skipped/too_short` with the `cc.*` thresholds (FR-016)

### Implementation for User Story 1

- [x] T017 [US1] Implement `internal/collector/codex/items.go` (item → events, command extraction, `file://` URI decode, injected-tag filter, labels) and call it from `parse.go` for `item_completed` lines; make T014 pass
- [x] T018 [P] [US1] Implement the chat-folder rule in `store.ProjectFromCwd` in `internal/store/projectslug.go` after the home check and before the worktree rules (`<any>\Codex\<YYYY-MM-DD>\<chat>[\...]`, folder names without case, either separator); make T015 pass and keep the other store tests green
- [x] T019 [US1] Fix what T016 shows until it passes (expected: only the codex package; the engine must not need Codex-specific branches); record in the task commit which engine file, if any, changed and why
- [x] T020 [US1] Wire the source in `internal/app/collectors.go` and `internal/app/run.go`: `ensureCodexSource` (kind `codex`, name `codex`, enabled, `config_json` = `codex.DefaultConfigJSON`; an existing row stays unchanged), a collector set and factory for kind `codex` that calls `codex.New` with the same `LLMWorkDir`, `Store`, `Getenv`, `Logger` and `ProjectRules` as the Claude Code set, registered in `registerCollectors`; the job adapter is shared; tests in `internal/app/collectors_test.go`: a fresh database gets both default sources, a second start does not change the `codex` row, a sync of a `codex` source over a temp root runs the collector, and the scheduler logs no "no job factory for source kind" for `codex` (FR-001, FR-002)

**Checkpoint**: US1 works alone: Codex sessions are indexed with projects (MVP).

---

## Phase 4: User Story 2 - New Codex work is picked up fast and only once (Priority: P1)

**Goal**: Fresh lines reach the database in seconds; restarts, resumed sessions and repeated syncs
create nothing twice.

**Independent Test**: Sync `codex_resume`, append `codex_resume_appended`, sync again, then sync a
third time with no change (spec US2).

### Tests for User Story 2

- [x] T021 [P] [US2] Incremental tests in `internal/collector/codex/incremental_test.go`: resume → only new segments with the next sequence numbers and no change to segments that have cards; an unchanged re-sync → 0 segments and 0 queue entries (SC-003); `codex_partial_line` → no error, the cut line is read in full after it is completed; a file cut below `byte_offset` → read again from 0, only `pending` segments rebuilt; an open segment closed by idle time (`cc.idle_minutes`) through the idle re-read gives the same text as a pass from offset 0 (research R5 seed); a daemon restart (new Collector over the same store) adds nothing
- [x] T022 [P] [US2] Watcher test in `internal/collector/codex/watcher_test.go` with an injected clock: a line written to an existing session file and a new file in a new day folder (`2026/11/28/`, created after `Run` started) are both marked dirty and trigger a sync within the quiet time; a full scan finds a file changed while no watcher ran (FR-005, FR-006); the time from the write to the sync is under 10 seconds on the injected clock (SC-001)

### Implementation for User Story 2

- [x] T023 [US2] Start watchers for enabled `codex` sources in `internal/app/collectors.go` (`startClaudeCodeWatchers` covers both kinds, using each source's own collector and roots); test in `internal/app/collectors_test.go` that a `codex` source gets a watcher and a disabled one does not
- [x] T024 [US2] Fix what T021 and T022 show until they pass (expected: seed handling in `internal/collector/codex/parse.go`)

**Checkpoint**: US1 and US2 work: fresh, no duplicates, restart-safe.

---

## Phase 5: User Story 3 - The old Codex history is imported on the first start (Priority: P2)

**Goal**: All Codex sessions already on disk, including archived ones, are imported once.

**Independent Test**: 50 fixture sessions under an empty state are all processed with "N of M"
progress (spec US3).

- [x] T025 [P] [US3] Backfill tests in `internal/collector/codex/backfill_test.go`: 50 generated sessions across three day folders → all items created and the progress counters of the sync report 50 of 50; a store that already holds Claude Code items, segments and cards is unchanged after the Codex backfill (US3 scenario 3)
- [x] T026 [P] [US3] Archive tests in `internal/collector/codex/archive_test.go`: a session read under `sessions/2026/11/27/` and then moved (same file name) to the `archived_sessions` root → after a full sync one item, the old path `gone`, the archive path takes over, no duplicate segments, no lost segment (FR-011); a session that exists in both roots at the same time → the second file is a mirror and adds nothing
- [x] T027 [US3] Fix what T025 and T026 show until they pass (expected: none; the mirror and hand-over logic of specs/004 is reused, research R6)

**Checkpoint**: The old history is in the database.

---

## Phase 6: User Story 4 - Long autonomous Codex runs become one short digest (Priority: P2)

**Goal**: A long run gives one run segment with the shared digest.

**Independent Test**: `codex_run_night` gives exactly one run segment of at most 12 000 characters
equal to its golden digest (spec US4, SC-004).

- [x] T028 [P] [US4] Digest test in `internal/collector/codex/digest_test.go`: `codex_run_night` → exactly 1 segment of kind `run`, text ≤ 12 000 characters, equal to `testdata/codex_run_night.digest.golden` (written with `-update`), `stats_json` with `tool_calls = 300`, `commits = 3`, `errors = 5`, `todo_first` and `todo_last` from the plan updates; the three commit messages and the error attempts are in the digest
- [x] T029 [US4] Map the legacy `plan_update` event to `tool_use TodoWrite` (`todos` = `{content: step, status}`) in `internal/collector/codex/items.go` and make sure `git commit -m` in a command string counts a commit; make T028 pass. If Codex Desktop plan items appear in the real samples of T041, map them the same way

**Checkpoint**: Night runs are one digest.

---

## Phase 7: User Story 5 - Codex history is safe and the daemon is not disturbed (Priority: P2)

**Goal**: No secrets, no loss, no self-indexing, and format drift is a warning.

**Independent Test**: The in-memory secrets fixture leaks nothing; the 5% and 25% garbage fixtures
are both processed and only the second warns (spec US5).

- [x] T030 [P] [US5] Secrets test in `internal/collector/codex/secrets_test.go`: build a session in memory (secret values made from parts at run time) with secrets in the user text, the agent text, a command, the output of a failed command, a file-change `content`, the cwd and the title; after a sync no secret value is in any segment text, the item title, `meta_json`, a warning message or the captured log; each segment stores its replacement count; the file-change content is in no segment at all (FR-019, SC-005)
- [x] T031 [P] [US5] Safety tests in `internal/collector/codex/safety_test.go`: a deleted processed file → state `gone`, item, segments and cards stay (FR-010, SC-007); a session under `exclude_cwd`, under the LLM work folder and a session whose cwd folder name matches `exclude_projects_glob` → all segments `skipped/excluded` (FR-018, research R11); a non-interactive session (`originator = codex_exec`, `source = exec`) is collected like an interactive one (FR-017a)
- [x] T032 [P] [US5] Drift tests in `internal/collector/codex/format_test.go`: `codex_garbage_5pct` → processed, bad lines counted, no warning; `codex_garbage_25pct` → processed and a `format` warning whose text starts with "the Codex format may have changed"; `codex_unknown_items` → the unknown item type gives a generic marker, the unknown `event_msg` type is ignored and does not count, the unknown top-level type counts as unrecognized (FR-020, FR-021, SC-008)
- [x] T033 [US5] Legacy stream test and mapping: `codex_legacy` in `internal/collector/codex/legacy_test.go` gives the same segment text shape as the item stream for `user_message`, `agent_message`, `exec_command_end`, `patch_apply_end`; a file with both an `item_completed` line and later legacy message events counts each message once, also when the legacy events come in a later pass (the parser starts with `ParserSeed.ItemStream = true`, research R3, FR-015a); implement the legacy mapping in `internal/collector/codex/items.go`
- [x] T034 [US5] Fix what T030–T032 show until they pass

**Checkpoint**: Safety and drift rules are proven for Codex.

---

## Phase 8: User Story 6 - Codex work is visible as Codex everywhere (Priority: P3)

**Goal**: The Codex source and its cards are shown as `codex` in status, API, TUI, panel, search
and MCP.

**Independent Test**: After a sync, the status output and `/sources` list `codex` with counters, and
a card made from a Codex segment names `codex` as its source (spec US6).

- [x] T035 [P] [US6] Status test in `internal/app/status_test.go`: a store with a synced `codex` source shows it in the status report with its sync counters and warnings next to `claude_code`
- [x] T036 [P] [US6] Downstream tests: the carder input of a batch from a `codex` item has `source: codex` (`internal/carder/input_test.go`); `sourceLabel("codex") == "codex"` in `internal/mcpserver/decisions_test.go`; the local API `/sources` lists the `codex` source (`internal/api/overview_test.go`) (FR-022, FR-024)
- [x] T037 [US6] Fix what T035 and T036 show until they pass (expected: none, research R16)

**Checkpoint**: All stories work.

---

## Phase 9: Polish & Cross-Cutting Concerns

- [x] T038 [P] Benchmarks in `internal/collector/codex/bench_test.go`: parse 1 000 lines shaped like the real files (an 18 KB `base_instructions` meta line, `world_state` snapshots, `response_item` duplicates) and a first sync over 1 000 generated sessions with bounded memory (SC-009); record the numbers in the task commit
- [x] T039 [P] Check coverage: `mise exec -- go test -cover ./internal/collector/...` ≥ 80% of lines for `internal/collector/codex` and not lower than before for `internal/collector/claudecode` (constitution VI, NFR-08)
- [x] T040 [P] Docs: update the "Planned" line in `README.md` (Codex is collected), add the Codex collector to `docs/design/architecture.md` (collector layer: the dialect seam and the two dialects), and add a short Codex note to `docs/design/spec-collector-claude-code.md` §1 that points to this feature; English only
- [ ] T041 Ask the user for real samples of a Codex CLI session (best from macOS or Linux), a `codex exec` run with plan updates and commits, a `codex resume` session and a session that Codex compacted. Only raw `rollout-*.jsonl` files count: a Markdown export of the visible messages is not a session file. Send the request at the start of Phase 2; T029 and T033 read the result, and if no sample arrives they go on with synthetic fixtures marked as synthetic; compare them with research R2 and R3 and the legacy fixture; update `research.md`, `contracts/codex-format.md`, the fixture builder and the mapping where they differ; never commit the real files
- [ ] T042 Run the manual check of `quickstart.md` on a machine with Codex (include SC-011: an agent over MCP finds a decision that exists only in a Codex session with its first query) and record the result in `specs/013-more-agent-collectors/checklists/manual-check.md` (dates, Codex version, pass or fail per step, no collected text)
- [x] T043 Final gate: `mise run check` green, `graphify update .`, and the full `internal/collector/claudecode` suite unchanged (FR-026, SC-010)

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies
- **Foundational (Phase 2)**: depends on Phase 1; blocks all stories. T003 → T004 → T005 → T006 → T007
  in order (same package and files); T008 and T010 in parallel after T004; T009 after T008 (it uses `Config.ExcludeCwdGlob`); T011 after T010; T012, T013
  after T011
- **US1 (Phase 3)**: depends on Phase 2 — MVP
- **US2 (Phase 4)**: depends on US1 (uses the wiring of T020 and the mapping of T017)
- **US3 (Phase 5)**: depends on US1; independent of US2
- **US4 (Phase 6)**: depends on US1; independent of US2 and US3
- **US5 (Phase 7)**: depends on US1; T033 touches `items.go` after T029
- **US6 (Phase 8)**: depends on US1 (T020)
- **Polish (Phase 9)**: after all stories. T041 is the exception: send the sample request at the start of Phase 2, and read the result before T029 and T033

### Within Each User Story

- Test tasks first; they must fail before the implementation task.
- Stubs ship with the test task (red tests, green lint).
- `internal/collector/codex/items.go` is touched by T017, T029 and T033: run them in ID order.
- `internal/app/collectors.go` is touched by T020 and T023: run them in ID order.

### Parallel Opportunities

- Phase 2: T008 and T010 in parallel after T004 (T009 follows T008).
- US1: T014, T015 in parallel; T018 in parallel with T017.
- US2: T021, T022 in parallel.
- US3, US4 and US5 test tasks can run in parallel with each other once US1 is done.
- US6: T035, T036 in parallel.
- Polish: T038, T039, T040 in parallel.

### Parallel Example: User Story 1

```text
Task: "T014 item mapping table tests in internal/collector/codex/items_test.go"
Task: "T015 chat-folder rule tests in internal/store/projectslug_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2 (the seam with the Claude Code suite unchanged).
2. Complete Phase 3 (US1).
3. Stop and validate: run the daemon on a copy of real Codex sessions; check records, projects and
   segments.

### Incremental Delivery

1. US1 → Codex sessions are indexed with projects (MVP).
2. US2 → fresh, no duplicates, restart-safe.
3. US3 → old and archived history imported.
4. US4 → night runs as one digest.
5. US5 → secrets, loss, self-exclusion and drift proven.
6. US6 → visible as `codex` everywhere.

## Notes

- Every task ends with `mise run check` green and one commit (Conventional Commits, lower-case scope,
  for example `feat(t017): ...`).
- No collected text in logs, errors or warnings.
- Do not edit generated Spec Kit files.
- Do not commit the real Codex session files the user shared.
