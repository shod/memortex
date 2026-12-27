---

description: "Task list for feature 022: manual notes and memory CLI"
---

# Tasks: Manual Notes and Memory CLI

**Input**: Design documents from `/specs/022-manual-notes-cli/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (validation, masking,
hashing, card build), and spec SC-002 needs an equality test between CLI and MCP.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1, US2, US3)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Test fixtures used by several stories

- [x] T001 [P] Create the note fixtures in `internal/outcome/testdata/notes/`: `decision.json` (type `decision`, text "We keep FTS5 only", reason "vector search is out of scope", project `memortex`, tags `module:search`), `note.json` (type omitted, text with two lines), `limits/*.json` (empty text; text of 2001 characters; reason of 1001 characters; `reason` with type `note`; type `idea`; 11 tags; a tag with a space; a tag of 51 characters; project with `\`), and `secrets.json` (the secret test set of `internal/redact/testdata` placed in `text`, `reason` and `tags`).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The store write and the note logic that US1 needs, and the API types

**⚠️ CRITICAL**: No user story work can begin until this phase is complete

- [x] T002 [P] Write the failing store tests in `internal/store/note_test.go` for `RecordNote(ctx, NoteRecord) (NoteIDs, error)` (data-model.md "Stored rows"): the first call creates one source of kind `manual` and name `manual`; each record makes one item of kind `note` with `external_id` = the given key and one card with the given type, title, summary, atoms, keywords, importance 4 and `occurred_at`; a nil project stores `project_id` NULL; an unknown project slug creates the project; a second call with the same key returns the existing card id with `Duplicate: true` and adds no row; tags become `topic` entities; the card links to a card of the same project near in time by the existing link rule; a source named `manual` with another kind gives an error.
- [x] T003 Implement `NoteRecord{Key, Project, Type, Title, Summary, AtomsJSON string; Keywords string; Tags []string; At time.Time}`, `NoteIDs{CardID int64; Duplicate bool}` and `RecordNote` (one transaction; `INSERT … ON CONFLICT(source_id, external_id) DO NOTHING`; reuse the source, project, entity and link helpers of `internal/store/outcome.go`) in `internal/store/note.go`. Make the T002 tests pass.
- [x] T004 [P] Write the failing table tests in `internal/outcome/note_test.go` with the T001 fixtures: `ValidateNote` returns one `FieldProblem` per bad field with the names `text`, `type`, `reason`, `project`, `tags`, `tags[N]` and the limits of data-model.md ("1-2000 characters after trim", "up to 1000 characters; allowed only for `decision`", "`note` (default) or `decision`", "up to 10 items; each 1-50 characters, no spaces"); `MaskNote` masks `text`, `reason` and each tag (no secret of `secrets.json` survives); `NoteHash` is `note:` + hex sha256 of `type + "\n" + project + "\n" + masked text` and does not change with the reason (research R4); `BuildNote` gives title = first line cut to 120 runes, summary = whole masked text, atoms `[{"type":"reason","text":…}]` for a decision with a reason else `[]`, keywords = tags joined by spaces, project lower-cased, time in UTC.
- [x] T005 Implement `NoteInput`, `ValidateNote`, `MaskNote`, `NoteHash` and `BuildNote` in `internal/outcome/note.go`, reusing `titleOf`, the tag rules and the hash helpers of `internal/outcome/build.go`, `validate.go` and `hash.go`. Make the T004 tests pass.
- [x] T006 Write the failing test, then implement `NoteRecorder{Store; Redactor; Now}` with `Record(ctx, NoteInput) (store.NoteIDs, []FieldProblem, error)` (trim and lower-case project → validate → mask → hash → build → `RecordNote`) in `internal/outcome/noterecorder.go` and `internal/outcome/noterecorder_test.go`, like `Recorder` in `recorder.go`. Invalid input stores nothing.
- [x] T007 [P] Add `NoteRequest{Text, Type, Reason, Project string; Tags []string}` and `NoteAnswer{CardID int64; Type, Project string; Duplicate bool}` with the JSON names of `contracts/http-api.md` to `internal/apiproto/types.go`, with a JSON round-trip test in `internal/apiproto/types_test.go`.

**Checkpoint**: Foundation ready - user story implementation can now begin

---

## Phase 3: User Story 1 - The user or an agent records a decision by hand (Priority: P1) 🎯 MVP

**Goal**: `note` (CLI) and `record_note` (MCP) store one card through the daemon, masked, without an LLM.

**Independent Test**: With a running daemon on a fixture database, record one decision through the CLI and one note through MCP; both cards exist with the right type, project and source kind; `search` and `get_decisions` find them.

### Tests for User Story 1

- [x] T008 [P] [US1] Write the failing API tests in `internal/api/notes_test.go` with `apitest` (`contracts/http-api.md`): 201 with `card_id`, `type`, `project`, `duplicate: false`; 200 with `duplicate: true` for the same record; 400 `bad_request` with `fields` for an empty text; 413 `too_large` for a body over 64 KiB; 503 `unavailable` when `Deps` has no note recorder; 401 without the token; the route works while the user pause is on; the answer body has no record text.
- [x] T009 [P] [US1] Write the failing MCP tool tests in `internal/mcpserver/note_test.go` with a fake `Daemon` (`contracts/mcp-tools.md`): the answer texts "Saved decision #N in project P." and "Already saved: note #N in project P."; structured content `{card_id, type, project, duplicate}`; without `project` the server sends the `WithCurrentProject` slug; `ErrDaemonNotRunning`, `DaemonError` codes `bad_request`, `unavailable` and `internal` give the four error texts of the contract; the tool list has ten tools and `record_note` has a description and an input schema.
- [x] T010 [P] [US1] Write the failing CLI tests in `internal/app/note_cli_test.go` (`contracts/cli.md` "`note`"): the text is the remaining arguments joined by spaces; `--decision`, `--reason`, `--project`, repeatable `--tag` and `--json` reach the request; without `--project` the request has the project of the working folder (`currentProjectSlug`), or none; empty text and `--reason` without `--decision` exit 2; daemon not running exits 1 with the message of the contract; an invalid field exits 1 and names the field and the limit; `--json` prints one JSON value only.

### Implementation for User Story 1

- [x] T011 [US1] Add the `NoteRecorder` interface to `internal/api/deps.go` and the route `POST /notes` (64 KiB body limit, works while paused, 201/200/400/413/503/500) to `internal/api/handlers_agent.go` and the route table in `internal/api/server.go`. Make the T008 tests pass.
- [x] T012 [US1] Add `RecordNote(ctx, apiproto.NoteRequest) (apiproto.NoteAnswer, error)` to `internal/apiclient/client.go` with the same error mapping as `RecordOutcome`, and a test in `internal/apiclient/client_test.go`.
- [x] T013 [US1] Add a `noteRecorder` adapter (`outcome.NoteRecorder` with the read-write store, `redact.Default()` and `time.Now`; publishes `card.created` for a new card only) in `internal/app/outcomeapi.go`, and wire it into `api.Deps` in `internal/app/api.go`. Add a test that a duplicate publishes no event.
- [x] T014 [US1] Add `RecordNote(ctx, NoteInput) (NoteResult, error)` with `NoteInput{Text, Type, Reason, Project string; Tags []string}` and `NoteResult{CardID int64; Type, Project string; Duplicate bool}` to the `Daemon` interface in `internal/mcpserver/daemon.go`, and implement it over `apiclient.RecordNote` in `internal/app/mcpdaemon.go` (same error mapping as `RecordOutcome`). Update the fake daemons of existing tests.
- [x] T015 [US1] Implement the `record_note` tool in `internal/mcpserver/note.go` (input schema and texts of `contracts/mcp-tools.md`; default project from `WithCurrentProject`) and register it in `New` in `internal/mcpserver/server.go`. Make the T009 tests pass.
- [x] T016 [US1] Implement the `note` command in `internal/app/note_cli.go` (uses the daemon adapter of `internal/app/mcpdaemon.go` and `currentProjectSlug`) and add it to `commands()` in `internal/app/cli.go` with the summary "record a short decision or note in the brain". Make the T010 tests pass.
- [x] T017 [US1] Write the e2e test in `internal/app/note_e2e_test.go`: start the API with a real store, run the `note` command with `--decision --reason`, then check with the store that `search` finds the card, `DecisionRows` returns it with the reason, the source kind is `manual`, and a second run returns `duplicate`. Add the secret case of `internal/outcome/testdata/notes/secrets.json`: 0 secrets in the store, the log and the answer (SC-004).

**Checkpoint**: User Story 1 works on its own

---

## Phase 4: User Story 2 - A hook or a script reads the memory without MCP (Priority: P2)

**Goal**: `decisions`, `recent` and `card` give the same answers as the MCP tools, read-only, without the daemon.

**Independent Test**: On a fixture database, run the three commands with and without `--json` and compare with the MCP tools: same cards, order and fields.

### Tests for User Story 2

- [x] T018 [P] [US2] Write the failing tests in `internal/mcpserver/memory_test.go` with the 018 fixture (`seedAgentFixture`): the exported methods `Decisions(ctx, DecisionsArgs)`, `Recent(ctx, RecentArgs)` and `Card(ctx, id)` return the same answer struct and text as the tools `get_decisions`, `recent` and `get_card` for the same arguments; errors are the same `userError` texts.
- [x] T019 [P] [US2] Write the failing CLI tests in `internal/app/memory_cli_test.go` (`contracts/cli.md`): for 20 argument sets over the three commands, the CLI `--json` output decodes to the same card ids in the same order as the MCP structured answer (SC-002); plain output equals the MCP text block plus a newline; `decisions` without `--project` uses the working folder project and, in a folder without a project, exits 2 with `decisions: no project; use --project <slug>`; `card abc` exits 2; an unknown card exits 1 with `card not found: <id>` on stderr; a missing store exits 1 with `store not found: <path>`; stdout is empty on every error; the commands work when no daemon runs.

### Implementation for User Story 2

- [x] T020 [US2] Add the exported methods `Decisions`, `Recent` and `Card` with `DecisionsArgs{Project, Module string; Limit *int}` and `RecentArgs{Project string; Days, Limit *int}` in `internal/mcpserver/memory.go` (open the store with the server opener, run the existing logic, return answer, text, error). Change `getDecisionsTool`, `recentTool` and `getCardTool` in `internal/mcpserver/agenttools.go` and `internal/mcpserver/tools.go` to call them. Keep all existing MCP tests green. Make the T018 tests pass.
- [x] T021 [US2] Implement the commands `decisions`, `recent` and `card` in `internal/app/memory_cli.go` (build the server with `newMCPServer(cfg)`, call the T020 methods, print text or JSON, map errors to exit codes of research R7) and add them to `commands()` in `internal/app/cli.go` with one-line summaries (FR-027). Make the T019 tests pass.
- [x] T022 [US2] Change the `search` summary to "search the cards in the store" in `internal/app/cli.go` and the package comment in `internal/app/doc.go` (FR-026, research R11). Update any help golden file or test that has "(debug)".
- [x] T023 [US2] Add a benchmark in `internal/app/memory_cli_bench_test.go` on 10 000 cards (reuse the perf seed of `internal/search/perf_test.go`): each read command ends in under 1 second (SC-003).

**Checkpoint**: User Stories 1 and 2 work on their own

---

## Phase 5: User Story 3 - The user connects a SessionStart hook from the docs (Priority: P3)

**Goal**: One docs page lets the user add a `SessionStart` hook that gives past decisions to each new session.

**Independent Test**: Follow the page with a running daemon, start a Claude Code session in a project folder, and see the decisions in the session context.

- [x] T024 [US3] Write `docs/session-start-hook.md` (research R10, FR-030): what the hook does; the `SessionStart` entry for `~/.claude/settings.json` that runs `memortex decisions --limit 10`; the Windows and macOS command forms; what happens with no project, no decisions or a missing store (non-zero exit, no context, the session starts); how to check it. Write the steps in simplified technical English (imperative, one action per step).
- [x] T025 [US3] Add a link to `docs/session-start-hook.md` in `docs/setup.md` and in `docs/mcp-setup.md`.

**Checkpoint**: All user stories are complete

---

## Phase 6: Polish & Cross-Cutting Concerns

- [x] T026 [P] Add `record_note` to the tool list in `docs/mcp-setup.md` and say when to use `record_note` (one fact) and when to use `record_outcome` (result of an implementation) (FR-031).
- [x] T027 [P] Update `docs/prd.md`: FR-10 lists the commands `note`, `decisions`, `recent`, `card`; FR-50 lists ten tools with `record_note`; §5 gets row `022 | 022-manual-notes-cli | M1 | FR-10, FR-50, FR-20 | 018`; add a Changelog line. Translate to English only the blocks you change.
- [x] T028 Run the steps of `specs/022-manual-notes-cli/quickstart.md` by hand on Windows and record the result in `specs/022-manual-notes-cli/checklists/manual-check.md`.
- [x] T029 Run `graphify update .` and `mise run check`; fix every finding.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: after Setup; blocks US1.
- **US1 (Phase 3)**: after Foundational.
- **US2 (Phase 4)**: needs only the existing 018 code; it can start after Setup, in parallel with US1. Run it after US1 on one branch to avoid edits of `internal/app/cli.go` at the same time.
- **US3 (Phase 5)**: after US2 (the page uses `decisions`).
- **Polish (Phase 6)**: after all stories.

### Within Each User Story

- Tests first, and they fail before the implementation.
- Store → outcome logic → API → client → MCP tool → CLI → e2e.

### Parallel Opportunities

- T002, T004, T007 in Phase 2 (different packages).
- T008, T009, T010 in US1 (different packages).
- T018, T019 in US2.
- T026, T027 in Polish.

## Parallel Example: User Story 1

```text
Task: "T008 API tests in internal/api/notes_test.go"
Task: "T009 MCP tool tests in internal/mcpserver/note_test.go"
Task: "T010 CLI tests in internal/app/note_cli_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate: record a decision by CLI and by MCP; find it with `search`.

### Incremental Delivery

1. US1 → manual records work (issue #20).
2. US2 → memory CLI works (issue #24).
3. US3 → hook docs.
4. Polish → PRD and MCP docs, quickstart, checks.
