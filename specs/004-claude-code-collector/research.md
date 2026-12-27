# Research: Claude Code Session Collector

**Feature**: `004-claude-code-collector` | **Date**: 2026-11-05 | **Spec**: [spec.md](spec.md)

Every decision below closes an open point of the Technical Context in [plan.md](plan.md). The design
source is `docs/design/spec-collector-claude-code.md` (below: "design").

## R1. Change detection: fsnotify plus the timer scan

- **Decision**: Use `github.com/fsnotify/fsnotify` v1.10.x to watch each root folder and each project
  folder (not recursive). A `Create` event of a new project folder adds the folder to the watch. Events
  for `*.jsonl` files directly in a project folder go to a dirty set. After 5 seconds without a new
  event for a path, the watcher asks the scheduler for a run with the new trigger `watcher`. The
  timer run of the scheduler (every `sync_interval_s`, 900 s) does a full scan by size and mtime.
- **Rationale**: FR-003 needs 10 seconds. Polling ~1 000 files every 5 seconds costs more CPU than
  NFR-03 allows in idle time. fsnotify uses `ReadDirectoryChangesW` on Windows and inotify on Linux, is
  pure Go (`CGO_ENABLED=0`), BSD-3-Clause, and is the standard Go file-watch library with active
  maintenance. The timer scan covers lost events (sleep, `\\wsl$` paths, buffer overflow).
- **Alternatives considered**: Polling only (simple, but slow or costly). `ReadDirectoryChangesW`
  through `golang.org/x/sys/windows` directly (no new module, but Windows-only code and a Linux twin
  for CI; fsnotify already does both). Watch on `\\wsl$` only through polling (kept as the timer
  fallback; no special code).
- **Watch failure**: when a watch cannot be added (for example a `\\wsl$` path), the collector logs one
  warning per root and relies on the timer scan for that root.

## R2. How the watcher reaches the scheduler

- **Decision**: The scheduler gets a new trigger value `watcher` and a method
  `TriggerWith(sourceID int64, trig Trigger)`. `Trigger(id)` stays and calls it with `manual`. The
  collector watcher runs in its own goroutine that the app starts and stops with the daemon context.
  Each second it checks the dirty set; for paths that are quiet for 5 seconds it calls
  `TriggerWith(id, watcher)`. When the source is busy, the scheduler drops the request; the paths stay
  in the dirty set and the next check sends the request again.
- **Rationale**: One path for timer, watcher and manual runs (FR-028); `sync_runs.trigger` already
  allows `watcher`. The dirty set lives in the collector, so a dropped request loses nothing.
- **Alternatives considered**: The collector writes the database outside the scheduler (breaks the
  "one run at a time per source" rule of feature 002). A blocking queue in the scheduler (more scheduler
  change, no gain).

## R3. Run kinds: what each trigger does

- **Decision**:
  - `timer` and `manual`: discover all files, compare size and mtime with `source_files`, process the
    changed ones, mark the missing ones `gone`, close idle segments, check retention.
  - `watcher`: process only the paths from the dirty set, then close idle segments.
  - Idle close: the watcher goroutine also sends a `watcher` request every 60 seconds while the
    source has segments with status `open`. So a quiet session is queued at most ~61 seconds after
    the 30-minute limit (SC-002: 31 minutes).
- **Rationale**: The timer interval (15 minutes) is too long for SC-002. A one-minute check is a
  cheap database query and needs no file reading.

## R4. The open segment: store it, and rebuild it from its start offset

- **Decision**: The last segment of a session is stored with the new status `open` as soon as its
  first line is read, so new text is in the database within seconds (SC-001). New migration column
  `source_files.open_offset` holds the byte position of the first line of the open segment. Each
  process of a file reads from `open_offset` (not from `byte_offset`), rebuilds the open segment from
  its lines, and appends new closed segments. When a segment closes, `open_offset` moves to the start
  of the next segment.
- **Rationale**: One code path builds a segment from lines; the same path serves the first read, the
  tail read, the truncate rebuild (FR-008) and a normalization change. The state of a segment builder
  does not have to be stored. Bytes before `open_offset` are never read again.
- **Cost check**: An open run segment can be many MB (tool results are inside the lines). Go decodes
  JSON at more than 100 MB/s, so a 20 MB open segment costs about 0.2 s per debounced change, only while
  the agent writes. A benchmark in the tasks keeps this under 300 ms for a 20 MB segment; if it fails,
  the fallback is a stored builder state (new column), recorded as a follow-up, not built now.
- **Alternatives considered**: Store a serialized builder state per open segment (O(new bytes), but
  a second code path and a state format to version). Store the open segment only in memory (SC-001
  fails after a restart, and the status shows nothing).

## R5. Status values and the queue

- **Decision**: Add `open` to the allowed segment statuses in the store (no `CHECK` constraint exists
  in SQL; the allowed list lives in Go). `open` is never selected by the queue: the queue reads only
  `pending` (feature 005). On close the status becomes `pending` or `skipped`.
- **Rationale**: FR-015. The existing `v_status` view counts only `pending` and `failed`, so the open
  segment does not show as queue work.

## R6. Atomic update of one file

- **Decision**: New store method `ApplyFileUpdate(ctx, FileUpdate)` writes in one transaction: the
  session item (insert or update by `(source_id, external_id)`), the deletion of `open` and `pending`
  segments that are rebuilt, the insert of new segments, and the `source_files` row. The collector
  builds the whole `FileUpdate` in memory first; the transaction has no file I/O.
- **Rationale**: FR-007 and the edge case "daemon stops during processing". The store keeps its
  single write connection; the transaction is short.
- **Alternatives considered**: Many small store calls (not atomic).

## R7. Sequence numbers and rebuilds

- **Decision**: A segment keeps its `seq`. A rebuild deletes the `open` and `pending` segments of the
  item from the first rebuilt one and inserts new ones from that `seq` on. Segments with any other
  status (`processing`, `carded`, `skipped`, `failed`) are never deleted or changed. When the file is
  shorter than `byte_offset` (truncate), `open_offset` and `byte_offset` go to 0, every line is read
  again, and a new segment whose `from_uuid` equals a kept segment is not inserted again.
- **Rationale**: FR-008, FR-018, SC-004. `content_hash` stays as a second guard for feature 005.

## R8. Database additions (migration 0002)

- **Decision**: One forward-only migration `0002_collector.sql`:
  - `source_files.open_offset INTEGER NOT NULL DEFAULT 0`;
  - `sync_runs`: `segments_new`, `segments_skipped`, `lines_total`, `parse_errors` (all
    `INTEGER NOT NULL DEFAULT 0`);
  - new table `source_warnings (source_id, kind, message, raised_at)` with `UNIQUE (source_id, kind)`;
    a warning is upserted when raised and deleted when its condition is gone.
- **Rationale**: FR-022, FR-023, FR-026 need the counts and the warnings in the database, because the
  `status` command is a separate read-only process. Design §5.4 already names `parse_errors` in
  `sync_runs`.
- **Alternatives considered**: Warnings only in the log (status cannot show them). Warnings in the
  `settings` table (mixes user settings and runtime state).

## R9. Backfill progress

- **Decision**: Discovery inserts a `source_files` row for each new file with `mtime` NULL. After the
  first process, `mtime` is set. The status shows, per Claude Code source, `processed = count of rows
  with mtime set` of `total = count of rows not gone`, while `processed < total`.
- **Rationale**: FR-027 with no new column. Any reader can compute it.

## R10. Default source row

- **Decision**: At daemon start (after migrations), the app makes sure that one source of kind
  `claude_code` exists. If none exists, it creates `claude-code` with `config_json`
  `{"roots":["%USERPROFILE%\\.claude\\projects"],"exclude_cwd":[],"exclude_projects_glob":[]}` and
  `enabled = true`. An existing row is never changed. On Linux the default root is
  `$HOME/.claude/projects`.
- **Rationale**: US-3 ("I do nothing by hand"). No UI to add sources exists before feature 009.
- **Self-exclusion**: The collector always adds `<DataDir>\llm-workdir` to `exclude_cwd` at run time,
  even when the row does not list it (FR-020). The path comes from a new helper
  `config.LLMWorkDir(dataDir)`; feature 005 runs `claude -p` in that folder.

## R11. Environment variables in roots

- **Decision**: Expand `%NAME%` (Windows style) and `$NAME`/`${NAME}` in `roots` and `exclude_cwd`
  at the start of each run, with an injected lookup function for tests. An unknown variable leaves the
  root unresolved: the root is reported as missing (FR-025).

## R12. Project match

- **Decision**: Normalize both paths: `/` to `\` on Windows paths, remove a trailing separator,
  lower-case. A project matches when its normalized `local_path` equals the cwd or is a prefix that
  ends at a separator. The longest match wins. Projects are loaded once per run.
- **Rationale**: Design §5.2. The prefix must end at a separator, so `C:\Projects\scribe2` does not
  match `C:\Projects\scribe`.
- Superseded for items by specs/015-auto-projects/research.md R2

## R13. Line reading

- **Decision**: `bufio.Reader` with `ReadSlice` and growth up to a 32 MB line limit. A longer line is
  skipped and counted as a parse error; the read position still moves past it. A trailing `\r` is
  removed (CRLF). An incomplete last line (no `\n`) stops the read; the position stays before it.
- **Rationale**: FR-006, edge cases "very large line" and CRLF. Memory per file is bounded.

## R14. Parse model

- **Decision**: Decode each line into a small struct with only the fields the collector uses:
  `type`, `uuid`, `sessionId`, `timestamp`, `cwd`, `gitBranch`, `version`, `isMeta`, `isSidechain`,
  `isCompactSummary`, `message.role`, `message.content` (string or array of blocks with `type`, `text`,
  `name`, `input`, `content`, `is_error`, `tool_use_id`). Unknown fields are ignored. Types are in
  three groups:
  - **used**: `user`, `assistant`;
  - **known, ignored**: `system`, `summary`, `file-history-snapshot`, `queue-operation`,
    `progress`, `attachment` (the list lives in one Go variable and grows when Claude Code adds
    types). Claude Code 2.1 added service lines that the list now holds too: `api-request`,
    `api-request-blob`, `api-request-shape`, `cost-state`, `ai-title`, `last-prompt`, `mode`,
    `permission-mode`, `atis-latch`, `session-owner`, `tools-used`, `file-history-delta`,
    `pr-link`;
  - **unknown**: any other value or a missing `type` — skipped and counted as "unrecognized".
  A line that is not JSON, or a `user`/`assistant` line whose `message` cannot be decoded, is a parse
  error. The format warning uses `(parse errors + unrecognized) / lines > 20%` with at least 20 lines
  in the run. Known, ignored types never count.
- **Rationale**: FR-022, FR-023, constitution IX. Real transcripts hold many non-dialog lines; counting
  them would raise false warnings. The minimum of 20 lines stops a warning on a file with 1 bad line
  out of 3.

## R21. Normalization version

- **Decision**: The package has a constant `normVersion` (start: 1). The collector stores it in
  `sources.cursor` as `{"norm_version":1}`. When a `SyncFull` finds a different or missing value on a
  source that already has tracked files, it sets `byte_offset` and `open_offset` of every file to 0
  and rebuilds through the truncate path (R7): only `open` and `pending` segments change; kept
  segments are matched by `from_uuid`. Then it writes the new value.
- **Rationale**: Spec edge case "a changed normalization rule in a new daemon version" and design
  §5.3. `sources.cursor` already exists for per-source sync state.

## R15. Normalization details

- **Decision**: Follow design §6 exactly. Extra rules where the design is short:
  - A user line is a "real user message" when it has a text block or string content that is not
    `isMeta`, not slash-command output, and not only a `tool_result`.
  - Slash command: content with `<command-name>/x</command-name>` gives the line `[/x]`.
  - Error detection in tool results: `is_error: true`, or text with `Error`, `Traceback`, `panic:` or
    `FAIL` at the start of a line.
  - Tool markers: `Edit`/`Write`/`MultiEdit`/`NotebookEdit` → `[Edit <path>]` (path from
    `input.file_path`, made relative to cwd when it is inside); `Read` → `[Read <path>]`; `Bash` →
    `[Bash: <command up to 160 chars>]`; `Task`/`Agent` → `[Task: <description>]`; `TodoWrite` →
    `[TodoWrite: <done>/<total> done]`; other → `[<name>]`.
  - `/compact` summary: lines with `isCompactSummary: true` → `SUMMARY: <text>`.
- **Rationale**: Fixed and testable rules (FR-011, FR-012).

## R16. Run digest

- **Decision**: Build the digest of design §7.3 from the collected statistics in a fixed order. Size
  control: `AGENT NOTES` max 15 × 400 chars; error list max 10 entries (first line up to 200 chars,
  tail up to 3 lines); `FILES CHANGED` top 10 folders; `COMMITS` max 20 messages of up to 200 chars;
  `PLAN` lists max 30 items of up to 120 chars. If the result is still longer than
  `llm.max_card_chars` (12 000), cut `TASK` and `FINAL MESSAGE` to 3 000 chars each, then cut the notes
  from the end. "Attempts until fix" = number of consecutive failed results of the same tool with
  the same first error line before the first success of that tool.
- **Rationale**: FR-017 and SC-005 need a hard upper bound, not a typical size.

## R17. Redaction point

- **Decision**: The collector calls `redact.Default().Redact` on the final segment text, on the item
  title and on each string value of `meta_json` before `ApplyFileUpdate`. `segments.redactions` gets
  `Result.Total`; `content_hash` = hex SHA-256 of the redacted text. Logs carry only counts, ids and
  file paths.
- **Rationale**: FR-021, constitution II. Redaction after normalization keeps the masked text equal to
  what is stored and hashed.

## R18. Retention check

- **Decision**: For each root that ends with `.claude\projects` (or `.claude/projects`), read
  `<root>\..\settings.json` and decode `cleanupPeriodDays`. Missing file, missing key, or a value
  < 365 raises the `retention` warning with the root in the text. The check runs at the first run
  after start and in each timer run. The file is opened read-only.
- **Rationale**: FR-024 and design §2. Each root (Windows and WSL) has its own Claude Code settings.

## R19. Fixtures

- **Decision**: Fixtures live in `internal/collector/claudecode/testdata/` (Go convention; the design
  names `testdata/claudecode/`). A generator test with the flag `-update` writes them from small Go
  builders, so `run_night.jsonl` (300 tool calls) stays reviewable as code. The `secrets` fixture is
  built in memory at test time from the synthetic secrets of feature 003, so no secret-like string is
  committed (the `betterleaks` hook stays clean).
- **Rationale**: Constitution VI; the secret scanner gate (constitution V).

## R20. Interface shape

- **Decision**: No shared `Collector` interface yet. Package `internal/collector/claudecode` exports
  a concrete `Collector` with `Discover`, `Process` and `Sync` (design §10 names) and a `Watcher`. The
  app adapts `Sync` to `scheduler.Job`. The shared interface comes with the second collector
  (feature 013).
- **Rationale**: Constitution VIII ("no abstraction without a second real use"); `.go-arch-lint.yml`
  lets `collector` depend only on `store` and `redact`, so the scheduler adapter lives in `app`.
