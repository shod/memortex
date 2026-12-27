---

description: "Task list for feature 006 MCP Server"
---

# Tasks: MCP Server

**Input**: Design documents from `specs/006-mcp-server/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (mcp-tools.md,
cli-mcp.md, profile-file.md, store-api.md), quickstart.md

**Tests**: Required. Constitution VI makes the profile parser and input validation test-first with
fixtures in `testdata/`. Write each test task first and make sure it fails before its implementation
task. When a test task needs exported API that does not exist yet, add a compiling stub in the same
task (bodies return zero values or `errors.New("not implemented")`), so the pre-commit lint passes
with red tests.

**Secret scanner rule**: Never write a synthetic secret as one string literal in a Go, JSON or
Markdown file. Build secrets at run time from parts; copy the builder pattern of
`internal/collector/claudecode/secrets_test.go` (`secretToken`). `betterleaks` runs in the pre-commit
hook and in CI.

**Stdout rule (FR-004)**: In `internal/mcpserver` and `internal/app/mcp.go`, nothing may write to
`os.Stdout` except the SDK transport. Logs go to the stderr logger of `logModeMCP`.

**Log rule**: No log record or tool error text may contain card text or profile text. Ids, counts,
paths, versions and safe error kinds are allowed.

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US6)

## Path Conventions

- MCP server: `internal/mcpserver/` (component `mcpserver`, may depend on `search`, `store`)
- Profile: `internal/collector/profile/` (component `collector`, may depend on `store`, `redact`)
- Store: `internal/store/` (new files `mcpread.go`, `profile.go`)
- Wiring: `internal/app/` (`mcp.go`, new `profile.go`, `run.go`)
- Config paths: `internal/config/paths.go`

---

## Phase 1: Setup

**Purpose**: Dependency, package skeletons, profile path helper

- [x] T001 Add `github.com/modelcontextprotocol/go-sdk@v1.8.0` to `go.mod`/`go.sum` with `mise exec -- go get`; create `internal/mcpserver/doc.go` (package comment: four read-only MCP tools, "never writes to stdout except the SDK transport, never logs card text", link to `specs/006-mcp-server/contracts/mcp-tools.md`) and `internal/collector/profile/doc.go` (package comment: `profile.md` → pinned `person` cards, no LLM, link to `specs/006-mcp-server/contracts/profile-file.md`); confirm `mise run check` passes and `.go-arch-lint.yml` needs no change
- [x] T002 [P] Write table tests in `internal/config/paths_test.go` for `DefaultProfilePath(configPath string) string` (returns `filepath.Join(filepath.Dir(configPath), "profile.md")`) and `ResolveProfilePath(setting, configPath string) string` ("empty = `<config folder>/profile.md`", "relative path → against the config folder", absolute path kept; paths with spaces and backslashes on Windows); then implement both in `internal/config/paths.go`
- [x] T003 [P] Create profile fixtures in `internal/collector/profile/testdata/`: `two_sections.md`, `preamble.md` (a `#` title line, preamble text, two `##` sections), `no_sections.md`, `empty.md`, `fenced.md` (a `##` line inside a ```` ``` ```` block and one inside `~~~`), `h3.md` (`###` inside a section), `same_heading.md` (two sections with the same title), `long_section.md` (section text over 1 500 runes, Cyrillic), `empty_section.md` (a heading with no text); the CRLF + UTF-8 BOM case is built in memory by the parse tests (git may normalize line ends of committed files)

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Store read queries, MCP server skeleton with the lazy read-only store, answer types,
text formatter and the real `mcp` command. All user stories need these.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T004 Write store tests in `internal/store/mcpread_test.go` (use `internal/store/storetest`) for `RecentCards`, `ShortCardsByID`, `CardDetail` and `ActiveProjects` per `specs/006-mcp-server/contracts/store-api.md`: newest first by `occurred_at DESC, id DESC`; namespace filter; unknown project slug → empty list, no error; `since` bound inclusive; `ShortCardsByID` keeps id order and skips missing ids; `CardDetail` returns project slug ("" when none), entities, related "up to 5, from `card_links` in both directions, by `weight` desc, then date desc", the `SourceRef` from `items` and `sources`, and `ErrNotFound` for an unknown id; `ActiveProjects` "At most 10 projects, newest `last_date` first", cards counted only in the window, up to 3 newest per project, cards without a project ignored; a test that all queries work on a `ReadOnly` store; add a compiling stub `internal/store/mcpread.go` with the types `ShortCardRow`, `CardDetail`, `SourceRef`, `ActiveProject` and the four methods
- [x] T005 Implement `RecentCards`, `ShortCardsByID`, `CardDetail` and `ActiveProjects` in `internal/store/mcpread.go` (single queries; `ActiveProjects` uses `ROW_NUMBER() OVER (PARTITION BY project_id ORDER BY occurred_at DESC, id DESC)` for the newest 3); make T004 green
- [x] T006 [P] Make the schema-mismatch error of `store.Open` carry both versions: add a typed error `SchemaMismatchError{Found, Want int}` that matches `ErrSchemaMismatch` with `errors.Is` (or reuse an existing typed error if `store.go` already has one with both versions), with a test in `internal/store/store_test.go`; keep `SchemaTooNewError` behavior unchanged
- [x] T007 Write tests in `internal/mcpserver/server_test.go` with `mcp.NewInMemoryTransports()` and a real `mcp.NewClient`: `ListTools` returns exactly `search`, `get_card`, `recent`, `about_me`, each with a non-empty description and an input schema; with an opener that returns "file not found", any tool call gives `isError: true` and the text `brain database not found at <path>; start the daemon: memortex run`; with an opener that returns `SchemaMismatchError{Found: 2, Want: 3}`, the text names both versions per `contracts/mcp-tools.md`; a failed open is retried on the next call and a later successful open is used; the opener is called once after a successful open; add a compiling stub `internal/mcpserver/server.go` (`type Opener func(ctx context.Context) (*store.Store, error)`, `New(open Opener, path string, version string, opts ...Option) *Server`, `(*Server) Run(ctx, mcp.Transport) error`) with the four tools registered and handlers that return "not implemented"
- [x] T008 Implement `internal/mcpserver/server.go`: `mcp.NewServer(&mcp.Implementation{Name: "memortex", Version: version}, nil)`, the lazy store (mutex; cache only a successful open), error mapping to the messages in `contracts/mcp-tools.md` §Errors (other store errors → `brain database error: <safe text>`, no card text, no SQL), and `Run`; make T007 green
- [x] T009 [P] Write table tests in `internal/mcpserver/format_test.go` with golden files in `internal/mcpserver/testdata/`: short-card line `#42 decision · memortex · 2026-11-03 · <title>` plus an indented summary; "The summary in short cards is cut at 400 runes with "…"" (Cyrillic input); `date` is `YYYY-MM-DD` in UTC; a card with no project prints an empty project field without a double separator (decide and pin the form in the golden file); `ShortCard` JSON field names `id, title, summary, type, project, date`; add a compiling stub `internal/mcpserver/format.go` and `internal/mcpserver/types.go` (`ShortCard`, `FullCard`, `SourceRef`, `Atom`, `EntityRef`, `ActiveProject`, `ProfileEntry`, answer structs per `data-model.md`)
- [x] T010 Implement `internal/mcpserver/types.go` and `internal/mcpserver/format.go` (`toShortCard(store.ShortCardRow)`, `formatShortCard`, helpers for the empty-answer lines); make T009 green
- [x] T011 [P] Write table tests in `internal/mcpserver/input_test.go` for validation per research R4: `query` "1–1000 characters after trim"; `limit` 1–50; `days` 1–365; `type` in the 8 card types; `id` ≥ 1; each error text matches `invalid <name>: <rule>` and the type error lists all 8 types; add a compiling stub `internal/mcpserver/input.go`; then implement it and make the tests green
- [x] T012 Replace the stub in `internal/app/mcp.go` per `specs/006-mcp-server/contracts/cli-mcp.md`: build the opener with `store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)`, a signal context (`os.Interrupt`, plus `syscall.SIGTERM` on non-Windows), `mcpserver.New(...).Run(ctx, &mcp.StdioTransport{})`; EOF and signal → exit 0; other transport error → stderr `mcp: <error>`, exit 1; extra arguments → usage error exit 2; config error stays exit 3; no logs folder; update `internal/app/cli_test.go` (`TestMcpStub` becomes a test for exit 0 on empty stdin with empty stdout) and keep `TestMcpBadConfigExitsWithConfigError` green

**Checkpoint**: `memortex mcp` starts, lists four tools and returns clear errors without a
database.

---

## Phase 3: User Story 1 - An agent finds past work with a natural-language query (Priority: P1) 🎯 MVP

**Goal**: The `search` tool returns ranked short cards with filters.

**Independent Test**: Fill a test store with known cards, call `search` through the in-memory
client and check order, fields, filters and size.

### Tests for User Story 1

- [x] T013 [US1] Write tests in `internal/mcpserver/search_test.go` (in-memory client, store from `storetest` with cards about SQLite and Postgres in two projects and several types): "why SQLite" returns at most 8 short cards with the SQLite decision card in it; `project` filter; `type` = `error_fix` filter; `limit` 3 of 30 matches gives exactly 3; no `limit` uses the `search.top_k` setting (set it to 5 in one test); query `"(*` gives an empty list and no error with the text `No cards found for "<query>".`; unknown project slug gives the empty answer, not an error; structured content is `{query, count, cards}` and matches the text; the result has no atoms, keywords or questions; `limit` 0 and 51 give input errors

### Implementation for User Story 1

- [x] T014 [US1] Implement the `search` handler in `internal/mcpserver/tools.go`: validate input (T011), call `search.New(store).Search(ctx, search.Query{Text, Namespace: "personal", Project, Type, Limit})`, map `search.Result` to `ShortCard`, build the text `Found N cards for "<query>":` + short cards, return text + structured content; tool description from `contracts/mcp-tools.md`; make T013 green

**Checkpoint**: An agent can search the brain. This is the MVP.

---

## Phase 4: User Story 2 - A new agent learns who I am with one call (Priority: P1)

**Goal**: The daemon builds profile cards from `profile.md`; `about_me` returns them and the active
projects.

**Independent Test**: Write a profile with three sections, add cards in two projects in the last
30 days, run one profile sync, call `about_me` and check the answer.

### Tests for User Story 2

- [x] T015 [P] [US2] Write table tests in `internal/collector/profile/parse_test.go` with the T003 fixtures per `contracts/profile-file.md` §Format and §Mapping: section split at `##` outside fenced blocks; `###` stays in the text; preamble becomes section `Profile` and a leading `#` title line is ignored; no `##` and non-empty text → one section `Profile`; empty file → no sections; BOM dropped and CRLF normalized; title "max 120 runes ("…" when cut)"; summary "max 1 500 runes ("…" when cut); the title when the text is empty"; keywords "title + " " + section text, max 4 000 runes"; same headings stay two sections in file order; add a compiling stub `internal/collector/profile/parse.go` (`Parse(text string) []store.ProfileSection`)
- [x] T016 [P] [US2] Write store tests in `internal/store/profile_test.go` for `ReplaceProfileCards` and `ProfileCards` per `contracts/store-api.md`: first write inserts one card per section with `seq` = position, type `person`, `pinned` 1, importance 3, no project, namespace `personal`, model `profile`, prompt version 1, and upserts the item (kind `note`, external id `profile.md`, title `Profile`, url = location); `ProfileCards` returns them by seq; the cards are found by FTS search on a keyword word; `ReplaceProfileCards` on a `ReadOnly` store returns `ErrReadOnly`; the write is one transaction (a failing insert leaves the old cards); add a compiling stub `internal/store/profile.go` with `ProfileSection`, `ProfileWriteResult` and both methods
- [x] T017 [P] [US2] Write tests in `internal/mcpserver/aboutme_test.go`: three profile cards come first in seq order with full text; projects A and B with cards in the last 30 days appear with slug, name, card count, last date and up to 3 newest titles and ids; a project with its last card 40 days ago is absent; no profile cards → text `Profile: none. Create <profile_path> ...` with the path given to `mcpserver.New`; no active projects → `Active projects (last 30 days): none.`; structured content `{profile_path, profile, projects}`; use an injected clock

### Implementation for User Story 2

- [x] T018 [US2] Implement `Parse` in `internal/collector/profile/parse.go`; make T015 green
- [x] T019 [US2] Implement `ReplaceProfileCards` and `ProfileCards` in `internal/store/profile.go` (one transaction; update a card only when title, summary or keywords differ; insert new positions; delete `seq >= len(sections)`; set item `occurred_at` = modTime; unchanged cards keep `occurred_at`); make T016 green
- [x] T020 [US2] Implement the profile collector `internal/collector/profile/collector.go`: `New(Options{Store, Redactor, Path func(ctx) string, Clock, Logger})`, `Sync(ctx, source store.Source) (store.SyncRun counters, error)` that reads the file, runs `redact` over the whole text before `Parse` (research R6, count redactions), and calls `ReplaceProfileCards`; with tests in `internal/collector/profile/collector_test.go` for a first sync of three sections and for a section with a secret built by `secretToken` that becomes `[REDACTED:`
- [x] T021 [US2] Wire the profile source in `internal/app/profile.go` and `internal/app/run.go`: ensure the source row (kind `manual`, name `profile`, interval 900 s, `config_json` `{}`) at start; register a scheduler job that runs `Sync`; resolve the path on each sync from the `profile.path` store setting with `config.ResolveProfilePath`; tests in `internal/app/profile_test.go` (source created once; a sync writes the cards; the setting change applies without restart)
- [x] T022 [US2] Implement the `about_me` handler in `internal/mcpserver/tools.go` with `ProfileCards` and `ActiveProjects(ctx, "personal", now-30d, 10, 3)`, the text form of `contracts/mcp-tools.md`, and the profile path passed to `mcpserver.New` (from `internal/app/mcp.go`: read `profile.path` from the store when it opens, else the default); make T017 green

**Checkpoint**: A new agent gets the profile and the active projects with one call.

---

## Phase 5: User Story 3 - The agent opens one card in full (Priority: P1)

**Goal**: `get_card` returns the full card with atoms, entities, related cards and the source.

**Independent Test**: Insert one card with 4 atoms, entities, a related card and a session source;
call `get_card` and check every field.

### Tests for User Story 3

- [x] T023 [US3] Write tests in `internal/mcpserver/getcard_test.go`: a card with 4 atoms from a Claude Code session returns the short-card fields with the full summary (not cut), all 4 atoms with types in order, keywords, importance, pinned, entities `{kind, name}`, and `source` `{source, record_kind, record_id, record_title, location}`; up to 5 related cards as short cards (insert 7 links, expect 5); unknown id → `card not found: <id>`; `id` 0 and -1 → input error; the text form matches a golden file in `internal/mcpserver/testdata/get_card.golden`; sections `Atoms`, `Entities`, `Related` are left out when empty; malformed `atoms_json` in the row gives an empty atom list, not a failed call

### Implementation for User Story 3

- [x] T024 [US3] Implement the `get_card` handler in `internal/mcpserver/tools.go` with `CardDetail(ctx, id, 5)`, mapping to `FullCard` and the text form of `contracts/mcp-tools.md`; make T023 green

**Checkpoint**: Search results lead to full cards.

---

## Phase 6: User Story 4 - The agent sees what I did recently (Priority: P2)

**Goal**: `recent` lists the newest cards by time and project.

**Independent Test**: Insert cards with known dates in two projects; call `recent` with and without
`project` and `days`.

### Tests for User Story 4

- [x] T025 [US4] Write tests in `internal/mcpserver/recent_test.go` with an injected clock: no arguments → cards of the last 7 days, newest first, at most 8; `project` A and `days` 14 → only A in 14 days; no cards → `No cards in the last <days> days[ in project <slug>].`; `days` 0, -1 and 366 → input error with the range "1–365"; `limit` default 8 and range 1–50; structured content `{days, project, count, cards}`

### Implementation for User Story 4

- [x] T026 [US4] Implement the `recent` handler in `internal/mcpserver/tools.go` with `RecentCards(ctx, "personal", project, now - days×24h, limit)` and the text `Newest N cards in the last <days> days[ in project <slug>]:`; make T025 green

**Checkpoint**: All four tools work.

---

## Phase 7: User Story 5 - I keep my profile in one file and edits arrive by themselves (Priority: P2)

**Goal**: Profile edits, removals and file problems are handled without user action.

**Independent Test**: Sync a profile of two sections; change one, add one, remove one; sync again
and check ids, texts and warnings.

### Tests for User Story 5

- [x] T027 [US5] Write tests in `internal/collector/profile/collector_test.go` per `contracts/profile-file.md` §Sync and `data-model.md` §Profile card state: changed section → same id, new text, new `occurred_at`; other cards unchanged (same id and `occurred_at`); removed last section → its card deleted; unchanged file → no write (same hash in the source cursor `sha256:<hex>`, `updated_at` unchanged); deleted file → cards kept, warning `profile_missing` with message `profile file not found: <path>`; file > 64 KB → cards kept, warning `profile_invalid` with `profile file is too large (max 64 KB): <path>`; invalid UTF-8 → `profile_invalid` with `profile file is not valid UTF-8: <path>`; a good read clears both warnings; warning messages contain no file text; the daemon never writes the file (compare bytes and mtime after sync)

### Implementation for User Story 5

- [x] T028 [US5] Extend `internal/collector/profile/collector.go`: hash check against `SourceCursor`/`SetSourceCursor`, size and UTF-8 checks before parse, `RaiseWarning`/`ClearWarning` with kinds `profile_missing` and `profile_invalid`, sync run counters; make T027 green
- [x] T029 [US5] Add a test in `internal/app/status_test.go` that `memortex status` (text and `--json`) shows a `profile_missing` warning under source `profile`; fix the status output only if the warning does not show

**Checkpoint**: The profile stays in step with the file by itself.

---

## Phase 8: User Story 6 - The server is safe and quiet next to the agent (Priority: P2)

**Goal**: Proof that the server is read-only, keeps stdout clean, works beside the daemon and exits
cleanly.

**Independent Test**: Run the MCP server while the daemon writes; call all tools many times; check
stdout, write errors and exit.

### Tests for User Story 6

- [x] T030 [P] [US6] Write a subprocess test in `internal/app/mcp_stdio_test.go` that builds and runs `memortex mcp` (reuse the helper pattern of `cmd/memortex/main_test.go`), sends `initialize`, `tools/list` and one `tools/call` as JSON-RPC lines on stdin, checks that every stdout line is valid JSON-RPC, closes stdin and expects exit 0 within 2 seconds; a second case with no database checks the error text; no logs folder is created
- [x] T031 [P] [US6] Write `TestMCPReadsWhileDaemonWrites` in `internal/app/mcp_concurrency_test.go`: one ReadWrite store inserts 1 000 cards in small transactions while an in-memory MCP client on a ReadOnly store makes 1 000 mixed tool calls; expect 0 failed calls and 0 failed writes (SC-005); after the run, the card count equals the number of cards the writer inserted (the MCP side wrote nothing)
- [x] T032 [P] [US6] Write tests in `internal/mcpserver/robust_test.go`: unknown argument, wrong type and a 1 001-character query give tool errors and the next call still works; the type error lists the allowed types; 20 parallel calls from one client all get answers

### Implementation for User Story 6

- [x] T033 [US6] Fix any failure that T030–T032 find in `internal/mcpserver/` or `internal/app/mcp.go`; if all pass, record that in the task commit message

**Checkpoint**: The server is safe to run many times a day next to the daemon.

---

## Phase 9: Polish & Cross-Cutting Concerns

- [x] T034 [P] Add a size test in `internal/mcpserver/size_test.go`: 8 typical cards ("title up to 80 characters, summary up to 400 characters", mixed RU/EN) give a `search` text under 2 000 tokens by the estimate `runes/3` (FR-052, SC-004)
- [x] T035 [P] Add a benchmark `BenchmarkSearchTool10k` in `internal/mcpserver/bench_test.go` on 10 000 cards through the in-memory client; check p95 ≤ 100 ms (SC-001) and record the number in `specs/006-mcp-server/quickstart.md`; add a startup test that the first `tools/list` answer comes within 1 s (SC-003)
- [x] T036 [P] Write `docs/mcp-setup.md` with the Claude Code and Claude Desktop setup from `contracts/cli-mcp.md` §Agent setup and a short `profile.md` example; link it from `README.md` if a README exists
- [x] T037 [P] Update `docs/design/architecture.md` §State (feature 006 done, next 007) and add a note to `specs/002-daemon-runtime/contracts/cli.md` §`mcp` that `specs/006-mcp-server/contracts/cli-mcp.md` replaces the stub
- [x] T038 Run `graphify update .`, run `mise run check`, and walk through `specs/006-mcp-server/quickstart.md` sections 1–3 and 5; record the results in the task commit message

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories
- **US1 (Phase 3)**: depends on Phase 2 — the MVP
- **US2 (Phase 4)**: depends on Phase 2 (T002 and T003 from Setup for the profile)
- **US3 (Phase 5)**, **US4 (Phase 6)**: depend on Phase 2 only
- **US5 (Phase 7)**: depends on US2 (collector and `ReplaceProfileCards`)
- **US6 (Phase 8)**: depends on US1–US4 (it calls all tools)
- **Polish (Phase 9)**: depends on all stories

### Within Each User Story

- Test task first (red, with a compiling stub), then the implementation task (green)
- `internal/mcpserver/tools.go` is shared by T014, T022, T024, T026: run these in sequence

### Parallel Opportunities

- Setup: T002 and T003 in parallel after T001
- Foundational: T006, T009, T011 in parallel with T004/T005
- US2: T015, T016, T017 in parallel (different files)
- US6: T030, T031, T032 in parallel
- Polish: T034–T037 in parallel

## Parallel Example: User Story 2

```text
Task: "T015 Parse tests in internal/collector/profile/parse_test.go"
Task: "T016 Profile store tests in internal/store/profile_test.go"
Task: "T017 about_me tests in internal/mcpserver/aboutme_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (`search`).
3. Stop and validate: connect Claude Code (quickstart §4 steps 1–2) and ask a search question.

### Incremental Delivery

1. US1 → agents can search.
2. US2 → agents know who the user is (profile + projects).
3. US3 → full cards.
4. US4 → recent work by time.
5. US5 → profile edits arrive by themselves.
6. US6 → proof of safety; then Polish.
