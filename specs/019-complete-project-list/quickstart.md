# Quickstart: validate the complete project list

**Feature**: `019-complete-project-list` | **Contract**: [contracts/http-api.md](contracts/http-api.md)

## Prerequisites

1. Run `mise install`.
2. Run `mise run build`.

## Automated checks

1. Run `mise run test`. These tests must pass:
   - store: `ProjectsWithCards` with 12 projects where the newest 100 cards come from 4 projects
     returns all 12; a project with no card is not returned; an empty store returns `[]`.
   - api: `GET /projects` answers 200 with the sorted list, 401 without a token, 503 without a
     store; a perf test on 10 000 cards stays under the SC-003 budget.
   - panel: the feed page and the search page list all 12 projects (SC-001); a failed
     `Projects` call keeps the page and shows the known projects (FR-008).
   - tui: the picker lists "all projects" and 12 projects right after connect; a `card.created`
     event of a new project adds it; the selected project stays (FR-006).
2. Run `mise run check`. It must pass.

## Manual check against the live daemon

1. Start the daemon with a store that has cards of many projects.
2. Read the list. Replace `<port>` and `<token>` with the values from `run.json` and `api.token`:

   ```sh
   curl -s -H "Authorization: Bearer <token>" http://127.0.0.1:<port>/projects
   ```

   Expected: `{"projects":[...]}` with every project that has a card, sorted.
3. Open the panel feed page. Open the project filter. Expected: the same projects as in step 2,
   after "all projects".
4. Open the panel search page. Expected: the same filter list.
5. Start the TUI. Open the project picker on the search screen before any search. Expected:
   "all projects", then the projects of step 2.
6. Switch to the feed screen and open the picker. Expected: the same list.
7. Stop the daemon. Open the panel filter and the TUI picker again. Expected: both still show the
   known projects; no empty list.
