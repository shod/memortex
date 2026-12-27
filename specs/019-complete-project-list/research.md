# Research: Complete project list in the TUI and the web panel

**Feature**: `019-complete-project-list` | **Spec**: [spec.md](spec.md)

The Technical Context of [plan.md](plan.md) has no open unknowns. This file records the design
decisions and the alternatives.

## R1. Source of the list: a new read endpoint `GET /projects`

- **Decision**: Add `GET /projects` to the local API. It returns the slugs of all projects that
  have at least one card in the `personal` namespace, sorted by slug. The TUI and the panel read
  it through `apiclient`.
- **Rationale**: FR-001 and FR-010 need one read that the clients get through the local API. The
  read handlers already serve only the `personal` namespace (`internal/api/handlers_read.go`,
  `personalNamespace`), so the new read uses the same rule. A separate endpoint keeps FR-011:
  the paging of `/cards` and the answer of `/search` do not change.
- **Alternatives considered**:
  - Add a `projects` field to the answer of `GET /cards`: it mixes a list with a page of cards and
    changes an existing contract (FR-011).
  - Add the list to `GET /status`: the tray reads `/status` often; the list is not status data.
  - Read more card pages in the clients until all projects are found: slow on a large store and
    still incomplete (SC-001, SC-003).

## R2. Store query: `EXISTS` over `projects`

- **Decision**: A new store method `ProjectsWithCards(ctx, namespace)` runs:

  ```sql
  SELECT p.slug FROM projects p
   WHERE EXISTS (SELECT 1 FROM cards c WHERE c.project_id = p.id AND c.namespace = ?)
   ORDER BY p.slug
  ```

- **Rationale**: The `projects` table is small (hundreds of rows at most, spec Assumptions). Each
  `EXISTS` probe uses `idx_cards_project (project_id, occurred_at DESC)` and stops at the first
  card. On 10 000 cards the query takes a few milliseconds, far below SC-003 (200 ms). A project
  with no card (all cards removed) is not in the answer (spec Edge Cases). `slug` is `UNIQUE`, so
  the answer has no duplicates. `ORDER BY p.slug` uses the BINARY collation, which gives the same
  order as Go `sort.Strings`.
- **Alternatives considered**:
  - `SELECT DISTINCT p.slug FROM cards c JOIN projects p ...`: it reads every card row of the
    namespace; slower as the store grows.
  - A cached list in the daemon, refreshed on `card.created`: more state and more code for no
    measurable gain (Principle VIII).

## R3. Answer shape: a list of slugs

- **Decision**: `{"projects": ["alpha", "beta"]}` — type `apiproto.ProjectList{Projects []string}`.
  An empty store gives `{"projects": []}`, never `null`.
- **Rationale**: Both clients need only the slug: the filters send the slug as the `project`
  parameter (spec Key Entities). The same pattern as `SourceList` keeps the answer an object, so a
  later field does not break clients.
- **Alternatives considered**: objects with slug, name and card count — no current use
  (Principle VIII: no abstraction without a second real use).

## R4. Panel: read the list on each full page, fall back on error

- **Decision**: `feedView` (full page only) and `searchView` call `Backend.Projects` in place of
  the extra `Cards(Limit: 100)` call. The result goes through `projectsFrom(list, extra...)`, which
  adds the selected project (FR-006) and sorts. When `Projects` fails, the view does not fail:
  it uses the last good list that `views` keeps in memory, merged with the projects of the loaded
  cards and the selected project (FR-008). With no last good list, it uses only the loaded cards,
  as today.
- **Rationale**: Today a failed list read fails the whole view. FR-008 says the client keeps
  working. The cards are the main content; the list is secondary.
- **Alternatives considered**: fail the view and use the stale page cache — it hides fresh cards
  when only the list read fails.

## R5. Panel: a new project during an open page

- **Decision**: `live.js` handles `card.created`: when the event has a project that the
  `select[name=project]` elements do not list, it inserts a new `<option>` at its sorted position.
  It sets `value` and `textContent` only (no HTML), so a strange name stays safe.
- **Rationale**: FR-007 and SC-004 need the new project in the filter of an open page without a
  reload. The panel already forwards `card.created` with the `project` field to the browser
  (`internal/panel/hub.go`). A full page load also reads `GET /projects` again (R4).
- **Alternatives considered**: reload the whole filter form through htmx on each event — a server
  round trip for each new card; most cards belong to known projects.

## R6. TUI: load on connect, merge on events, reload after lost events

- **Decision**:
  - `projectsCmd` replaces `cardsCmd`. It runs on each successful connect (`onStatus`), as
    `cardsCmd` does now. A success **replaces** `Model.projects` with the answer.
  - A failure keeps the projects the model already has; a connection error goes to the usual
    `onConnLost` path (FR-008).
  - Every `card.created` event adds its project to `Model.projects`, also when the feed screen was
    never opened (FR-007).
  - A `dropped` event (lost events) starts `projectsCmd` again.
  - `newPicker` adds the selected project of its screen when the list does not have it (FR-006).
  - Search answers and feed pages still merge their projects (`addProjects`), so the list is never
    shorter than what the screen shows.
- **Rationale**: The picker opens in the same `Update`; a request on each open adds latency and a
  list that changes under the cursor. Connect + events + lost-events reload covers FR-007 with no
  polling.
- **Alternatives considered**: read `GET /projects` each time the picker opens — the list arrives
  after the picker is drawn; extra code for the race.

## R7. Access check and limits

- **Decision**: `GET /projects` goes through the same middleware as the other reads: token,
  `Host`/`Origin` checks, request log, write deadline (FR-009). It takes no query parameters;
  unknown parameters are ignored, as on `/sources`.
- **Rationale**: One route in `Server.routes()` gets the full chain with no extra code.

## R8. Documents in the same change

- **Decision**: Add `/projects` to the endpoint list of FR-60 in `docs/prd.md` and to the read
  endpoints in `docs/design/architecture.md` (spec Assumptions). Do not edit old specs.
