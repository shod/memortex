---

description: "Task list for feature 016 Worktree Projects"
---

# Tasks: Worktree Projects

**Input**: Design documents from `specs/016-worktree-projects/`

**Prerequisites**: plan.md, spec.md, research.md (R1–R9), data-model.md, contracts/
(project-rule.md, worktree-roots-config.md), quickstart.md

**Tests**: Required. Constitution VI: the project rule and the config validation are core logic and
go test-first. Write each test task first and make sure it fails before its implementation task.
When a test task needs API that does not exist yet, add a compiling stub in the same task (bodies
return zero values), so the pre-commit lint passes with red tests. One commit per task; commit scopes
are lower-case (`feat(t005): ...`).

**Secret scanner rule**: Never write a sample token as one string literal in a Go, JSON or Markdown
file. Build it at run time from parts; copy the builder pattern of
`internal/collector/claudecode/secrets_test.go` (`secretToken`). `betterleaks` runs in the
pre-commit hook and in CI. A fixed marker text such as `[REDACTED:high_entropy]` is not a secret and
may stay a literal.

**No schema change**: do not add a migration file. **No new package, no new module**, no change to
`.go-arch-lint.yml` (research R9).

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green
(red tests are allowed only in a test task that its next implementation task makes green).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US3)

## Path Conventions

- Rule: `internal/store/projectslug.go`; fixtures in `internal/store/testdata/`
- Backfill: `internal/store/backfill_projects.go`
- Config: `internal/config/config.go`
- Collector: `internal/collector/claudecode/`
- Wiring and CLI: `internal/app/`

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Test data for the built-in worktree layouts.

- [x] T001 Create the fixture `internal/store/testdata/worktree_cwds.json` with the rows of the table in `specs/016-worktree-projects/contracts/project-rule.md` that have no roots (the Claude Code, herdr, edge and non-worktree rows). Use the fields `cwd`, `home`, `roots` (list, empty here), `slug`, `name`, `path`, `ok`. Use home `C:\Users\alex` unless the table names another home. Do not add the rows with roots: T008 adds them.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The new rule signature and one wiring point in `app`, with the 015 behavior unchanged.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T002 Change the signature of `ProjectFromCwd` in `internal/store/projectslug.go` to `ProjectFromCwd(cwd string, rules ProjectRules) (ProjectRef, bool)` (research R1, data-model.md). Add `type ProjectRules struct { Home string; WorktreeRoots []string }` and `type ProjectRef struct { Slug, Name, Path string }`. Keep the 015 last-folder rule as the only rule for now; `Path` is the trimmed cwd; on `ok = false` all fields are empty. In the same task update every caller and test: `internal/store/projectslug_test.go` (015 fixture keeps its slug, name and ok; add a check that `Path` equals the trimmed cwd for ok rows), `internal/store/backfill_projects.go` (`BackfillOptions.Rules store.ProjectRules` replaces `Home`; `ensureProjectTx` stores `ref.Path`), `internal/store/backfill_projects_test.go`, `internal/collector/claudecode/collector.go` (`Options.ProjectRules store.ProjectRules`), `internal/collector/claudecode/project.go` (use `c.opts.ProjectRules`; when `ProjectRules.Home` is empty, fill it from `USERPROFILE` or `HOME` as today; store `ref.Path` as `LocalPath`), `internal/collector/claudecode/project_test.go`, `internal/app/backfill.go`, `internal/app/backfill_test.go`, `internal/app/backfill_search_test.go`. All existing tests stay green.
- [x] T003 Create `internal/app/projectrules.go` with `projectRules(cfg config.Config, home string) store.ProjectRules` that returns `Home` only for now, and `internal/app/projectrules_test.go` for it. Use it in `internal/app/collectors.go` (set `claudecode.Options.ProjectRules`, home from `os.UserHomeDir()`) and in `internal/app/backfill.go` (set `BackfillOptions.Rules`). The collector and the backfill must get the rules from this one function (FR-009).

**Checkpoint**: The 015 behavior is unchanged; one rule value flows to both writers.

---

## Phase 3: User Story 1 - Claude Code and herdr worktrees go to the main project (Priority: P1) 🎯 MVP

**Goal**: A session in a Claude Code or herdr worktree folder links to the repository project, with no setup.

**Independent Test**: `ProjectFromCwd` with cwd `C:\Projects\stargazer\.claude\worktrees\infinite-loader-after-update-815539` and empty roots gives slug `stargazer`, path `C:\Projects\stargazer`.

### Tests for User Story 1 ⚠️

- [x] T004 [P] [US1] Add `TestProjectFromCwdWorktreeFixture` to `internal/store/projectslug_test.go`. It reads `testdata/worktree_cwds.json` and checks slug, name, path and ok for every row, with `ProjectRules{Home: row.home, WorktreeRoots: row.roots}`. Add a case test that `C:\Projects\stargazer\.claude\worktrees\x`, `c:/projects/stargazer/.CLAUDE/worktrees/x/` and `C:\Projects\stargazer\.claude\worktrees\x\src\` give the same slug (FR-005). The worktree rows fail now.
- [x] T005 [P] [US1] Add tests to `internal/collector/claudecode/project_test.go`: a session with cwd `C:\Projects\stargazer\.claude\worktrees\infinite-loader-after-update-815539` and a session with cwd `C:\Projects\stargazer` link to one project `stargazer` with `local_path` `C:\Projects\stargazer` when the worktree session comes first; a session whose worktree name is a secret built at run time (the `secretToken` pattern) links to `stargazer`, and no stored project field holds the secret (US1 scenario 5, SC-005). The tests fail now.

### Implementation for User Story 1

- [x] T006 [US1] Implement the Claude Code and herdr layouts in `internal/store/projectslug.go` (research R3 steps 1–4 and 6–7, R4, R6): segment split with the original spelling and `strings.EqualFold`; the first (outermost) `.claude\worktrees\<name>` with a repo segment before it; the first `.herdr\worktrees\<repo>\<name>`; Claude Code before herdr; a match whose repo is empty, `.`, `..`, a drive, holds `[REDACTED:`, or whose path up to the repo equals `Home` (case-insensitive) gives `ok = false` and does not fall back; no match uses the 015 rule unchanged. `Slug` is the repo in lower case, `Name` the repo as written, `Path` the normalized cwd up to and including the repo. Make T004 and T005 green and keep the 015 fixture green.

**Checkpoint**: US1 works with no configuration.

---

## Phase 4: User Story 2 - Orca worktrees go to the main project (Priority: P1)

**Goal**: With `C:\Work\orca` in `projects.worktree_roots`, a session in `C:\Work\orca\<repo>\<name>` links to `<repo>`.

**Independent Test**: `ProjectFromCwd` with cwd `C:\Work\orca\personal-devkit\Workflow` and roots `[C:\Work\orca]` gives slug `personal-devkit`; with no roots it gives `workflow`.

### Tests for User Story 2 ⚠️

- [x] T007 [P] [US2] Add config tests to `internal/config/config_test.go` from `specs/016-worktree-projects/contracts/worktree-roots-config.md`: a `[projects]` table with `worktree_roots = ['C:\Work\orca', 'C:/Work/orca/', '/home/alex/orca', '\\server\share\orca']` resolves to `Config.WorktreeRoots` with these four entries; not set gives an empty list; `''` and `'   '` entries are dropped; `'orca'`, `'.\orca'` and `'Work\orca'` give a `*config.Error` with `projects.worktree_roots: "<value>" is not an absolute path` and the line of `worktree_roots`; `'C:\'`, `'C:'`, `'/'` and `'\\server\share'` give `projects.worktree_roots: "<value>" is a drive root`; an unknown key in `[projects]` gives `unknown key projects.<key>`. The tests must pass on Linux too. Add a stub field `WorktreeRoots []string` to `Config` and `File` so the tests compile. The tests fail now.
- [x] T008 [P] [US2] Add the rows with roots from the table in `specs/016-worktree-projects/contracts/project-rule.md` to `internal/store/testdata/worktree_cwds.json` (Orca match, case, no roots, two nested roots `C:\Work` and `C:\Work\orca` where the longest wins, `<root>\<repo>` alone, the root alone). The new rows fail now.

### Implementation for User Story 2

- [x] T009 [US2] Implement the key in `internal/config/config.go` (research R7): `rawFile.Projects *rawProjects` with `WorktreeRoots []string \`toml:"worktree_roots"\``; in `validate` drop blank entries, reject an entry that is not absolute (a drive letter plus a separator, a UNC prefix `\\` or `//`, or a leading `/`; do not use `filepath.IsAbs`) and an entry that is only a drive or filesystem root (`C:`, `C:\`, `/`, `\\server\share`), with the error position from `keyPosition(data, "worktree_roots")`; copy the list to `File.WorktreeRoots` and in `Resolve` to `Config.WorktreeRoots` (default empty). Make T007 green.
- [x] T010 [US2] Implement the configured layout in `internal/store/projectslug.go` (research R3 step 5): normalize each root like the cwd and skip empty roots; a root matches when its segments are a case-insensitive prefix of the cwd segments and the cwd has at least two more segments; the root with the most segments wins; the repo is the next segment; the layout runs after Claude Code and herdr; the R4 checks apply to the repo. Make T008 green and keep all other fixture rows green.
- [x] T011 [US2] Extend `projectRules` in `internal/app/projectrules.go`: copy `cfg.WorktreeRoots`, and pass each root through `redact.Default().Redact(root).Text` (research R5). Add tests to `internal/app/projectrules_test.go`: the roots reach `ProjectRules.WorktreeRoots`; a root with a secret part built at run time comes out redacted; no roots gives an empty list.

**Checkpoint**: US1 and US2 work; with no configured roots US2 keeps the 015 rule.

---

## Phase 5: User Story 3 - The backfill uses the same rule (Priority: P1)

**Goal**: `backfill-projects` creates no project for a worktree folder.

**Independent Test**: On a temporary store with sessions in the 4 known worktree folders and `C:\Work\orca` configured, the backfill links them to `stargazer`, `acme-b2c` and `personal-devkit`, and creates no worktree project.

- [x] T012 [P] [US3] Add tests to `internal/store/backfill_projects_test.go`: items with cwd in the 4 worktree folders of spec SC-001 and items in `C:\Projects\stargazer`, `C:\Projects\tripbot\web` and `C:\Projects\scribe\apps\mobile\lib\features`, run with `Rules{Home: C:\Users\alex, WorktreeRoots: [C:\Work\orca]}`; check the project list (`stargazer`, `acme-b2c`, `personal-devkit`, `web`, `features`), the item links, the cards of linked items, and that a worktree project created first keeps the path `C:\Projects\stargazer`. Add a case with a masked worktree name (`[REDACTED:high_entropy]`) that links to `stargazer`. Add a case with empty roots where the Orca item gets `workflow`.
- [x] T013 [US3] Add an end-to-end test to `internal/app/backfill_test.go`: write a config file with `[projects]` and `worktree_roots = ['C:\Work\orca']`, seed a store with one Orca worktree item and one Claude Code worktree item, run `backfill-projects --json --config <file> --data-dir <tmp>`, and check that the projects are `personal-devkit` and `stargazer`. Fix the wiring in `internal/app/backfill.go` if the test fails.

**Checkpoint**: All three stories work; collector and backfill give the same project for the same folder.

---

## Phase 6: Polish & Cross-Cutting Concerns

- [x] T014 [P] Add a SC-005 case to `internal/collector/claudecode/secrets_test.go`: sessions in a Claude Code worktree and a herdr worktree whose name and a sub-folder hold secrets built at run time; check that no `projects.slug`, `name` or `local_path` holds a secret.
- [x] T015 Run the manual check from `specs/016-worktree-projects/quickstart.md` sections 2–4 on a copy of the 015 manual-check database (never the live store). Record the date, build, commands and counts (`projects_created`, `items_skipped`, project list) in `specs/016-worktree-projects/checklists/manual-check.md`. Expected: 12 projects, 2 skipped, no worktree project (SC-002).
- [x] T016 Run `graphify update .` and `mise run check`. Both must pass.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: after Phase 1. Blocks all user stories. T003 after T002.
- **US1 (Phase 3)**: after Phase 2. T004 and T005 before T006.
- **US2 (Phase 4)**: after Phase 3 (T010 extends the T006 code in the same file). T007 before T009; T008 before T010; T011 after T009.
- **US3 (Phase 5)**: after Phase 4 (needs the configured layout and the config key).
- **Polish (Phase 6)**: after Phase 5.

### User Story Dependencies

- US1: independent after Phase 2.
- US2: uses the segment code of US1 in `projectslug.go`; the config part (T007, T009) is independent.
- US3: uses US1 and US2; it adds no new rule code.

### Parallel Opportunities

- T004 and T005 (different files).
- T007 and T008 (different files and packages).
- T012 can start while T013 waits for nothing else in Phase 5.
- T014 in Phase 6.

Note: phase-runner runs all tasks of a phase in order, also [P] tasks.

---

## Parallel Example: User Story 2

```text
Task: "T007 [US2] config tests for projects.worktree_roots in internal/config/config_test.go"
Task: "T008 [US2] rows with roots in internal/store/testdata/worktree_cwds.json"
```

---

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate: 3 of the 4 real worktree folders give the right project with no setup.

### Incremental Delivery

1. Phase 1 + 2 → same behavior, new signature.
2. US1 → Claude Code and herdr worktrees fixed (MVP).
3. US2 → Orca worktrees fixed with one config line.
4. US3 → the first live backfill creates the right projects.
5. Polish → secret check, manual check on the copy, gates.
