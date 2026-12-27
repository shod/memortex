---

description: "Task list for feature 033: due items"
---

# Tasks: Due Items

**Input**: Design documents from `/specs/033-due-items/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (the due rules, the date
parse, the config parse). Red tests come with a compiling API stub (project memory "test-first stub
pattern"): stub bodies return zero values or "not implemented", and only the fields that the red
tests use are added.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US4)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.
No new package and no new `.go-arch-lint.yml` component (research R5): the code sits in `store`,
`mcpserver` (may depend on `store` and `search` only, not on `redact` or `config`), `config`,
`apiproto` and `app`. No schema change (data-model.md). No LLM call anywhere in this feature.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: confirm the stored data that the feature reads, and add the test fixture helper.

- [x] T001 Confirm the facts of research R1–R3 in the code and write the result as a short comment block at the top of a new file `internal/store/due.go` (package `store`, no code yet besides the comment): (a) markdown notes are `items` rows with `kind = 'file'` of sources with `kind = 'markdown'`; (b) `items.occurred_at` changes only in `ApplyDocUpdate` (new file bytes), not in `touchFile` (`internal/collector/markdown/changes.go`) and not in `MoveDoc` (`internal/store/docs.go`); (c) YAML timestamps stay text (`nodeValue` in `internal/collector/markdown/frontmatter.go`); (d) the masked frontmatter is under the key `frontmatter` of `items.meta_json`. If one fact is false, stop and ask the user.
- [x] T002 [P] Add a test helper `seedDueNotes(t, s *Store, notes []dueSeed) map[string]int64` in `internal/store/due_fixture_test.go` that creates an enabled markdown source (and a second, disabled one on request), inserts file items through `ApplyDocUpdate` with a given path, title, frontmatter map (encoded as `{"frontmatter": {...}}`), `OccurredAt` and scope, optionally marks an item stale with `MarkDocsStale`, and optionally inserts one or two cards per item. It returns the item ids by path. Also seed one `kind = 'session'` item of a `claude_code` source, which must never be returned.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: the settings, the store read and the shared types that every story uses.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T003 [P] Write red table tests in `internal/config/due_test.go` for the `[due]` table (contracts/config-due.md): no table gives the defaults `date_field = "next_action_date"`, `owner_field = "owner"`, `next_action_field = "next_action"`, `status_field = "status"`, `closed_statuses = ["done", "closed", "cancelled"]`, `days = 7`, `stall_days = 14`; each key overrides its default; `closed_statuses = []` is allowed (rule off); errors with line and column for a blank field name or one longer than 100 characters (`due.<key>: must be 1..100 characters`), `days` outside 0..365 (`due.days: must be 0..365, got <n>`), `stall_days` outside 0..3650 (`due.stall_days: must be 0..3650, got <n>`), a blank item in `closed_statuses` (`due.closed_statuses: item <i> is empty`), and an unknown key in `[due]` (the existing `unknown key due.<name>` error). Add a compiling stub `internal/config/due.go` with the `Due` settings type (fields `DateField`, `OwnerField`, `NextActionField`, `StatusField`, `ClosedStatuses []string`, `Days int`, `StallDays int`) and `Config.Due` in `internal/config/config.go`.
- [x] T004 Implement the `[due]` table in `internal/config/due.go` and `internal/config/config.go` the same way as `[markdown]` in `internal/config/markdown.go` (raw table with pointer fields, key positions, `problem(pos, ...)` messages, defaults applied after the parse), so T003 passes. Add the commented `[due]` table with the defaults and one line per key to `internal/config/template.toml` after the `[[markdown.sources]]` block; keep the template test green.
- [x] T005 [P] Write red tests in `internal/store/due_test.go` for `Store.DueNotes(ctx, scope string) ([]DueNote, error)` with the T002 helper: it returns only active (`stale_at IS NULL`) `kind = 'file'` items of enabled `markdown` sources that have a `frontmatter` object in `meta_json`; it never returns the session item, a stale note, a note of a disabled source or a note without frontmatter; `DueNote` has `ItemID`, `Title`, `Path` (`items.url`), `Source` (source name), `Scope`, `ChangedAt` (`items.occurred_at`, UTC), `Frontmatter map[string]any` and `CardID` (`MIN(cards.id)` of the item, 0 when the note has no card); scope `"team"` returns only team rows, `"personal"` only personal rows, `"all"` both; any other scope returns an error; broken `meta_json` of one row skips that row and does not fail the call. Add a compiling stub of `DueNote` and `DueNotes` in `internal/store/due.go`.
- [x] T006 Implement `Store.DueNotes` in `internal/store/due.go` with one SQL query (join `items`, `sources`, a `MIN(cards.id)` subquery; the scope filter in SQL, research R6) and decode the frontmatter JSON in Go, so T005 passes. Do not read files and do not write.
- [x] T007 Add the shared types and a stub in a new file `internal/mcpserver/due.go`: `DueSettings` (same fields as config `Due`, so `mcpserver` does not import `config`), `DueQuery` (`Scope string`, `Owner string`, `Days *int`, `Limit *int`), `DueItem` and `DueAnswer` with the JSON names of data-model.md (`title`, `owner`, `next_action`, `due_date`, `marks`, `days_late`, `days_left`, `days_unchanged`, `changed`, `path`, `source`, `scope`, `card_id`; answer `today`, `days`, `scope`, `owner`, `total`, `counts` with `overdue`, `due_today`, `upcoming`, `stalled`, `bad_dates`, and `items` that is never null), the option `WithDueSettings(DueSettings) Option` (default = the config defaults of T003), a stub `SelectDue(notes []store.DueNote, set DueSettings, q DueQuery, today time.Time) (DueAnswer, error)` that returns an empty answer, and a stub `parseDueDate(v any) (time.Time, bool)`.

**Checkpoint**: settings, store rows and types exist. User story work can start.

---

## Phase 3: User Story 1 - The agent answers "what is due" (Priority: P1) 🎯 MVP

**Goal**: the MCP tool `list_due` returns overdue, due-today and upcoming notes with title, owner,
next action, date, path and card id, filtered by owner and window.

**Independent Test**: index notes with past, today, near and far dates and notes without a date; call
`list_due` with different `days` and `owner`; check the list, the order and the fields
(spec User Story 1).

### Tests for User Story 1

- [x] T008 [P] [US1] Write red table tests for `parseDueDate` in `internal/mcpserver/due_date_test.go` (research R3): valid `"2026-11-30"`, `"2026-11-30T10:00:00Z"`, `"2026-11-30T23:30:00-05:00"` (gives 2026-11-30, the zone is ignored), `"2026-11-30 10:00"`; bad `"soon"`, `"2026-13-40"`, `"30.11.2026"`, `""`, `"2026-11-3"`, the number `20261130`, `true`, a list, a map, nil.
- [x] T009 [P] [US1] Write red table tests for the date rules of `SelectDue` in `internal/mcpserver/due_select_test.go` with a fixed `today` in a fixed zone (`time.FixedZone`): dates today−1, today, today+3 and today+30 with `days` = 7 give three items in the order today−1, today, today+3 with the marks `overdue` (`days_late` = 1), `due_today` (`days_left` = 0), `upcoming` (`days_left` = 3); `days` = 0 gives only overdue and due today; `days` = 30 adds the fourth; equal dates are ordered by path; a note with `status: Done` (any case, with spaces) is left out; an empty `ClosedStatuses` turns the closed rule off; a note with no date, owner or next action value is never listed; a bad date grows `counts.bad_dates` and gives no date mark; an item has `title`, `owner`, `next_action`, `due_date`, `path`, `source`, `scope`, `card_id`, and leaves out empty fields and `card_id` 0; a list owner `["anna", "oleg"]` is joined as `anna, oleg`; `total` and `counts` cover all matching notes and `items` has at most `limit`; the date and owner field names come from `DueSettings` (a custom `date_field = "due"` works). Use the stall limit 0 in these tests.
- [x] T010 [P] [US1] Write red tests for the owner filter and the input checks of `SelectDue` in `internal/mcpserver/due_input_test.go` (research R12): `owner = " ANNA "` matches `anna`; a list owner matches when one item matches; no match gives an empty list, not an error; errors with the exact texts of contracts/mcp-list-due.md for `days` −1 and 366 (`invalid days: must be 0–365`), `limit` 0 and 101 (`invalid limit: must be 1–100`), scope `"public"` (`invalid scope: must be personal, team or all`), an owner of 201 characters or only spaces (`invalid owner: must be 1–200 characters`); defaults: `days` from `DueSettings.Days`, `limit` 20, scope `all`.
- [x] T011 [P] [US1] Write red tests for the tool text `formatDueText` in `internal/mcpserver/due_text_test.go` against the examples of contracts/mcp-list-due.md: one line per item (`OVERDUE 3d`, `TODAY`, `UPCOMING 4d`, missing fields left out, `(source, scope)`, `card N` only when the id is set), the counts line `Total 3: 1 overdue, 1 due today, 0 upcoming, 2 stalled, 1 bad date.` (singular and plural), `Showing 20 of 32.` when the limit cuts the list, `Nothing is due in the next 7 days.` and `Nothing is due today.` for an empty list.
- [x] T012 [P] [US1] Write red tool tests in `internal/mcpserver/due_tool_test.go` with a seeded store and a fixed clock (`WithClock`): the tool `list_due` is registered and is in the sorted tool name list; a call without arguments returns the structured `DueAnswer` and the text; a call with `days` 400 returns a tool error with the text of T010; the description names deadlines, next actions and what is due. Update the expected tool name lists in the existing MCP tests (for example `internal/mcpserver/server_test.go` and `internal/app/mcp_test.go`) to include `list_due`.

### Implementation for User Story 1

- [x] T013 [US1] Implement `parseDueDate` in `internal/mcpserver/due.go` (first 10 characters parse with `time.DateOnly`; the rest is empty, starts with `T`, or starts with a space; only strings are valid), so T008 passes.
- [x] T014 [US1] Implement `SelectDue` in `internal/mcpserver/due.go` with the rules 1–5 and 7 of data-model.md "Rules", the input checks and defaults of research R12, the order of research R8 (group 1 by due date then path) and the counts before the limit, so T009 and T010 pass. Day counts use calendar dates in the zone of `today` (research R4). Leave the stalled rule (rule 6) as a no-op for now.
- [x] T015 [US1] Implement `formatDueText` in `internal/mcpserver/due.go`, so T011 passes.
- [x] T016 [US1] Implement `Server.Due(ctx, DueArgs) (DueAnswer, string, error)` in `internal/mcpserver/due.go` (open the store with `getStore`, call `Store.DueNotes` with the scope, take `today` from `s.now()` in `time.Local` or the clock's zone, call `SelectDue` and `formatDueText`), add `dueInput` (`scope`, `owner`, `days *int`, `limit *int` with `jsonschema` texts from contracts/mcp-list-due.md) and `dueTool` in `internal/mcpserver/tools.go`, and register `list_due` with `addTool` and the description of contracts/mcp-list-due.md in `internal/mcpserver/server.go`, so T012 passes.
- [x] T017 [US1] Pass the config `[due]` settings to the MCP server: in `internal/app/mcp.go` (`newMCPServer`) add `mcpserver.WithDueSettings(...)` built from `cfg.Due`. Add a test in `internal/app/mcp_test.go` that a config with `date_field = "due"` makes `list_due` read the `due` frontmatter key.

**Checkpoint**: an agent can ask "what is due" and get the list (MVP).

---

## Phase 4: User Story 2 - The user sees due items in the terminal (Priority: P1)

**Goal**: `memortex due` prints the same list as the tool, and `memortex status` shows
`due: N overdue` when a markdown source is enabled.

**Independent Test**: run `memortex due` with and without `--days`, `--owner`, `--scope`, `--json` on
the fixture of US1 and compare with the tool answer; run `memortex status` with and without a
markdown source (spec User Story 2).

### Tests for User Story 2

- [x] T018 [P] [US2] Write red CLI tests in `internal/app/due_cli_test.go` (same style as `internal/app/memory_cli_test.go`): `memortex due` prints the same text as `Server.Due` for the same filters; `--json` prints one JSON line of `DueAnswer`; `--days`, `--owner`, `--scope`, `--limit` reach the shared call; `--days 400` gives exit code 1 and `invalid days: must be 0–365` on stderr; an extra argument gives exit code 2 and a usage line; a missing database gives `store not found: <path>` and exit code 1; an empty list gives exit code 0 (contracts/cli-due.md).
- [x] T019 [P] [US2] Write red status tests in `internal/app/status_due_test.go`: with an enabled markdown source and two overdue notes (one team, one personal) and one stalled note without a date, the text has the line `due: 2 overdue` right after the `Markdown sources:` block and `GET /status` JSON has `"due":{"overdue":2}`; with `0` overdue the line is `due: 0 overdue`; a closed note is not counted; without an enabled markdown source the text has no `due:` line and the JSON has no `due` key, and the full text output equals the output of the same store before this feature (SC-005, intent SC-9).

### Implementation for User Story 2

- [x] T020 [US2] Add the `due` command in a new file `internal/app/due_cli.go` (flags `--days`, `--owner`, `--scope`, `--limit`, `--json`; `openMemoryServer`, `memoryIntFlag`, `printMemoryAnswer`, `srv.ErrorText` like `recentCommand`) and register it in `internal/app/cli.go` next to `recent` with a one-line help text, so T018 passes.
- [x] T021 [US2] Add `DueStatus{Overdue int}` and `Status.Due *DueStatus` (`json:"due,omitempty"`) in `internal/apiproto/types.go`; in `internal/app/status.go` fill it only when at least one markdown source is enabled, with `counts.overdue` of `mcpserver.SelectDue` over `Store.DueNotes(ctx, "all")` with `days` 0 and the config settings (research R10), copy it in `internal/app/api.go` where `Markdown` is copied, and print `due: N overdue` after the markdown lines in the status text, so T019 passes.

**Checkpoint**: the user sees due items and the overdue count without an agent.

---

## Phase 5: User Story 3 - Notes that nobody touches (Priority: P2)

**Goal**: tracked notes without a text change for more than `stall_days` are listed as stalled.

**Independent Test**: tracked notes changed 3, 20 and 40 days ago and an untracked note changed 40 days
ago, stall limit 14: only the 20-day and 40-day tracked notes are stalled (spec User Story 3).

### Tests for User Story 3

- [x] T022 [P] [US3] Write red table tests for the stalled rule of `SelectDue` in `internal/mcpserver/due_stall_test.go`: with `stall_days` = 14, tracked notes with `ChangedAt` today−3, today−20 and today−40 give `stalled` only for the last two, with `days_unchanged` 20 and 40 and `changed` as the local date; an untracked note changed 40 days ago is not listed; a note that is overdue and stalled is one item with the marks `["overdue", "stalled"]` in group 1; stalled notes without a date, with a bad date, or with a date after the window are in group 2 after all dated items, ordered by `ChangedAt` then path; exactly 14 days is not stalled; `stall_days` = 0 gives no stalled item; `counts.stalled` counts all stalled items; `ChangedAt` in UTC late in the evening counts by the local date of the `today` zone.
- [x] T023 [P] [US3] Write a red store-level test in `internal/store/due_changed_test.go` that a note moved with `MoveDoc` and a note whose file time changed through the collector touch path keep their `ChangedAt`, and that a new `ApplyDocUpdate` with new text sets it to the new time (research R2).

### Implementation for User Story 3

- [x] T024 [US3] Implement rule 6 (stalled) and group 2 of research R8 in `SelectDue` in `internal/mcpserver/due.go`, add the `STALLED <days>d` part (for example `STALLED 20d`) and the `no date` text for group 2 lines to `formatDueText`, so T022 passes and T009–T011 stay green. If T023 fails, stop and ask the user: it means research R2 does not hold.

**Checkpoint**: stuck tracked notes show in the list, the CLI and the tool.

---

## Phase 6: User Story 4 - Team questions return only team items (Priority: P2)

**Goal**: a `team` request never returns a personal note; every item carries its scope.

**Independent Test**: a team folder and a personal folder with the same owners and dates; call the
tool and the CLI with `team`, `personal` and `all` (spec User Story 4).

### Tests for User Story 4

- [x] T025 [P] [US4] Write a scope control-set test in `internal/app/due_scope_controlset_test.go` (same style as `internal/app/markdown_scope_controlset_test.go`): a bundle with `sources.yaml` that lists a team folder, a team folder and a personal folder with notes of the same owners and dates, a full sync; `list_due` and `memortex due --json` with scope `team` return 0 personal items and every item has `scope = "team"`; scope `personal` returns 0 team items; no scope returns both with the `scope` field; with a broken `sources.yaml` a `team` request returns an empty list (SC-002, intent SC-8).

### Implementation for User Story 4

- [x] T026 [US4] Fix any gap that T025 finds in `internal/mcpserver/due.go` or `internal/store/due.go` (the scope must be filtered in SQL, research R6, and copied to each item). If T025 passes without a change, record that in the task commit message and change no code.

**Checkpoint**: all four stories work and are tested.

---

## Phase 7: Polish & Cross-Cutting Concerns

**Purpose**: speed, docs, PRD and the final checks.

- [x] T027 [P] Add a speed test in `internal/mcpserver/due_bench_test.go` (or next to the existing MCP speed tests, with the `perfslack` factor) that seeds 10,000 markdown notes with frontmatter and checks that `Server.Due` returns in 1 s or less (SC-003). Skip it in `-short` mode like the other speed tests.
- [x] T028 [P] Write the user guide `docs/due-items.md` (A2–B1 English, STE-style steps): what a due item is, the frontmatter example (`owner`, `next_action`, `next_action_date`, `status`), the `[due]` settings with defaults (link to the template), the marks, `memortex due` with flags and an output example, the MCP tool `list_due` with an example question, the `status` line, scope, and what is out of scope. Link it from `docs/features.md` and from the "Frontmatter" section of `docs/markdown-source.md`. Run `mise run md docs/due-items.md`.
- [x] T029 [P] Update `docs/prd.md`: FR-10 lists `due` and the `status` line `due: N overdue`; FR-50 says twelve tools and lists `list_due(scope?, owner?, days?, limit?)`; add a changelog line for feature 033 with today's date. Update `docs/design/architecture.md` if it lists the MCP tools or the CLI commands. Run `mise run md docs/prd.md`.
- [x] T030 Run `graphify update .` and `mise run check`; fix every failure without disabling a linter or a rule.
- [x] T031 Run the manual check of `specs/033-due-items/quickstart.md` steps 1–5 on Windows with the built binary and record the results in `specs/033-due-items/checklists/manual-check.md` (each step: expected, actual, pass or fail). This task needs a human for step 5 (an agent session); if no human is available, record step 5 as "not run" and leave the task open.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: after Setup. Blocks all user stories.
- **US1 (Phase 3)**: after Foundational. The MVP.
- **US2 (Phase 4)**: after US1 (the CLI and `status` use `Server.Due` and `SelectDue`).
- **US3 (Phase 5)**: after US1 (it extends `SelectDue` and `formatDueText`). Independent of US2.
- **US4 (Phase 6)**: after US1 and US2 (the test uses the tool and the CLI).
- **Polish (Phase 7)**: after all stories.

### Within Each Story

- Red tests first (with the stub of Phase 2), then the implementation that makes them green.
- `parseDueDate` (T013) before `SelectDue` (T014) before the text (T015) before the tool (T016).

### Parallel Opportunities

- T002 can run with T001.
- T003 and T005 are in different packages and can run together; T007 can follow either.
- T008–T012 are test files and can be written together.
- T018 and T019 can be written together.
- T022 and T023 can be written together.
- T027, T028 and T029 can run together.

Note: `phase-runner` runs all tasks of a phase one after another on one phase branch; `[P]` only
marks tasks with no file overlap.

## Parallel Example: User Story 1

```text
Task: "T008 Red tests for parseDueDate in internal/mcpserver/due_date_test.go"
Task: "T012 Red tool tests in internal/mcpserver/due_tool_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate: call `list_due` from an agent on the fixture notes.

### Incremental Delivery

1. US1 → the agent can list due items (MVP).
2. US2 → the terminal command and the `status` line.
3. US3 → stalled notes.
4. US4 → the scope control set proves G-6 for this tool.
5. Polish → speed, docs, PRD, checks, manual check.
