# Research: Automatic Projects

No `NEEDS CLARIFICATION` remained in the spec. The points below are design choices.

## R1. Slug function

- **Decision**: `ProjectFromCwd(cwd, home string) (slug, name string, ok bool)` in `internal/store`.
  Steps: trim spaces; return `ok=false` if empty; detect Windows path style (drive letter, UNC, or
  a backslash); replace `/` with `\` for Windows paths; trim trailing separators; split at the
  last separator; `name` is that last part; `slug` is `strings.ToLower(name)`.
  `ok=false` also when the last part is empty, `.`, `..`, a drive (`C:`), a UNC root
  (`\\server\share`, no folder below the share), or when the full path
  equals `home` (compared in lower case, separators normalized).
- **Rationale**: Pure and easy to test with tables. The same function serves the collector and the
  backfill. The collector already has `normPath` and `isWindowsPath`; the logic is the same, but
  `store` is a leaf layer and cannot import `collector`.
- **Alternatives**: Put it in `collector/claudecode` and copy it in the backfill — rejected: two
  copies drift. A new package `internal/project` — rejected: needs a new layer in
  `.go-arch-lint.yml` for 40 lines.

## R2. Identity is the slug, not the path

- **Decision**: The collector resolves a project in this order: derive slug from the cwd; if the
  run state has a project with that slug, use it; otherwise `EnsureProject` creates it and the
  run state remembers it. The old `matchProject` (longest `local_path` prefix, feature 004 R12)
  is no longer used for items. A session in an excluded folder (`cwd_excluded`) gets no project
  (spec FR-004); the collector does not call the lookup for it.
- **Rationale**: With prefix matching, a session in `C:\Projects\tripbot\web` would go to
  `tripbot` after `tripbot` exists, but to `web` before it exists. The result would depend on the
  order of sessions. The spec says: sub-folder = own project, same slug = same project.
- **Risk**: A manually created project whose slug differs from its folder name no longer gets
  sessions by path. There is no such project today (0 rows). **Needs a human decision** before
  `/speckit-implement`: accept this, or keep the prefix match for projects that have a path and a
  different slug.
- **Alternatives**: Keep prefix match first — rejected: order dependence. Store many paths per
  project — rejected: out of scope (no aliases here).

## R3. Redaction before slug

- **Decision**: Run the cwd through `redact.Default().Redact(cwd).Text` first, then derive slug
  and name from the result. The stored `local_path` is the redacted value too.
- **Rationale**: Constitution II and FR-011. The current code keeps `rawCwd` in memory only; it
  must not reach the database. A masked folder name gives a slug like `[redacted]`; this is
  acceptable and rare. If the redacted name contains the mask marker, treat the cwd as unusable
  (`ok=false`) so no project is named after a mask.
- **Alternatives**: Slug from the raw value — rejected: a secret in a folder name would be stored.

## R4. Backfill is a daemon command that needs the daemon stopped

- **Decision**: `memortex backfill-projects [--dry-run]`. It takes the single-instance lock
  like `run` does; if the daemon holds the lock it prints "stop the daemon first" and exits with
  the existing "already running" code. It opens the store read-write, runs `BackfillProjects`,
  prints the report.
- **Rationale**: Constitution IV allows one writer. The lock is the existing mechanism. The user
  asked for one explicit action with a report (FR-006, FR-008).
- **Alternatives**: Run it on every daemon start — rejected for now: hidden writes, and no report
  for the user. It can be added later because the function is idempotent. A new API endpoint —
  rejected: the API is read-mostly and the tray and panel have no need.

## R5. Search index

- **Decision**: No rebuild. `cards_fts` indexes title, keywords, questions, summary, atoms_text.
  The project is joined from `projects` at query time (`search.sql`, `candidates.go`).
- **Rationale**: FR-010 holds as soon as `cards.project_id` is set. The spec wording stays valid
  if an index later stores the project.

## R6. No schema migration

- **Decision**: Use the existing columns. The backfill is code, not SQL in a migration.
- **Rationale**: The slug rule (last segment for both path styles, lower case, home and root
  checks, redaction) is not practical in SQL. A migration also has no home folder value and no
  report. The existing migration backup (`VACUUM INTO`) shows the way for the copy (R7).

## R7. Backup before backfill

- **Decision**: Before the first write, copy the database with `VACUUM INTO` to
  `<db>.pre-projects.<UTC yyyymmddThhmmss>.bak` in the database folder. If the copy fails, return
  the error and change nothing. If nothing needs to change (nothing without a project), skip the
  copy. Keep the last 3 such copies.
- **Rationale**: FR-007. A different name keeps it outside the rotation of migration backups
  (`.v<N>.` files), so it cannot delete them.
- **Alternatives**: Reuse `backupBeforeUpgrade` — rejected: its file name carries the schema
  version and its rotation is tied to that.

## R8. Backfill algorithm

- **Decision**: One transaction.
  1. Read items with `project_id IS NULL` and their `meta_json` `cwd`.
  2. For each, derive `(slug, name)` (R1; the stored cwd is already redacted).
  3. `EnsureProject` per slug, first folder seen (oldest `started_at`) gives name and path.
  4. `UPDATE items SET project_id = ? WHERE id = ? AND project_id IS NULL`.
  5. `UPDATE cards SET project_id = (SELECT project_id FROM items WHERE items.id = cards.item_id)
     WHERE project_id IS NULL AND item_id IN (items with a project)`.
  6. Return the report: projects created, items linked, cards linked, items skipped.
- **Rationale**: The conditions `IS NULL` give FR-009 and idempotency (SC-002). One transaction
  means a stop in the middle leaves no half state.
- **Note**: Cards that got a project from the LLM hint stay as they are (FR-009).

## R9. Concurrent creation

- **Decision**: `EnsureProject` uses `INSERT ... ON CONFLICT(slug) DO NOTHING` then `SELECT id`.
  It never overwrites name or path (unlike `UpsertProject`).
- **Rationale**: Edge case "two sessions at once", and the "name keeps the first folder" rule.

## R10. Sessions that change folder later

- **Decision**: Not handled here. An item that already has a project keeps it (the collector
  already copies `old.ProjectID`). An item without one gets the project on its next rebuild.
- **Rationale**: Small scope. The backfill covers the old data; new sessions get the project at
  first sight.
