# Research: Due Items

Feature 033. Spec: [spec.md](spec.md). Every decision below resolves an open point of the technical
context. No `NEEDS CLARIFICATION` remains.

## R1. Where the stored data comes from

- **Decision**: Read only the rows that feature 031 already writes. A markdown note is one `items`
  row with `kind = 'file'` of a source with `sources.kind = 'markdown'`. The row has `title`
  (frontmatter `title` or the file name, masked), `url` (the masked relative path), `scope`,
  `stale_at`, `occurred_at` and `meta_json` with the key `frontmatter` (the masked frontmatter map).
  The cards of the note are `cards` rows with `item_id` = the item id.
- **Rationale**: FR-012 says "do not read the file again". All fields of a due item are already
  stored and masked (feature 031 FR-029), so the feature adds no read path and no masking step.
- **Alternatives considered**: a new table with parsed due fields, filled by the collector. Rejected:
  it needs a migration and a re-read of all files when a field name changes in the config (spec edge
  case "the date field name is changed").

## R2. "Last change" of a note

- **Decision**: Use `items.occurred_at`. The markdown collector sets it to the file modification time
  only when the file bytes changed (`ApplyDocUpdate`); a time-only change goes through `touchFile`
  and does not change `occurred_at`; a move (`MoveDoc`) does not change it either.
- **Rationale**: It matches the spec assumption "a new content hash counts, a new file time does not".
  The first index of an old note gives its real age, so an old tracked note is stalled at once, which
  is correct.
- **Alternatives considered**: `items.updated_at` (rejected: it is the time of the last write, also
  for the first import of old notes); `source_files.mtime` (rejected: it changes without a text
  change).

## R3. Date values in the frontmatter

- **Decision**: The collector keeps YAML timestamps as text (`nodeValue`: `!!timestamp` → the source
  text). A valid due date is a string whose first 10 characters parse as `YYYY-MM-DD`
  (`time.DateOnly`), followed by nothing, by `T…` or by a space and more text. Only the calendar date
  counts; a time and a zone are ignored. A number, a boolean, a list, a map, an empty string or any
  other text is a bad date.
- **Rationale**: It is exact and cheap, and it covers `2026-11-30`, `"2026-11-30"`,
  `2026-11-30T10:00:00Z` and `2026-11-30 10:00`. The spec assumption limits valid forms to ISO.
- **Alternatives considered**: full RFC 3339 parse with zone conversion. Rejected: a date written in
  another zone would move by one day, and the user wrote the calendar day.

## R4. "Today" and the clock

- **Decision**: Today is the calendar date of `now()` in the local time zone (`time.Local`) of the
  process that builds the list (the MCP process, the CLI or the daemon for `status`). The day count
  between two dates uses calendar dates, not 24-hour periods, so a daylight saving change does not
  shift a count.
- **Rationale**: Spec edge case "today is the local calendar day". The MCP server already has a clock
  option (`WithClock`); tests inject a fixed time and a fixed zone.

## R5. Where the selection logic lives

- **Decision**: A pure function in `internal/mcpserver/due.go`:
  `SelectDue(notes []store.DueNote, set DueSettings, q DueQuery, today civil date) DueAnswer`.
  `Server.Due(ctx, DueArgs)` opens the store, reads the notes and calls it; the `list_due` tool and the
  `memortex due` command both call `Server.Due` (FR-024). The `status` overdue count calls the same
  `SelectDue` with the scope `all` and the window 0, and counts the overdue items.
- **Rationale**: It is the same pattern as `Recent`, `Decisions` and `Card` (feature 022: one shared
  call for the tool and the CLI). It needs no new component in `.go-arch-lint.yml`: `mcpserver` may
  depend on `store`, and `app` may depend on everything. A new component would need a human approval
  (AGENTS.md).
- **Alternatives considered**: a new package `internal/due`. Rejected for now: no second user outside
  `mcpserver` and `app`, and constitution VIII says no abstraction without a second use. Logic in
  `store` SQL. Rejected: the field names are config values, the date rules are not SQL-friendly, and
  table tests of a pure Go function are simpler (constitution VI).

## R6. The store query

- **Decision**: A new read method `Store.DueNotes(ctx, scope string)` in `internal/store/due.go`. It
  returns, for each active (`stale_at IS NULL`) file item of an enabled markdown source that has a
  `frontmatter` object: item id, title, url, source name, scope, `occurred_at`, the frontmatter JSON
  text and the id of the first card (`MIN(cards.id)` of the item, or 0 when the note has no card yet).
  The scope filter is in SQL (`'all'` gives no filter). The frontmatter JSON is decoded in Go.
- **Rationale**: One query, no per-row round trip. 10,000 small JSON objects decode in well under
  100 ms, so SC-003 (1 s) has a wide margin. The scope filter in SQL means a `team` request never
  loads a personal row into memory.
- **Alternatives considered**: `json_extract` for each configured field in SQL. Rejected: the field
  names come from the config and would need a safe JSON path builder; the gain is small.

## R7. Tracked notes, stalled and closed rules

- **Decision**: A note is tracked when its frontmatter has a non-empty value for the date field, the
  owner field or the next action field. A tracked note is stalled when the stall limit is above 0 and
  `today − date(occurred_at) > stall_days`. A note whose status field is a string equal (case-folded,
  trimmed) to one of the closed values is left out before all other rules.
- **Rationale**: Spec FR-006 and FR-007. Without the "tracked" rule every old note would be stalled.

## R8. Order, limit and counts

- **Decision**: Two groups. Group 1: notes with a valid due date inside the window (overdue, due
  today, upcoming), ordered by due date, then by path. Group 2: stalled notes without a due date in
  the window (no date, a bad date, or a date after the window), ordered by `occurred_at`, then by path.
  The answer takes the first `limit` items of group 1 + group 2 and has `total` and the counts
  `overdue`, `due_today`, `upcoming`, `stalled` and `bad_dates` over all matching notes, before the
  limit.
- **Rationale**: FR-010 and FR-016. A note in group 1 that is also stalled has both marks and is not
  repeated in group 2 (FR-008).

## R9. Configuration

- **Decision**: A new optional table `[due]` in `config.toml`, parsed in `internal/config/due.go` like
  `[markdown]`: `date_field`, `owner_field`, `next_action_field`, `status_field` (non-empty strings),
  `closed_statuses` (a list of strings), `days` (0..365, default 7), `stall_days` (0..3650, default
  14). A bad value is a config error with the file, the line and the column, like
  `markdown.max_segment_chars`. The keys go to `config.toml` template comments. A change needs a
  daemon restart; a new MCP process reads the config when it starts.
- **Rationale**: FR-002, FR-003, FR-006, FR-007; same error style as the rest of the config.
- **Alternatives considered**: settings rows in the database (like `search.stale_pct`). Rejected: the
  spec says "the field name is in the config", and the MCP process already gets the config.

## R10. `status` line

- **Decision**: `apiproto.Status` gets `Due *DueStatus` (`json:"due,omitempty"`) with `overdue`. The
  status builder in `internal/app/status.go` fills it only when at least one markdown source is
  enabled. The text output prints one line `due: N overdue` after the markdown block. Without an
  enabled markdown source the field is nil and the text has no new line (SC-005, intent SC-9).
- **Rationale**: FR-023. The builder already has the store and the source list (`markdownStatus`).

## R11. MCP answer format

- **Decision**: The tool returns the structured answer (`DueAnswer`, JSON) and one text block. The
  text has one line per item, for example
  `OVERDUE 3d | 2026-11-25 | Contract renewal | owner: anna | next: send the draft | contracts/acme.md (notes, team) | card 412`,
  and a last line with the counts. An empty list gives `Nothing is due in the next 7 days.` with the
  counts line. No note text is in the answer (FR-019).
- **Rationale**: FR-053 compact answers; same shape as the `recent` text. The card id lets the agent
  call `get_card`.

## R12. Input checks

- **Decision**: `days` 0..365 (default from the config), `limit` 1..100 (default 20), `scope` one of
  `personal`, `team`, `all` (default `all`), `owner` 1..200 characters after trimming. A bad value is a
  user error with the allowed range, the same `userError` path as `recent` (FR-017). The owner filter
  compares the trimmed, case-folded input with the stored (masked) owner value; a list owner value
  matches when one of its strings matches.
- **Rationale**: Spec FR-013, FR-017. `mcpserver` cannot import `redact` (`.go-arch-lint.yml`), so the
  input is not masked; it only filters and is never stored or logged.

## R13. No-daemon behavior of the CLI

- **Decision**: `memortex due` opens the store read-only through `openMemoryServer`, like `recent`. It
  works when the daemon is stopped; when the database file is missing it prints
  `store not found: <path>`, the same text as the other read commands (FR-026).
- **Rationale**: Same pattern as feature 022 (FR-024 of that feature); readers never write
  (constitution IV).

## R14. Documentation and PRD

- **Decision**: A new user guide `docs/due-items.md` (settings, frontmatter example, the tool, the
  command, the status line), a link from `docs/features.md` and `docs/markdown-source.md`. The PRD gets
  FR-10 (`due`, the status line), FR-50 (twelve tools with `list_due`) and a changelog line.
- **Rationale**: The project keeps a user guide per feature and the PRD names every tool.
