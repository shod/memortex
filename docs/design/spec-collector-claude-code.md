# Specification: Claude Code session collector

**Project:** Second Brain (daemon `memortex`, Go)
**Component:** `internal/collector/claudecode`
**Status:** v1, draft for implementation by an AI agent
**Related documents:** `schema.sql` (v2), `search.sql`, `card-prompt.md`, `card.schema.json`

> **Status: implemented by feature 004 (`specs/004-claude-code-collector/`). Differences from this specification:**
>
> - The fixtures are in `internal/collector/claudecode/testdata/`, not next to the spec.
> - There is no common `Collector` interface for all collectors yet (research R20). There is only the package `claudecode`;
>   the interface will appear when the second collector comes.
> - The last session segment, which is still growing, is stored with the status `open`. The file has the field `open_offset`:
>   the start of the open segment. The file is read again from it on each pass (R4, migration 0002).
> - Warnings are in the table `source_warnings`: one row per kind (`format`, `retention`,
>   `root_missing`, `watch_failed`) (R8, migration 0002). A warning is saved in the database, written to the log
>   once and shown in `status`.
> - The parts of the run digest are masked (`pkg/redact`) before the join and before the cut. This way the rules that
>   work only at the start of a line or on a whole token do not miss (R17).
> - The exclusion by `cwd` is decided on the raw `cwd`, because masking changes a long random folder
>   name. The decision is sticky: the key `cwd_excluded` in the `meta_json` of the item, and once `true` it is not reset.
> - One session can lie in two roots. The file with the smaller `id` in `source_files` feeds the item, and the copy
>   (mirror) adds no segments. When the main file gets the state `gone`, the copy takes over the item.
> - The timer test R4 (an open segment is re-read faster than 300 ms) runs only through
>   `mise run test:perf` (variable `MEMORTEX_PERF`). In `mise run check` and in CI it is skipped.
> - `sync_runs` stores `segments_new`, `segments_skipped`, `lines_total` and `parse_errors`.
>   The number of unrecognized lines is not stored yet: it is used only in the `format` check
>   inside one pass. This is an open decision.

---

## 1. Goal

> **Note: Codex.** The same engine also reads Codex sessions. The package `internal/collector/claudecode`
> has a dialect seam (the `Dialect` interface), and `internal/collector/codex` is the second dialect.
> This specification describes the Claude Code dialect only. For Codex see
> [feature 013](../../specs/013-more-agent-collectors/spec.md).

Turn the local Claude Code transcripts into segments that are good for cards, so that:

- history is not lost, even when Claude Code deletes old files;
- only the essence goes to the LLM (messages, decisions, errors), not the noise (tool output, routine steps);
- long autonomous agent runs (generation by a specification, night work) give **one summary card plus the significant events**, not a wall of steps;
- repeated processing does not spend money: only the new tail of a file is read, and unchanged text does not go to the LLM.

**Out of scope for v1:** Codex, Cursor and other agents (separate collectors with the same interface); the work project and Cloud PC (`namespace=work`); reading subagent files; Spec Kit sources (`spec.md`, `plan.md`, `tasks.md`) and git commits as independent sources (v2).

---

## 2. Preconditions

1. In `%USERPROFILE%\.claude\settings.json` the value `"cleanupPeriodDays": 3650` is set. By default Claude Code deletes sessions older than 30 days at start. At the first start the daemon **checks** this value: if it is missing or less than 365, there is a warning in the tray and in `/status`. The daemon **does not change** the settings file itself.
2. The JSONL format is **internal and not documented**, and it can change between Claude Code versions. The parser must be tolerant (section 5.4).

---

## 3. Source configuration

A row in `sources` with `kind='claude_code'`; `config_json`:

```json
{
  "roots": [
    "%USERPROFILE%\\.claude\\projects",
    "\\\\wsl$\\Ubuntu\\home\\alex\\.claude\\projects"
  ],
  "exclude_cwd": [
    "%LOCALAPPDATA%\\SecondBrain\\llm-workdir"
  ],
  "exclude_projects_glob": []
}
```

- `roots` — one or more `projects` folders (Windows and, optionally, WSL). A missing root is not an error, but a warning.
- `exclude_cwd` — working folders whose sessions are not indexed. It **must** include the folder from which the daemon itself runs `claude -p`, otherwise the daemon starts to index its own cards.
- The thresholds are in the table `settings` (`cc.*`, `budget.*`).

---

## 4. File discovery

### 4.1. Structure on disk

```text
projects/
  <encoded path of the working folder>/      for example C--Projects-scribe
    <session-uuid>.jsonl                     ← main session (we read it)
    <session-uuid>/
      subagents/agent-<id>.jsonl             ← subagents (v1: we do NOT read them)
      tool-results/...                        ← big tool outputs (we do NOT read them)
    sessions-index.json                      ← may be missing, do not rely on it
```

- A session is **only** a `*.jsonl` file directly in the project folder. Everything in the `<uuid>/` subfolders is skipped.
- The project is defined **by the field `cwd` inside the lines**, not by the folder name: the path encoding is not reversible.

### 4.2. Change tracking

- `fsnotify` on each root and on each project folder (fsnotify is not recursive — new project folders are added to the watch on the `Create` event).
- Write/Create events → the file is marked "dirty", processing with a 5 second debounce.
- A safety full walk on the timer `sources.sync_interval_s` (900 s): compare `size`/`mtime` with `source_files`. This covers missed events (computer sleep, WSL paths where fsnotify is not reliable).
- The file is gone → `source_files.state='gone'`. Items, segments and cards are **not deleted**.

---

## 5. Incremental reading

### 5.1. Algorithm for one file

```text
st = source_files[path] (or a new row with byte_offset=0)
if size < st.byte_offset:            # the file was overwritten or truncated
    st.byte_offset = 0; mark the item for a segment rebuild (5.3)
open; seek(st.byte_offset)
read in blocks; parse ONLY complete lines (up to the last '\n')
an incomplete last line → do not touch, read it to the end next time
for each line: parse → normalize (section 6) → add to the buffer of the current session
st.byte_offset = the position right after the last '\n'
st.last_line_uuid, st.last_line_at, size, mtime = ...
```

The whole update of one file is in one SQLite transaction (`source_files` + `items` + new `segments`).

### 5.2. The `items` record

One session = one `items` row:

| Field | Source |
|---|---|
| `external_id` | `sessionId` (or the file name without `.jsonl`) |
| `kind` | `session` |
| `project_id` | `cwd` of the first line → `projects.local_path` (case-insensitive compare, normalized slashes; prefix match, the longest wins) |
| `title` | the first real user message, cut to 120 characters |
| `url` | absolute path to the `.jsonl` |
| `meta_json` | `{"cwd","gitBranch","cli_version","root"}` |
| `started_at` / `occurred_at` | `timestamp` of the first / last line |

Unknown `cwd` → `project_id = NULL`; the model can suggest a project through `project_hint`.

### 5.3. Rebuild

If the file is truncated or the normalization logic changed (a new daemon version): the segments of the item with the status `pending` are deleted and built again. Segments with the status `carded` are **not touched** — their `content_hash` protects from paying again.

### 5.4. Format tolerance

- A line does not parse as JSON → the counter `parse_errors` in `sync_runs`, the line is skipped.
- Unknown `type` → skip without an error.
- A needed field is missing → a default value; a crash is not allowed.
- If the share of unrecognized lines in a run is > 20% — the warning "the Claude Code format may have changed" in the tray.

---

## 6. Line normalization

Lines with `type` = `user` | `assistant` are used; their `message.content` is a string or an array of blocks.

| What | How it goes into the segment text |
|---|---|
| user message (`type=user`, text block, not `isMeta`) | `USER: <text>` — in full; **starts a new segment** (section 7) |
| `tool_result` in a line with `type=user` | not a user message. An error (`is_error: true` or text with `Error`/`Traceback`/`panic:`/`FAIL`) → `TOOL ERROR: <last 20 lines>`; otherwise drop |
| assistant text | `ASSISTANT: <text>` — in full |
| `thinking` | drop |
| `tool_use` | in one line: `[Edit internal/bot/webhook.go]`, `[Write …]`, `[Read …]`, `[Bash: <command, up to 160 chars>]`, `[Task: <subagent description>]`, `[TodoWrite: 3/7 done]`, other — `[<name>]` |
| `isMeta`, `isSidechain=true`, slash command output (`<command-name>`, `<local-command-stdout>`), file snapshots, `system` | drop. Keep the slash command name as `[/command]` |
| summary after `/compact` (if present) | `SUMMARY: <text>` — a valuable ready retelling, keep in full |

At the same time the segment statistics are collected (`stats_json`): `tool_calls`, `files_changed` (unique Edit/Write paths), `errors`, `commits` (Bash with `git commit`), `todo_first`, `todo_last`, `duration_min`.

Secret masking (section 9) is applied to the finished segment text **before** the write to the database.

---

## 7. Segmentation

### 7.1. Boundaries

- A **segment** = a user message + everything up to the next user message.
- A segment is **closed** when the next user message started **or** the session has no new lines for `cc.idle_minutes` (30 minutes). The open (last) segment is not put in the queue until it is closed.
- When a session continues (`--resume`), the new lines are appended to the same file → new segments with the next `seq` are created; the already processed ones do not change.

### 7.2. Segment type

```text
run,    if tool_calls ≥ cc.run_min_tool_calls (40)
           OR duration ≥ cc.run_min_minutes (30) with tool_calls ≥ 10
dialog, otherwise
```

### 7.3. Compression of a `run` segment

Instead of the full step feed, `segments.text` holds a digest built **deterministically, without an LLM**:

```text
TASK: <the user message that started the run (in full)>
PLAN AT START: <the first TodoWrite, as a list>
PLAN AT END:   <the last TodoWrite, with statuses>
COMMITS:       <git commit messages in order>
FILES CHANGED (34): internal/bot/… (12), internal/queue/… (5), … (top 10 folders)
ERRORS (5):
  - <first line of the error> — attempts before the fix: 3 — <short tail of the error>
  - …
AGENT NOTES:   <assistant texts longer than 200 characters or with the words
                "решил", "вместо", "не получилось", "отклон", "decided", "instead", "blocked",
                at most 15 items, 400 characters each>
FINAL MESSAGE: <the last assistant text in the segment (in full)>
STATS: tool_calls=120 duration=3h40m commits=3
```

> Data note: the Russian words in `AGENT NOTES` are real keywords that the collector searches for in the user's text. Their meaning: "решил" = "decided", "вместо" = "instead", "не получилось" = "did not work", "отклон" = stem of "rejected / deviated". Keep them as they are.

"Attempts before the fix" is the number of consecutive errors with the same first line until the first successful result of the same tool.

### 7.4. Batches for the LLM

The segments of one item with the status `pending` are packed in order into batches:

- the sum of `text_chars` ≤ `llm.max_card_chars` (12 000);
- a `run` segment always goes in a **separate batch**;
- a `dialog` segment longer than the limit is cut at the line borders `USER:`/`ASSISTANT:` into parts; the parts go in different batches one after another;
- the batch gets a `batch_id`; the header for the model has `mode` (`run` if the batch has a run, otherwise `dialog`), the number of segments and `previous_card` (title + summary of the last card of this item).

### 7.5. Filter "not worth an LLM"

Before the LLM these are marked `status='skipped'` with `skip_reason`:

- the whole session has fewer than `cc.min_user_turns` (2) user messages **and** less than `cc.min_chars` (500) characters of text — `too_short`;
- `cwd` is in `exclude_cwd` — `excluded`;
- the segment has only slash commands without text — `commands_only`.

The model can also return `skip=true` (for example, a continuation of a topic without new facts) — this is a normal result.

---

## 8. Processing order and budget

- The queue is `segments` with `status='pending'` and `next_attempt_at <= now`.
- Order: **new first** (`ended_at DESC`), so that fresh work is in search at once.
- Daily limits: `budget.daily_cards` (300) and `budget.daily_usd` ($1.00). When a limit is reached — a pause until midnight, and the tray status "today's budget is used up".
- **First start (backfill)**: walks all existing files, creates `items` and `segments`, but goes to the LLM only within the same daily limits; the backfill progress is in the tray ("340 of 1 200 sessions indexed").
- LLM errors → backoff per `card-prompt.md` (15 min → 1 h → 6 h), after 4 attempts — `failed`, visible in the "Queue" panel.

---

## 9. Secret masking

Applied to the segment text before the write. Replaced with `[REDACTED:<type>]`, the counter is in `segments.redactions`.

| Type | Pattern (simplified) |
|---|---|
| `anthropic_key` | `sk-ant-[A-Za-z0-9_\-]{20,}` |
| `openai_key` | `sk-(proj-)?[A-Za-z0-9_\-]{20,}` |
| `github_token` | `gh[pousr]_[A-Za-z0-9]{30,}`, `github_pat_[A-Za-z0-9_]{40,}` |
| `gitlab_token` | `glpat-[A-Za-z0-9_\-]{20,}` |
| `aws_key` | `AKIA[0-9A-Z]{16}` |
| `telegram_token` | `\d{8,10}:[A-Za-z0-9_\-]{35}` |
| `jwt` | `eyJ[\w-]+\.eyJ[\w-]+\.[\w-]+` |
| `private_key` | the block `-----BEGIN … PRIVATE KEY----- … -----END … PRIVATE KEY-----` |
| `env_secret` | lines `KEY=value` where the name contains `SECRET`, `TOKEN`, `PASSWORD`, `PASS`, `API_KEY`, `PRIVATE` |
| `db_url` | the password in `scheme://user:password@host` → `scheme://user:[REDACTED:password]@host` |
| `high_entropy` | a string without spaces ≥ 32 characters with Shannon entropy > 4.0 bits/character, not a path and not a commit hash in a `git` context |

The rules are kept in code and covered by tests; the list is extensible.

---

## 10. Interface in code

```go
// Common for all collectors
type Collector interface {
    Kind() string                                   // "claude_code"
    Discover(ctx context.Context) ([]string, error) // all candidate files
    Process(ctx context.Context, path string) (Result, error) // read the tail, update items/segments
}

type Result struct {
    ItemsNew, ItemsUpdated, SegmentsNew, SegmentsSkipped int
    ParseErrors int
}
```

Packages:

```text
internal/collector/claudecode/
    discover.go      // walk of the roots, *.jsonl filter, exclusions
    reader.go        // incremental reading by byte_offset
    parse.go         // JSONL → []Event (tolerant parsing)
    normalize.go     // Event → text lines + statistics
    segment.go       // boundaries, dialog/run, run compression, close by silence
    collector.go     // Collector implementation, transactions
pkg/redact/     // secret masking
internal/queue/      // packing into batches, budget, backoff
```

---

## 11. Observability

- Each run → a `sync_runs` row (`items_seen`, `items_new`, `items_updated`, `cards_created`, `cost_usd`, errors).
- Events in SSE `/events`: `sync.started`, `sync.finished`, `segment.queued`, `card.created`, `budget.exhausted`, `format.warning`, `retention.warning`.
- A log in the file `%LOCALAPPDATA%\SecondBrain\logs\daemon.log` with rotation; secrets are not written to the log (only after masking).

---

## 12. Acceptance criteria

1. A new message in an active session reaches `segments` no later than 10 seconds after the write to the file; it reaches the LLM after 30 minutes of silence or the next user message.
2. A repeated daemon start without changes in the files creates no new segment and no LLM call.
3. A session continued through `--resume` gives only new segments; the old cards are not created again.
4. Deleting a `.jsonl` (a simulation of `cleanupPeriodDays`) does not delete data from the database; `source_files.state='gone'`.
5. An incomplete last line (a write in progress) causes no error and is read to the end next time.
6. A night run with 300 tool calls gives a `run` segment of at most 12 000 characters and in the end 1 `run` card + at most 3 event cards.
7. The `claude -p` sessions of the daemon itself (from `exclude_cwd`) are not indexed.
8. The test secrets of all types from section 9 do not appear in `segments.text` and `cards`.
9. A file with 5% garbage lines is processed without an error; with 25% — it is processed and gives `format.warning`.
10. When `cleanupPeriodDays ≥ 365` is missing in the Claude Code settings, the tray shows a warning.

---

## 13. Test data

In `testdata/claudecode/` (synthetic, without real secrets):

- `dialog_short.jsonl` — 1 message, a greeting ("привет" = "hello") → `skipped/too_short`;
- `dialog_bugfix.jsonl` — 4 messages, an error and a fix → 1–2 dialog segments;
- `run_night.jsonl` — 1 message "implement tasks.md" (the fixture text is Russian: "реализуй tasks.md"), 300 calls, 3 commits, 5 errors → 1 run segment;
- `resume.jsonl` + `resume_appended.jsonl` — a check of reading to the end;
- `partial_line.jsonl` — a file that breaks in the middle of a line;
- `garbage_5pct.jsonl`, `garbage_25pct.jsonl`;
- `secrets.jsonl` — one secret of each type.
