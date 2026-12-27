# Research: Codex Session Collector

**Feature**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md) | **Date**: 2026-11-27

Inputs: the spec, the Claude Code collector (`internal/collector/claudecode`, specs/004), and four
real Codex Desktop session files (Codex 0.171.0-alpha, 2026-11-27) that the user shared for this
plan. The real files are not in the repository; this document keeps only their structure.

## R1. How to reuse the Claude Code pipeline

- **Decision**: Add a small, exported *dialect* seam to `internal/collector/claudecode` and a new
  package `internal/collector/codex` that implements it. The Codex package turns Codex lines into the
  existing `claudecode.Event` / `claudecode.Block` model; everything after parsing (segments,
  normalization, run digest, filters, idle close, rebuild, mirrors, gone files, warnings, the
  all-or-nothing `ApplyFileUpdate`, the watcher) is the same code. A nil dialect in
  `claudecode.Options` means the Claude Code dialect, so the Claude Code wiring and tests do not
  change (spec FR-025, FR-026).
- **Rationale**: The engine is about 3 000 lines plus 8 000 lines of package-internal tests that call
  unexported functions. Copying it breaks FR-025; moving it to a new package now means moving all
  those tests and renaming every call, with a high risk for FR-026 and no gain for this feature. The
  seam needs about ten touch points (listed in [contracts/collector-api.md](contracts/collector-api.md)).
  Constitution VIII: this is the second real use, so the abstraction is now allowed (specs/004
  research R20 planned it for this feature).
- **Alternatives considered**:
  - *Copy the engine into `codex`*: rejected, FR-025 and double maintenance.
  - *Extract the engine to `internal/collector/session` now*: rejected for this feature, large move
    of internal tests and higher risk for FR-026. It stays the natural step when a third agent
    (Cursor) arrives; the seam defined here is the interface that move would keep.
  - *Write Codex lines into Claude Code JSONL and feed the existing parser*: rejected, a second file
    format on disk and lost fields (exit codes, change types).

## R2. Codex session file format (observed)

- **Files**: `<CODEX_HOME>/sessions/YYYY/MM/DD/rollout-<local time>-<session uuid>.jsonl`;
  archived sessions are in `<CODEX_HOME>/archived_sessions/` (flat). `CODEX_HOME` defaults to
  `~/.codex`. The session uuid at the end of the file name equals `session_meta.payload.id`.
- **Line envelope**: `{"timestamp": RFC3339 ms UTC, "type": ..., "payload": {...}, "ordinal": n,
  "metadata": {...}}`. `ordinal` counts lines from 0 without gaps. The file is append-only: a later
  copy of the same session kept every earlier byte and added lines at the end.
- **Line types seen**: `session_meta` (first line: `id`, `cwd`, `originator` such as
  `Codex Desktop`, `source` such as `vscode`, `cli_version`, `runtime_workspace_roots`, an 18 KB
  `base_instructions`), `turn_context` (per turn: `cwd`, `model`, policies), `world_state` (settings
  snapshot, `full: true` or a partial update), `response_item` (what the model sees), `event_msg`
  (what the interface sees), `token_usage_record`.
- **`response_item` payload types**: `message` (roles `developer`, `user`, `assistant`; assistant
  `phase` is `commentary` or `final_answer`), `reasoning` (encrypted), `custom_tool_call` /
  `custom_tool_call_output` (tool `exec`: a JavaScript program that calls `tools.exec_command`,
  `tools.web__run`, patches and tool lookups), `function_call_output` (companion page calls),
  `additional_tools`, `configuration_update`.
- **`event_msg` payload types**: `task_started` / `task_complete` (turn marks with `turn_id`,
  `duration_ms`, `last_agent_message`), `item_completed` (finished interface items), `token_count`,
  `thread_settings_applied`.
- **`item_completed.item` types**: `UserMessage` (`content[].text`), `AgentMessage` (`content[].text`,
  `phase`), `CommandExecution` (`command` argv, `parsed_cmd[]` with `type` such as `read` or
  `unknown` and `cmd`, `cwd` as a `file:///` URI, `exit_code`, `duration`, `aggregated_output`),
  `FileChange` (`changes`: path → `{type: add|update|delete, content|diff}`, `status`, `stdout`,
  `stderr`), `Extension` (`kind: web.search`, `query`, `results`), `Reasoning` (`raw_content`,
  `summary_text`).
- **Injected context**: `developer` messages (system prompt, app context, multi-agent role, time,
  tool and skill updates between turns) and a `user` message with `<environment_context>`; they exist
  only as `response_item` lines. They never appear as `UserMessage` items.
- **Not seen yet**: a Codex CLI session, a non-interactive `codex exec` run, plan updates, agent
  commits, a resumed session through `codex resume`, a compacted session (the shape of its
  summary is unknown), an archived file, and any session from macOS or Linux. See R3 and R15.

## R3. Which stream is the source of truth

- **Decision**: Build events only from `event_msg` lines. `item_completed` items are the main
  stream. Every `response_item` line is a known, ignored line (it counts as read, never as
  unrecognized and never adds text). This satisfies spec FR-015a (each event once) and FR-015
  (injected context lives only in `response_item`).
- **Legacy stream**: older Codex CLI files have no `item_completed` lines and use
  `event_msg` types `user_message` (`message`), `agent_message` (`message`), `exec_command_end`
  (`command`, `exit_code`, `aggregated_output` or `stdout`/`stderr`), `patch_apply_end` (`success`,
  `changes`) and `plan_update` (`plan[]` with `step` and `status`). The parser maps them the same
  way (R4). This mapping is from public knowledge of the format, not from a sample: tasks must ask
  for a real CLI file before the feature is closed, and fixtures for it are marked synthetic. When a
  file has any `item_completed` line, legacy message events in it are ignored, so a mixed file is
  never counted twice. A pass can start in the middle of a file (read position, idle re-read), so
  the parser cannot see the earlier lines. The engine keeps the fact "this session has item
  lines" as the sticky meta key `item_stream` and gives it back as `ParserSeed.ItemStream`; the
  parser then ignores legacy message events from the first line of the pass.
- **Rationale**: the `item_completed` items carry the real command, exit code, change type and web
  query; `response_item` hides the command inside JavaScript and has no exit code.
- **Alternatives considered**: `response_item` as the source (rejected: no exit codes, commands
  inside scripts, injected context mixed in); both streams with de-duplication by id (rejected: the
  ids differ between the streams, the matching would be fragile).

## R4. Mapping to the event model

| Codex input | Event(s) |
|---|---|
| `UserMessage` item, legacy `user_message` | `Type=user`, one `text` block (all text parts joined). A text that starts with an injected tag (`<environment_context>`, `<user_instructions>`, `<turn_aborted>`, `# AGENTS.md instructions`) is ignored |
| `AgentMessage` item, legacy `agent_message` | `Type=assistant`, one `text` block |
| `CommandExecution` item, legacy `exec_command_end` | `assistant` with `tool_use` `Bash` (`input.command` = the command string, R12) and `user` with `tool_result` (`IsError = exit_code != 0`, `Text` = output) |
| `FileChange` item, legacy `patch_apply_end` | `assistant` with one `tool_use` per path: `Edit` (`file_path`) for `add` and `update`, `Delete` with the path as label for `delete`; a failed change adds a `tool_result` error with `stderr` |
| `Extension` item `web.search` | `assistant` with `tool_use` `WebSearch`, label = query |
| other `Extension` kinds, other unknown item types | `assistant` with `tool_use` named by the item type (`[McpToolCall]`) |
| legacy `plan_update` | `assistant` with `tool_use` `TodoWrite` (`todos` = `{content: step, status}`) |
| `Reasoning` item | ignored (hidden reasoning, FR-015) |
| `session_meta`, `turn_context`, `CommandExecution.cwd` | no event; update the parser state (session id, cwd, version, client) |

- `Event.Timestamp` is the line `timestamp`; `Event.Cwd`, `Event.SessionID` and `Event.Version` come
  from the parser state (R5). The existing normalization then gives the markers, statistics, commit
  count (`git commit` in a command), error lines (last 20 lines) and the run digest without change.
- **Rationale**: the closest Claude Code tool names give the same markers and counters, so the
  dialog text and the digest rules are shared (FR-016).

## R5. Line ids, several events per line, parser state

- **Decision**: A dialect parser is created per pass and keeps state: session id, cwd, version and
  client from `session_meta`, `turn_context` and `CommandExecution.cwd`. The engine seeds a new
  parser with the stored item values (cwd from `meta_json`), because every pass starts at the open
  segment (`open_offset`), after the `session_meta` and `turn_context` lines of that turn. A line may
  give zero, one or two events. The line id is `o<ordinal>` (or `b<byte offset>` when the line has no
  `ordinal`); a second event of the same line gets `#2`. All events of one line share the line start
  offset.
- **Rationale**: the open-segment re-read and the idle re-read (`rereadSegment`) must build the same
  text from the same bytes; a seeded state makes the result independent of where the pass starts.
  The ids are stable because the file is append-only (R2).
- **Alternatives considered**: a stateless parser (rejected: Codex lines carry no cwd or session id);
  re-reading from offset 0 on every pass (rejected: cost on long sessions, specs/004 R4).

## R6. Session identity, resume and archive

- **Decision**: `ExternalID` = `session_meta.payload.id`, or the uuid at the end of the file name
  when the meta line was not read. A resumed session appends to the same file (expected from the
  append-only behavior; to confirm with a `codex resume` sample). An archived session is the same
  file under another root: the existing mirror and hand-over logic (one item per session id, a gone
  primary file hands over to the copy, which is read again as a rebuild) gives FR-011 with no new
  code.
- **Rationale**: specs/004 FR-002 and R7 already solved "same session in two roots" and "file
  gone".

## R7. Discovery and watching

- **Decision**: The dialect gives the folder depth and the file rule. Codex: files named
  `rollout-*.jsonl` at depth 0 to 3 below a root (`YYYY/MM/DD`); the watcher watches folders to depth
  3 and adds a new folder (a new day) when it is created, without a restart. Claude Code keeps depth
  1 and its `exclude_projects_glob` folder rule.
- **Rationale**: FR-005 (any depth, new nested folders); the Claude Code behavior is the depth-1
  case of the same code.

## R8. Default source and missing roots

- **Decision**: On start the daemon ensures a `codex` source (name `codex`, enabled) with
  `config_json = {}`. With no `roots` key the Codex config uses the default roots
  `%CODEX_HOME%\sessions`, `%CODEX_HOME%\archived_sessions`, `%USERPROFILE%\.codex\sessions`,
  `%USERPROFILE%\.codex\archived_sessions` (Linux and macOS: `$CODEX_HOME/...`, `$HOME/.codex/...`);
  a root with an unknown variable is dropped by the existing expansion rule (specs/004 R11), and a
  missing default root raises no warning. Roots set by hand keep the `root_missing` warning.
- **Rationale**: clarification 1 (automatic and quiet), FR-002, FR-004. `{}` instead of the expanded
  list keeps future default changes possible without touching the stored row.

## R9. Codex Desktop chat folders get no project

- **Decision**: Add one rule to `store.ProjectFromCwd`, after the home check and before the
  worktree rules: a folder `<any>\Codex\<YYYY-MM-DD>\<chat>[\...]` (folder names compared without
  case, either separator) gives no project. The collector, the `backfill-projects` command and the
  MCP tools use this one function, so a Codex Desktop chat never gets a project from any path.
- **Rationale**: clarification 5, FR-013a. A collector-only rule would be undone by
  `backfill-projects`, which re-derives projects for items without one from the stored cwd.
- **FR-026 impact**: a Claude Code session started inside a Codex Desktop chat folder would also get
  no project. No existing test covers such a folder, and no project is the correct answer for it.
- **Alternatives considered**: use `runtime_workspace_roots` from `session_meta` (rejected: not in
  every line, not stored, and the backfill does not have it); a meta flag `no_project` read by the
  backfill (rejected: a second rule in two places).

## R10. Settings

- **Decision**: The Codex collector reads the same `cc.*` settings and `llm.max_card_chars` as the
  Claude Code collector. No new keys, no migration.
- **Rationale**: FR-016 says the same thresholds; one set of knobs is simpler for the user. If Codex
  needs other values later, keys `codex.*` can be added with these as defaults.

## R11. Exclusions and self-sessions

- **Decision**: `exclude_cwd` works as for Claude Code, and the LLM work folder is always excluded
  (FR-018). `exclude_projects_glob` matches the last folder name of the session working folder and
  marks the session excluded (Codex has no project folders on disk). Non-interactive sessions are
  collected like the others (clarification 3, FR-017a); there is no rule on `originator` or `source`.
- **Rationale**: same options as the Claude Code source (FR-003) with the nearest meaning.

## R12. Tool markers

- **Command text**: when `command` is `[<shell>, -Command|-c|/c, <script>]` with a known shell
  (`powershell`, `pwsh`, `bash`, `sh`, `zsh`, `cmd`), the marker uses the script; otherwise the argv
  joined with spaces. Cut to 160 characters by the existing rule.
- **Web search**: `[WebSearch: <query>]`. This needs a `Label` field on `claudecode.Block`; the
  default marker branch prints `[<name>: <label>]` only when a label is set, so no Claude Code marker
  changes.
- **File change**: `[Edit <relative path>]` for `add` and `update`; `[Delete: <relative path>]` for
  `delete`. The new file content and the diff of a `FileChange` item never go into any block, so they
  never reach the segment, the database or an LLM.
- **Script tool without an item**: a `custom_tool_call` that produced no finished item adds no
  marker in v1, because `response_item` lines are ignored (R3). Tool lookups and other script-only
  calls are therefore not shown. This is accepted; it keeps one stream.

## R13. Format warning

- **Decision**: Known types that the parser skips on purpose (`response_item`, `token_usage_record`,
  `world_state`, `turn_context`, `session_meta`, `event_msg` types `task_started`, `task_complete`,
  `token_count`, `thread_settings_applied`, and unknown `event_msg` types) are *ignored* lines. A line
  that is not JSON, has no `type`, or has an unknown top-level `type` is *unrecognized* or a parse
  error. The existing 20% rule raises the warning with the text "the Codex format may have changed".
- **Rationale**: Codex adds `event_msg` types often; counting them as unrecognized would raise false
  warnings. A new top-level type is a real format change.

## R14. Storage

- **Decision**: No migration. `sources.kind` already allows `codex`; `source_files`, `items`
  (`kind = session`), `segments`, `sync_runs` and `source_warnings` are per source. Item metadata
  keys: `cwd`, `cli_version`, `originator`, `client_source`, `gitBranch` (only when the meta line has
  it), `root`, `cwd_excluded`.

## R15. Fixtures

- **Decision**: Synthetic fixtures in `internal/collector/codex/testdata/`, written by a generator
  test with `-update` (same approach as specs/004 R19), shaped like the observed files and free of
  real names, paths, e-mail addresses and secrets: `codex_dialog`, `codex_injected` (developer and
  environment context at the start and between turns), `codex_resume` + `codex_resume_appended`,
  `codex_run_night` (1 user message, 300 commands, 3 commits, 5 errors, with a digest golden file),
  `codex_secrets` (seeded secrets in user text, command, failed output, file-change content and cwd),
  `codex_garbage_5pct`, `codex_garbage_25pct`, `codex_partial_line`, `codex_desktop_chat`,
  `codex_archive` (the same session under the archive root), `codex_unknown_items`, `codex_legacy`
  (the older event stream, R3).
- **Open item (not blocking the plan)**: ask the user for real samples of a CLI session, a
  `codex exec` run with plan updates and commits, and a `codex resume` session; compare them with
  the legacy fixture and R2 before the feature is closed.

## R16. Downstream consumers

- **Decision**: No change. The carder writes `source: <kind>` into the card input; the MCP
  `sourceLabel` keeps `codex` as is; the status output, the TUI and the panel list sources by kind.
  The `doctor` command keeps its Claude Code checks (Codex checks belong to the `init` feature #9).
- **Found later**: the Phase 8 review found two open gaps. Search results and MCP search answers carry
  a source name only for Markdown cards, also for Claude Code cards. The user decided (2026-12-02)
  to change the FR-024 wording: the source is required where a Claude Code card shows it.
  `itemScopeExpr` in `internal/store/scope.go` has no `codex` branch, so Codex items stay personal
  (it fails closed; a decision for the user). See `specs/013-more-agent-collectors/reviews/phase-8-workflow-kit-review.md`.

## Measured results

Benchmarks of T038 (`internal/collector/codex/bench_test.go`), measured on 2026-12-02 on an Intel
Core Ultra 5 125U, windows/amd64:

- Parsing 1 000 lines shaped like the real files: 3.80 ms per run (81.64 MB/s), 700 130 B and
  10 694 allocations per run.
- First sync over 1 000 generated sessions: 20.86 s (about 21 ms per session), heap growth during the
  sync 10.02 MB (about 10.5 KB per session), 1 000 new items, not partial. The heap growth is the peak
  heap in use during the sync (sampled every 5 ms) minus the heap in use before the sync starts.

SC-009 sets no numeric limit. The numbers come from one size (1 000 sessions); they do not prove
how memory grows with more sessions.
