# Data Model: Complete project list

**Feature**: `019-complete-project-list` | **Research**: [research.md](research.md)

No schema change. No migration. The feature reads the existing `projects` and `cards` tables
(`docs/design/schema.sql`).

## Project (existing table `projects`)

| Field | Use in this feature |
|-------|---------------------|
| `id` | Join key to `cards.project_id`. |
| `slug` | The value in the list and in the `project` filter parameter. `UNIQUE`; the store lower-cases it on insert (`EnsureProject`). |

Other fields (`name`, `namespace`, `local_path`, `repo_url`, `aliases`) are not used.

## Project list (derived, not stored)

The sorted, unique slugs of the projects that have at least one card in the `personal` namespace.

| Rule | Source |
|------|--------|
| A project is in the list only if at least one card has `cards.project_id = projects.id` and `cards.namespace = 'personal'`. | FR-001, Edge Cases |
| Sorted by slug, byte order (SQLite BINARY = Go `sort.Strings`). | FR-005 |
| No duplicates (`slug` is `UNIQUE`). | Edge Cases |
| Empty store → empty list. | Edge Cases |

### Go types

| Layer | Type | Notes |
|-------|------|-------|
| `internal/store` | `func (s *Store) ProjectsWithCards(ctx, namespace string) ([]string, error)` | Empty namespace means `personal`. Never returns `nil` on success: an empty slice. |
| `internal/apiproto` | `type ProjectList struct { Projects []string \`json:"projects"\` }` | Answer of `GET /projects`. |  |
| `internal/apiclient` | `func (c *Client) Projects(ctx) (apiproto.ProjectList, error)` | Calls `GET /projects`. |
| `internal/panel` | `Backend.Projects(ctx) (apiproto.ProjectList, error)` | New method of the panel backend interface. |
| `internal/tui` | `Backend.Projects(ctx) (apiproto.ProjectList, error)` | New method of the TUI backend interface. |

## Client list state

### Panel (`internal/panel`)

- `views.lastProjects []string` — the last list that `GET /projects` returned. A mutex guards it.
- A view's list = `projectsFrom(list, selected)`, where `list` is the answer of `GET /projects`,
  or on error `lastProjects` + the projects of the loaded cards.
- The template prints "all projects" first, then the list (FR-005).

### TUI (`internal/tui`)

| Event | Change of `Model.projects` |
|-------|----------------------------|
| Connect succeeds (`onStatus`) | Starts `projectsCmd`. |
| `projectsMsg` with no error | Replace with the answer. |
| `projectsMsg` with an error | No change; a connection error goes to `onConnLost`. |
| `card.created` event | Add the project of the event (any screen). |
| `dropped` event | Starts `projectsCmd` again. |
| Search answer, feed page | Add the projects of the cards (`addProjects`, as today). |
| Picker opens (`newPicker`) | Options = "all projects", then the list + the selected project of the screen, sorted (FR-005, FR-006). |
