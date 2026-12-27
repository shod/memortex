---

description: "Task list for feature 015 Automatic Projects"
---

# Tasks: Automatic Projects

**Input**: Design documents from `specs/015-auto-projects/`

**Prerequisites**: plan.md, spec.md, research.md (R1–R10), data-model.md, contracts/
(backfill-projects-cli.md), quickstart.md

**Tests**: Required. Constitution VI: the slug function, the project lookup and the backfill are
core logic and go test-first. Write each test task first and make sure it fails before its
implementation task. When a test task needs API that does not exist yet, add a compiling stub in
the same task (bodies return zero values or `errors.New("not implemented")`), so the pre-commit
lint passes with red tests. One commit per task; commit scopes are lower-case (`feat(t003): ...`).

**Secret scanner rule**: Never write a sample token as one string literal in a Go, JSON or Markdown
file. Build it at run time from parts; copy the builder pattern of
`internal/collector/claudecode/secrets_test.go` (`secretToken`). `betterleaks` runs in the
pre-commit hook and in CI.

**No schema change** (research R6): do not add a migration file.

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US3)

## Path Conventions

- Store: `internal/store/` (leaf layer; `collector` and `app` may import it)
- Collector: `internal/collector/claudecode/`
- CLI: `internal/app/`
- Fixtures: `internal/store/testdata/`
- No change to `.go-arch-lint.yml`

---

## Phase 1: Setup

**Purpose**: Shared test data

- [x] T001 [P] Create the fixture `internal/store/testdata/project_cwds.json`: a JSON array of objects `{"cwd","home","slug","name","ok"}` with these cases (research R1, spec Edge Cases): `C:\Projects\Tripbot` → slug `tripbot`, name `Tripbot`; `c:\projects\tripbot\` (trailing separator); `C:/Projects/tripbot` (mixed separators); `D:\Work\tripbot` (other place, same slug); `C:\Projects\tripbot\web` → `web`; `/home/alex/Scribe` (POSIX) → `scribe`; `C:\Projects\my app.v2` (space and dot kept); a non-Latin folder name; `C:\` and `C:` (drive root, `ok=false`); `\\server\share` (UNC root, `ok=false`); the home folder `C:\Users\alex` with `home` = `C:\Users\alex` and with `home` = `c:\users\alex\` (`ok=false`); empty string and spaces only (`ok=false`); `.` and `..` (`ok=false`); a last part that holds the mask marker `[REDACTED:token]` (`ok=false`). Do not write any real token

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The pure slug function and the find-or-create method. Both stories need them.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete

- [x] T002 Write the tests for the slug function in `internal/store/projectslug_test.go`, driven by `testdata/project_cwds.json`: `ProjectFromCwd(cwd, home string) (slug, name string, ok bool)` must give the fixture result for every case. Also test that the result is the same for `C:\Projects\Tripbot`, `c:\projects\tripbot` and `C:/Projects/Tripbot/` (FR-003). Add the compiling stub `internal/store/projectslug.go` with the exported `ProjectFromCwd` that returns `"", "", false`. Tests fail (red)
- [x] T003 Implement `ProjectFromCwd` in `internal/store/projectslug.go` per research R1: trim spaces; empty → `ok=false`; detect Windows style (drive letter, UNC, or a backslash); for Windows replace `/` with `\`; trim trailing separators; split at the last separator; `name` is the last part, `slug` is `strings.ToLower(name)`. `ok=false` when the last part is empty, `.`, `..`, a drive (`C:`), when the whole path equals `home` (compare in lower case, separators normalized), or when the name contains `[REDACTED:` (research R3). `slug` and `name` are never empty when `ok=true`. T002 tests pass (green)
- [x] T004 [P] Write the tests for `EnsureProject` in `internal/store/projects_test.go`: it returns the ID of a new project (name and `local_path` stored, namespace `personal`); a second call with the same slug returns the same ID and does NOT change `name` or `local_path` (research R9, spec Assumptions); two goroutines that call it with the same slug get the same ID and the table has one row; an empty slug or an empty name returns `ErrInvalidProject` (data-model: "`slug` and `name` are not empty"); a `ReadOnly` store returns `ErrReadOnly`; a slug that differs only by case from an existing one is not accepted as new (the caller passes the lower-case slug; the test documents it). Add the compiling stub `func (s *Store) EnsureProject(ctx context.Context, p Project) (int64, error)` in `internal/store/projects.go` that returns `0, errors.New("not implemented")`. Tests fail (red)
- [x] T005 Implement `EnsureProject` in `internal/store/projects.go` per research R9: validate like `UpsertProject` (`ErrInvalidProject` for an empty slug or name, `ErrReadOnly` for a read-only store, namespace default `personal`); run `INSERT INTO projects(slug, name, namespace, local_path, ...) ... ON CONFLICT(slug) DO NOTHING`, then `SELECT id FROM projects WHERE slug = ?`; never update an existing row. Keep `UpsertProject` as it is. T004 tests pass (green)

**Checkpoint**: Foundation ready — both user stories can start.

---

## Phase 3: User Story 1 - New sessions get a project (Priority: P1) 🎯 MVP

**Goal**: The collector finds or creates the project of every new session and links the item.

**Independent Test**: Collect a session fixture with cwd `C:\Projects\Tripbot`: one project `tripbot`
exists, the item points to it. A second session from `c:\projects\tripbot` and a third from
`D:\Work\tripbot` add no project. A session from the home folder, a drive root or an empty cwd has
no project.

### Tests for User Story 1 ⚠️

- [x] T006 [US1] Write the tests for the lookup in `internal/collector/claudecode/project_test.go`: `(*Collector).resolveProject(ctx, run *runState, cwd string) (*int64, error)` must (a) create project `tripbot` for `C:\Projects\Tripbot` with name `Tripbot` and `local_path` = the redacted cwd; (b) return the same ID for `c:\projects\tripbot` and for `D:\Work\tripbot` and create no second row; (c) give `web` (a new project) for `C:\Projects\tripbot\web` even when `tripbot` exists (research R2, no prefix match); (d) return `nil, nil` for an empty cwd, a drive root and the home folder (home comes from `Options.Getenv`: `USERPROFILE`, then `HOME`); (e) store no secret: a cwd whose last folder holds a token built at run time (see the Secret scanner rule) gives `nil, nil` or a masked name, never the token in `projects`, and no log line holds it (FR-011, SC-005); (f) fill the run map so the second call for the same slug makes no store write. Add the compiling stub `resolveProject` and the field `slugs map[string]int64` in `runState` (`internal/collector/claudecode/project.go`, `collector.go`); the stub returns `nil, errors.New("not implemented")`. Tests fail (red)

### Implementation for User Story 1

- [x] T007 [US1] Implement `resolveProject` in `internal/collector/claudecode/project.go` per research R2 and R3: redact the cwd first with `redact.Default().Redact(cwd).Text`; call `store.ProjectFromCwd(redacted, home)`; if `!ok` return `nil, nil`; look up the slug in `run.slugs`; on a miss call `EnsureProject` with `Project{Slug, Name, LocalPath: redacted}` and store the ID in `run.slugs`. Fill `run.slugs` from `ListProjects` in `loadRun` (`internal/collector/claudecode/collector.go`; the slug of each row is its key). A store error is returned, not hidden. T006 tests pass (green)
- [x] T008 [US1] Wire it into the collector: in `internal/collector/claudecode/build.go` and its caller, resolve the project before `buildItem` and set `it.ProjectID` from the result; an item that already has a project (`old.ProjectID != nil`) keeps it (research R10); replace the old `matchProject` call. Remove `matchProject` and its tests when nothing uses them (the `unused` linter must pass). Fix the existing tests that rely on the old `local_path` prefix match (`internal/collector/claudecode/collector_test.go` around the `UpsertProject(... LocalPath: fixtureCwd)` calls) so they use the slug rule. Run `mise run test`; the whole collector suite passes
- [x] T009 [US1] Add an end-to-end test in `internal/collector/claudecode/collector_test.go` (or a new `project_e2e_test.go`): collect fixture sessions for `C:\Projects\Tripbot`, `c:\projects\tripbot`, `D:\Work\tripbot`, `C:\Projects\tripbot\web`, the home folder and a drive root; expect two projects (`tripbot`, `web`), 3 items on `tripbot`, 1 on `web`, 2 without a project; then run the card step on one item (`ApplyCardResult` in `internal/store`) and expect the card to hold the same `project_id` as its item (FR-005)

**Checkpoint**: New sessions get projects. This is the MVP.

---

## Phase 4: User Story 2 - Old data gets projects (Priority: P1)

**Goal**: One command links the data already in the database.

**Independent Test**: Run `memortex backfill-projects` on a copy of a database whose items all
have `project_id IS NULL`: projects exist for each slug, items and cards are linked, a backup file
exists, a second run changes 0 rows.

### Tests for User Story 2 ⚠️

- [x] T010 [US2] Write the tests for the store backfill in `internal/store/backfill_projects_test.go`: `(*Store).BackfillProjects(ctx, opts BackfillOptions) (BackfillReport, error)` with `BackfillOptions{Home string; DryRun bool; Now func() time.Time}` and `BackfillReport{ProjectsCreated, ItemsLinked, CardsLinked, ItemsSkipped int; BackupPath string}`. Cases: (a) items with `meta_json` cwd values from `testdata/project_cwds.json` get one project per slug and the right `project_id`; the name and path come from the oldest `started_at` item of the slug (research R8); (b) cards of linked items get the item project; (c) a card or item that already has a project is not changed (FR-009), including a card whose project differs from its item; (d) items with no cwd, an empty cwd, an unusable cwd or `meta_json.cwd_excluded = "true"` (spec FR-004) stay `NULL` and are counted in `ItemsSkipped`; (e) the second run returns all zeros, `BackupPath == ""`, and writes nothing (SC-002); (f) `DryRun` returns the same counts and changes nothing and makes no backup; (g) the backup file `<db>.pre-projects.<UTC yyyymmddThhmmss>.bak` exists and holds the old state before the first change (R7); (h) when the backup fails (read-only target folder or a failing `VACUUM INTO`), the call returns an error and the tables are unchanged; (i) after 4 runs that each have work to do, only the 3 newest `.pre-projects.` copies stay, and `.v<N>.` migration backups are untouched; (j) a failure in the middle of the transaction leaves no half state. Add the compiling stub `internal/store/backfill_projects.go` with the types and a method that returns `BackfillReport{}, errors.New("not implemented")`. Tests fail (red)
- [x] T011 [P] [US2] Write the tests for the command in `internal/app/backfill_test.go`: `backfill-projects` is listed in help; `--dry-run` and `--json` flags parse; text output has the five lines of `contracts/backfill-projects-cli.md` (projects created, items linked, cards linked, items skipped, backup `none` when no backup); `--json` output has the keys `projects_created`, `items_linked`, `cards_linked`, `items_skipped`, `backup`, `dry_run`; when the single-instance lock is held the command prints `the daemon is running; stop it first` to stderr and returns `ExitAlreadyRunning`; output holds no folder path. Add the compiling stub `internal/app/backfill.go` with `backfillProjectsCommand` that returns `ExitFailure`. Tests fail (red)

### Implementation for User Story 2

- [x] T012 [US2] Implement `BackfillProjects` in `internal/store/backfill_projects.go` per research R7 and R8: count the work first; if a real run has work, write the copy with `VACUUM INTO` to `<db>.pre-projects.<stamp>.bak` (stamp layout `20060102T150405`, same folder as the database; in-memory database: no copy) and stop with an error if it fails; then in ONE transaction read items with `project_id IS NULL` ordered by `started_at`, skip items whose `meta_json.cwd_excluded` is `"true"` (count them in `ItemsSkipped`, spec FR-004); derive `(slug, name)` with `ProjectFromCwd(cwd, opts.Home)` from `meta_json.cwd`, create projects like `EnsureProject` does, run `UPDATE items SET project_id = ? WHERE id = ? AND project_id IS NULL`, then `UPDATE cards SET project_id = (SELECT project_id FROM items WHERE items.id = cards.item_id) WHERE project_id IS NULL AND item_id IN (SELECT id FROM items WHERE project_id IS NOT NULL)`; keep the newest 3 `.pre-projects.` copies (separate glob from `rotateBackups`). `DryRun` does the reads and counts and rolls back. T010 tests pass (green)
- [x] T013 [US2] Implement `backfillProjectsCommand` in `internal/app/backfill.go` and register it in `commands()` in `internal/app/cli.go` (`name: "backfill-projects"`, `usage: "backfill-projects [--dry-run] [--json]"`, `needsConfig: true`, flags `dry-run`, `json`): take the lock with `platform.AcquireLock(config.LockPath(dataDir))`; on `platform.ErrLocked` print `the daemon is running; stop it first` and return `ExitAlreadyRunning`; open the store `ReadWrite`; get the home folder from `os.UserHomeDir()` (an error means an empty home); call `BackfillProjects`; print the report; release the lock. The output holds counts and the backup path only. T011 tests pass (green)
- [x] T014 [US2] Add an end-to-end test in `internal/app/backfill_test.go`: build a database with items for 23 different cwd values (some with different case or place but the same slug; one with no cwd) and cards for each item, all without a project; run the command; expect the projects count equals the number of different slugs and not more than 23 (SC-001), every item with a usable cwd linked, every card linked to the project of its item, one `.pre-projects.` file; run again and expect zeros and no new file

**Checkpoint**: Old data is linked. Stories 1 and 2 work on their own.

---

## Phase 5: User Story 3 - Search by project works (Priority: P2)

**Goal**: The project filter returns the right cards in search, `recent` and the API.

**Independent Test**: After the backfill, a search with project `scribe` returns only cards from
`scribe` sessions.

- [x] T015 [US3] Add a test in `internal/app/backfill_test.go` (or `internal/app/backfill_search_test.go`): after the backfill of T014, `search` with project `scribe` returns only cards whose item cwd slug is `scribe` and no card of another project (SC-004); the same query for a project with no cards returns none; `store` project filters used by MCP `recent(project)` return the same set. Then change the project of one card (SQL update in the test) and expect the next search to use the new project, not the old one (US3 scenario 2). If a test fails because the search side reads a stale value, fix that code in the same task. The FTS index needs no rebuild (research R5); the test proves it

**Checkpoint**: All three stories work.

---

## Phase 6: Polish & Cross-Cutting Concerns

- [x] T016 [P] Update the docs: add the `backfill-projects` command to `README.md` (where the other `memortex` commands are listed) and describe the slug rule in `docs/design/architecture.md` (one short paragraph, no copy of the spec). Add one line to `specs/004-claude-code-collector/research.md` R12: `Superseded for items by specs/015-auto-projects/research.md R2`. Do not edit `docs/prd.md` or `docs/intent.md` (if a conflict appears, stop and ask)
- [x] T017 Run the manual checks of `quickstart.md` sections 2–4 on a COPY of the real database (stop the daemon, copy `memortex.db` to a scratch folder, run the command with `--data-dir` pointing to it). Confirm: dry run counts, real run, second run zeros, a search by project, and that no secret is in `projects.local_path`. Never run the first backfill on the live database before this check passes. Write the result in `specs/015-auto-projects/checklists/manual-check.md`
- [x] T018 Run `mise run check` and fix all findings without disabling any rule. Run `graphify update .` so the knowledge graph holds the new files

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → Phase 3 and Phase 4 (both need only Phase 2) → Phase 5 → Phase 6.
- Phase 5 (T015) needs T014 (backfill data) and T008 (collector).
- Within a pair, the test task comes first and the implementation task second:
  T002→T003, T004→T005, T006→T007→T008→T009, T010→T012, T011→T013→T014.
- T004 does not depend on T002/T003 (different file) and may run in parallel with them.
- T011 does not depend on T010 (different package) and may run in parallel with it.
- T001 and T016 touch files nobody else touches and are [P].
- Phase 3 and Phase 4 touch different packages (`collector` and `app`/`store`), but both add code
  to `internal/store`; if two agents work at once, split by file as listed.

### Parallel example

```text
After T005:
  Agent A: T006 → T007 → T008 → T009        (collector)
  Agent B: T010 → T012 → T013 → T014        (store + app)
T011 can start together with T010.
```

## Implementation Strategy

1. **MVP**: Phases 1–3 (T001–T009). New sessions get projects. Search by project starts to work for new data.
2. **Increment 2**: Phase 4 (T010–T014). Old data is linked. Do T017 on a copy before the live run.
3. **Increment 3**: Phase 5 and Phase 6. The final proof and the docs.

Do not run the backfill on the live database until T017 passes.
