# Tasks: Complete project list in the TUI and the web panel

**Input**: Design documents from `/specs/019-complete-project-list/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/http-api.md, quickstart.md

**Tests**: Included. The constitution (VI) requires test-first for core logic. Write each test task
before its implementation task and see it fail first. A test task may add a compile stub (zero
values) of the API it tests, so the package builds.

**Organization**: Tasks are grouped by user story so each story can be built and tested alone.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: The user story of the task (US1, US2, US3)
- Each description names the exact file path

## Path Conventions

- Store: `internal/store/`; API: `internal/api/`, `internal/apiproto/`, `internal/apiclient/`
- Clients: `internal/panel/` (browser panel), `internal/tui/` (terminal UI)
- Contract: `specs/019-complete-project-list/contracts/http-api.md`
- Decisions: `specs/019-complete-project-list/research.md` (R1–R8)

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: The shared fixture of 12 projects (SC-001).

- [x] T001 Add the helper `SeedProjectSpread(t testing.TB, s *store.Store) (all []string, newest []string)` in `internal/store/storetest/storetest.go`: it creates cards for 12 projects (slugs `p01`…`p12`). The newest 100 cards (by `occurred_at`) belong only to `p01`…`p04`; each of `p05`…`p12` has 1–3 older cards. It also creates the project `empty` with no card. It returns the 12 sorted slugs and the 4 newest slugs. Use the existing `SeedCards`. Add a test in `internal/store/storetest/storetest_test.go` that checks the counts and that `CardPage(Limit: 100)` returns only `p01`…`p04`.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The store read, the endpoint `GET /projects` and the client method. Both clients need them.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T002 Write the failing tests for `ProjectsWithCards(ctx, namespace)` in `internal/store/projects_test.go`: on the T001 fixture it returns the 12 slugs "Sorted by slug, byte order"; the project `empty` "with no card" is not returned; an empty store returns an empty, non-nil slice; an empty namespace means `personal`; a card in another namespace does not add its project; it works on a store opened `ReadOnly`. Add a compile stub in `internal/store/projects.go`.
- [x] T003 Implement `func (s *Store) ProjectsWithCards(ctx context.Context, namespace string) ([]string, error)` in `internal/store/projects.go` with the query of research R2: `SELECT p.slug FROM projects p WHERE EXISTS (SELECT 1 FROM cards c WHERE c.project_id = p.id AND c.namespace = ?) ORDER BY p.slug`. Return `[]string{}` when no row. Wrap errors as `store: projects with cards: %w`. Make the T002 tests pass.
- [x] T004 [P] Add `type ProjectList struct { Projects []string \`json:"projects"\` }` with a doc comment ("answer of GET /projects") in `internal/apiproto/types.go`. Add a test in `internal/apiproto/types_test.go` that an empty `ProjectList{Projects: []string{}}` encodes as `{"projects":[]}`.
- [x] T005 Write the failing tests in `internal/api/projects_test.go` (contract `contracts/http-api.md`): `GET /projects` on the T001 fixture answers 200 with the 12 slugs in order; an empty store answers `{"projects":[]}` (never `null`); no token answers 401 `unauthorized`; a server without a store answers 503 `unavailable`; `POST /projects` answers 405 `method_not_allowed`; unknown query parameters are ignored. Follow the setup of `internal/api/cards_test.go`.
- [x] T006 Add the route `{"GET /projects", s.handleProjects}` to `Server.routes()` in `internal/api/server.go` and `handleProjects` in `internal/api/handlers_read.go`: `storeOrUnavailable`, then `s.deps.Store.ProjectsWithCards(ctx, personalNamespace)`; on error `writeError(w, apiproto.CodeInternal)`; on success write `apiproto.ProjectList` with a non-nil slice. Update `internal/api/testdata/*.golden.json` only if a golden file lists the routes. Make the T005 tests pass.
- [x] T007 Write the failing test in `internal/apiclient/projects_test.go`: `Client.Projects` calls `GET /projects` with the token and decodes the list; an API error 503 returns the typed API error of the other reads. Then add `func (c *Client) Projects(ctx context.Context) (apiproto.ProjectList, error)` in `internal/apiclient/client.go`, the same way as `Sources` (`c.getJSON(ctx, "/projects", nil, &out)`).
- [x] T008 [P] Add `/projects` to the endpoint list of FR-60 in `docs/prd.md` and to the read endpoints (the line `Read: GET /status, …`, originally in Russian) in `docs/design/architecture.md` (research R8). Do not change other text.

**Checkpoint**: `curl` with the token to `/projects` returns every project with a card. No client uses it yet.

---

## Phase 3: User Story 1 - See every project in the panel filters (Priority: P1) 🎯 MVP

**Goal**: The project filters of the panel feed page and search page list every project with a card.

**Independent Test**: With the fake backend holding the T001 data (12 projects, the newest 100 cards from 4), the feed page and the search page each render 12 `<option>` entries after "all projects".

- [x] T009 [US1] Add `Projects(ctx context.Context) (apiproto.ProjectList, error)` to the `Backend` interface and `apiBackend.Projects` (same pattern as `apiBackend.Sources`) in `internal/panel/backend.go`. Add `Projects` to every fake that implements `Backend`: `fakeBackend` in `internal/panel/helpers_test.go` (fields `ProjectsList []string`, `ProjectsErr error`, and `f.log("Projects")`), and the fakes in `internal/panel/integration_test.go` and `internal/panel/page_feed_test.go`.
- [x] T010 [US1] Write the failing tests in `internal/panel/page_feed_test.go` and `internal/panel/page_search_test.go`: with `ProjectsList` = 12 slugs and `Cards` returning only cards of 4 projects, the full feed page and the search page (with and without a query) render "all projects" first and then the 12 slugs in order (SC-001, FR-002, FR-003, FR-005); selecting `p09` and reloading shows only cards of `p09` (US1 scenario 3); the feed part request (htmx, not boosted) does not call `Projects`.
- [x] T011 [US1] Change `projectsFrom` in `internal/panel/feed.go` to `projectsFrom(list []string, cards []apiproto.ShortCard, extra ...string) []string` (sorted, unique, non-empty). Remove `projectsPageLimit`. In `feedView` (`internal/panel/page_feed.go`, full page only) and `searchView` (`internal/panel/page_search.go`) replace the call `Cards(Limit: projectsPageLimit)` with `Backend.Projects`, and build the list with `projectsFrom(list.Projects, loadedCards, selected)`. Keep the cache keys. Update `internal/panel/feed_test.go` for the new signature. Make the T010 tests pass.

**Checkpoint**: The panel filters are complete when the daemon answers. MVP is done.

---

## Phase 4: User Story 2 - See every project in the TUI picker (Priority: P1)

**Goal**: The TUI project picker on the search screen and the feed screen lists every project with a card, right after the start.

**Independent Test**: With the fake backend holding 12 projects (newest cards from 4), the picker opened right after connect, before any search, lists "all projects" and the 12 slugs in order; the feed picker has the same list.

- [x] T012 [US2] Add `Projects(ctx context.Context) (apiproto.ProjectList, error)` to the `Backend` interface and its implementation in `internal/tui/backend.go` (same pattern as `Cards`). Add `Projects` to the fake backend in `internal/tui/helpers_test.go` (fields for the list and the error, and a call counter).
- [x] T013 [US2] Write the failing tests in `internal/tui/model_test.go` and `internal/tui/search_test.go`: after a successful connect the model calls `Projects` (not `Cards` for the list); the search picker opened before any search lists "all projects" first and then the 12 slugs in alphabetical order (US2 scenario 1, FR-004, FR-005); the feed picker lists the same entries (US2 scenario 2); a second successful `projectsMsg` replaces the list (a slug that is gone is removed).
- [x] T014 [US2] In `internal/tui/model.go` replace `cardsMsg`/`cardsCmd` and the constant `projectsPage` with `projectsMsg{list apiproto.ProjectList; err error}` and `projectsCmd(b Backend)` (timeout `callTimeout`). `onStatus` starts `projectsCmd` in place of `cardsCmd`. On success set `m.projects` to a sorted copy of the answer. On an error keep `m.projects`; a non-`phaseError` error goes to `onConnLost`, as `cardsMsg` does now. Update tests that used `cardsMsg`. Make the T013 tests pass.

**Checkpoint**: Both P1 stories work; the TUI and the panel list every project when the daemon answers.

---

## Phase 5: User Story 3 - The list stays correct while the user works (Priority: P2)

**Goal**: The selected project stays; a new project appears without a restart; a failed read keeps the known projects (FR-006, FR-007, FR-008).

**Independent Test**: Open a client, select a project, then send `card.created` of a new project and fail the next list read: the new project and the selected project are listed; the list is not empty.

- [x] T015 [P] [US3] Write the failing panel tests in `internal/panel/page_feed_test.go` and `internal/panel/page_search_test.go` (FR-006, FR-008): a selected project that is not in `ProjectsList` is still listed and `selected`; when `Projects` fails after one success, the page renders its cards (no failed view, no stale banner from the list read) and the filter shows the last good list plus the projects of the loaded cards; when `Projects` fails with no earlier success, the filter shows the projects of the loaded cards and the selected project, never an empty list when cards are loaded.
- [x] T016 [US3] Add `lastProjects []string` with a mutex to `views` in `internal/panel/views.go` and a helper `projectList(ctx) ([]string, bool)` that calls `Backend.Projects`, stores a copy on success and returns the last good list on error (research R4). Use it in `feedView` and `searchView`: a `Projects` error does not fail the view. Make the T015 tests pass.
- [x] T017 [P] [US3] In `internal/panel/web/static/live.js`, on `card.created` with a non-empty `project` string: for each `select[name=project]`, if no `<option>` has that value, create one with `option.value = project` and `option.textContent = project` (no `innerHTML`) and insert it at its sorted position after the first entry "all projects" (research R5, FR-007). Add a test in `internal/panel/nojs_test.go` or a new `internal/panel/livejs_test.go` that checks the embedded `live.js` uses `textContent` and not `innerHTML` for the option (the same style as the existing static checks).
- [x] T018 [P] [US3] Write the failing TUI tests in `internal/tui/search_test.go`, `internal/tui/feed_test.go` and `internal/tui/events_test.go`: a `card.created` event of a new project adds it to the picker on the search screen also when the feed was never opened (US3 scenario 2, FR-007); a `dropped` event starts `projectsCmd`; the selected project of the screen stays in the picker when the refreshed list does not contain it (US3 scenario 1, FR-006); a failed `projectsMsg` keeps the earlier list and the projects of loaded search hits (FR-008); a store with no project gives a picker with only "all projects" (Edge Cases); a project name with control characters is shown sanitized in the picker.
- [x] T019 [US3] Implement the TUI rules of research R6: in `internal/tui/events.go` the `card.created` branch adds the event project to `m.projects` for every screen (keep `onFeedCardCreated` for the feed), and the `dropped` branch adds `projectsCmd(m.backend)` to the commands; in `internal/tui/search.go` `newPicker` adds the selected project of the current screen (`m.search.project` or `m.feed.project`) when it is missing, then sorts. Make the T018 tests pass.

**Checkpoint**: All user stories work and recover from errors.

---

## Phase 6: Polish & Cross-Cutting Concerns

**Purpose**: Performance, scope guard, docs and the gate.

- [x] T020 [P] Add a perf test for `GET /projects` in `internal/api/perf_test.go`: on the seeded store of `perfCards` (10 000) cards, the p95 of the round trip stays under 200 ms (SC-003). Use the same helpers and skip rules as the search perf test.
- [x] T021 [P] Add a scope guard test in `internal/api/projects_test.go` (FR-011): the answer of `GET /cards?limit=100` and `GET /search` on the T001 fixture is the same before and after a call to `GET /projects`, and `internal/mcpserver` has no reference to `ProjectsWithCards` (check with a source scan in the test, like the existing arch tests).
- [x] T022 Run the steps of `specs/019-complete-project-list/quickstart.md` ("Automated checks"). Run `mise run check` and fix all findings. Run `graphify update .`.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Phase 1 (T001 fixture). Blocks all stories.
- **US1 (Phase 3)** and **US2 (Phase 4)**: depend on Phase 2 only. They touch different packages (`panel`, `tui`) and can run in either order.
- **US3 (Phase 5)**: panel tasks (T015–T017) depend on US1; TUI tasks (T018–T019) depend on US2.
- **Polish (Phase 6)**: depends on all stories.

### Within Each Phase

- T002 → T003; T005 → T006 (needs T003, T004); T007 needs T004 and T006.
- T009 → T010 → T011.
- T012 → T013 → T014.
- T015 → T016; T018 → T019.

### Parallel Opportunities

- T004 and T008 run in parallel with T002/T003.
- After Phase 2, Phase 3 (panel) and Phase 4 (TUI) can run in parallel.
- In Phase 5, T017 (live.js) runs in parallel with T015/T016; T018 runs in parallel with the panel tasks.
- T020 and T021 run in parallel.

## Parallel Example: Phase 5

```text
Task: "T015 [US3] Write the failing panel tests for the selected project and the fallback"
Task: "T017 [US3] Add the missing <option> on card.created in internal/panel/web/static/live.js"
Task: "T018 [US3] Write the failing TUI tests for events, the selected project and the fallback"
```

## Implementation Strategy

### MVP First (User Story 1)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (panel filters).
3. Stop and validate: the panel feed and search filters list all 12 fixture projects.

### Incremental Delivery

1. Setup + Foundational → the endpoint works.
2. US1 → the panel is complete (MVP).
3. US2 → the TUI is complete.
4. US3 → selected project, new projects and error fallback.
5. Polish → perf, scope guard, `mise run check`.
