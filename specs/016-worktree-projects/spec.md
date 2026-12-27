# Feature Specification: Worktree Projects

**Feature Branch**: `016-worktree-projects`

**Created**: 2026-11-10

**Status**: Draft

**Input**: User description: "Worktree folders map to the main project. Before the "last folder" rule
(specs/015-auto-projects, research R2), ProjectFromCwd checks the redacted cwd against worktree layouts,
case-insensitive: `<path>\<repo>\.claude\worktrees\<name>[\...]` → `<repo>` (Claude Code);
`<any path>\.herdr\worktrees\<repo>\<name>[\...]` → `<repo>` (herdr); `<root>\<repo>\<name>[\...]` →
`<repo>` for each `<root>` in the new config list `projects.worktree_roots` (Orca, for example
`C:\Work\orca`; default empty). A masked (redacted) worktree name does not block the match. The
collector and backfill-projects use the same function. Nested folders that are not worktrees keep the
015 rule. Test data: the 4 real cases from specs/015-auto-projects/checklists/manual-check.md. Aliases
and project merge are out of scope. Covers FR-05, FR-50."

## User Scenarios & Testing *(mandatory)*

The user is the owner of the machine (one person). Feature 015 gives each session a project from the
last folder of its working folder (cwd). The user often works in git worktrees: separate folders of
the same repository, made by Claude Code, herdr or Orca. With the 015 rule, every worktree folder
becomes its own project, for example `infinite-loader-after-update-815539` instead of `stargazer`.
The manual check of 015 found 4 such wrong projects on a copy of the real data. The live database has
no projects yet, so a fix before its first backfill avoids any clean-up.

### User Story 1 - Claude Code and herdr worktrees go to the main project (Priority: P1)

A session in a Claude Code or herdr worktree folder links to the project of the repository, not to a
project named after the worktree. The user configures nothing.

**Why this priority**: These two tools made 3 of the 4 wrong projects. Their folder layout is fixed,
so the rule works with no setup.

**Independent Test**: Give the project lookup the cwd
`C:\Projects\stargazer\.claude\worktrees\infinite-loader-after-update-815539`. Check that the result is
project `stargazer`.

**Acceptance Scenarios**:

1. **Given** a session with cwd `C:\Projects\stargazer\.claude\worktrees\infinite-loader-after-update-815539`,
   **When** it is collected, **Then** it links to project `stargazer`.
2. **Given** a session with cwd `C:\Projects\acme-b2c\.claude\worktrees\daily-work-report-git-3b595f`,
   **When** it is collected, **Then** it links to project `acme-b2c`.
3. **Given** a session with cwd `C:\Users\alex\.herdr\worktrees\acme-b2c\worktree-green-meadow-5deb`,
   **When** it is collected, **Then** it links to project `acme-b2c`.
4. **Given** a session in a sub-folder of a worktree (`...\.claude\worktrees\<name>\src`), **When** it is
   collected, **Then** it links to the project of the repository.
5. **Given** a worktree folder whose name redaction masked
   (`C:\Projects\stargazer\.claude\worktrees\[REDACTED:high_entropy]`), **When** it is collected,
   **Then** it links to project `stargazer`, and the stored data holds no secret.

---

### User Story 2 - Orca worktrees go to the main project (Priority: P1)

The user names the Orca workspace folder (for example `C:\Work\orca`) in the configuration. A session
in `<that folder>\<repo>\<name>` links to project `<repo>`.

**Why this priority**: Orca made the fourth wrong project (`workflow` instead of `personal-devkit`).
The Orca folder depends on the machine, so the user must name it once.

**Independent Test**: Set the configured worktree folders to `C:\Work\orca`. Give the project lookup the
cwd `C:\Work\orca\personal-devkit\Workflow`. Check that the result is project `personal-devkit`.

**Acceptance Scenarios**:

1. **Given** `C:\Work\orca` is a configured worktree folder, **When** a session with cwd
   `C:\Work\orca\personal-devkit\Workflow` is collected, **Then** it links to project `personal-devkit`.
2. **Given** no worktree folder is configured, **When** the same session is collected, **Then** the 015
   rule applies and it links to project `workflow`.
3. **Given** `C:\Work\orca` is configured, **When** a session with cwd `c:\work\ORCA\personal-devkit\Workflow`
   is collected, **Then** it links to project `personal-devkit` (case does not matter).

---

### User Story 3 - The backfill uses the same rule (Priority: P1)

The backfill of feature 015 uses the worktree rules too. On the copy of the real data it creates no
project for a worktree folder.

**Why this priority**: The first backfill of the live database is still to come. It must create the
right projects in one run.

**Independent Test**: Run the backfill on a copy of the database from the 015 manual check, with
`C:\Work\orca` configured. Check the project list.

**Acceptance Scenarios**:

1. **Given** a copy of the database from the 015 manual check and `C:\Work\orca` configured, **When** the
   backfill runs, **Then** no project named after a worktree exists, and the sessions of the 4 known
   worktree folders link to `stargazer`, `acme-b2c` or `personal-devkit`.
2. **Given** the same data, **When** the backfill runs, **Then** every session that is not in a worktree
   folder gets the same project as with the 015 rule.

---

### Edge Cases

- A folder that is not a worktree keeps the 015 rule: `C:\Projects\tripbot\web` → `web`,
  `C:\Projects\scribe\apps\mobile\lib\features` → `features`.
- The worktree marker without a worktree name (`C:\Projects\stargazer\.claude\worktrees`) is not a
  worktree folder. The 015 rule applies.
- The repository part is not usable: empty, a drive root, the home folder, `.`, `..`, or masked by
  redaction (for example `C:\Users\alex\.claude\worktrees\x` or `C:\.claude\worktrees\x`). The session
  gets no project.
- A configured worktree folder itself (`C:\Work\orca`) or `<root>\<repo>` alone is not a worktree folder
  with a name. `C:\Work\orca` keeps the 015 rule; `C:\Work\orca\personal-devkit` gives `personal-devkit`
  (the same as the 015 rule).
- Two configured worktree folders, one inside the other (`C:\Work` and `C:\Work\orca`): the longest
  matching folder wins.
- Separators and case: `/` and `\`, a trailing separator and any letter case give the same result.
- A worktree project that exists because a worktree session came first keeps its first path. A later
  session in the main folder does not change it.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: Before the 015 last-folder rule, the system MUST check the redacted session folder against
  the worktree layouts in FR-002…FR-004. The first match gives the project. With no match, the 015 rule
  applies unchanged.
- **FR-002**: A folder `<path>\<repo>\.claude\worktrees\<name>`, or any folder under it, MUST give
  project `<repo>` (Claude Code layout).
- **FR-003**: A folder `<any path>\.herdr\worktrees\<repo>\<name>`, or any folder under it, MUST give
  project `<repo>` (herdr layout).
- **FR-004**: For each folder `<root>` in the configured worktree folder list, a folder
  `<root>\<repo>\<name>`, or any folder under it, MUST give project `<repo>` (Orca layout). When more
  than one `<root>` matches, the longest one wins. The list is empty by default.
- **FR-005**: The match MUST ignore letter case and the kind of separator, for both the session folder
  and the configured folders.
- **FR-006**: The worktree `<name>` part MAY hold a masked value from redaction; the match MUST still
  work. A masked `<repo>` part MUST give no project.
- **FR-007**: The `<repo>` part MUST pass the same usability checks as a 015 project name: not empty,
  not a drive, not the home folder, not `.` or `..`. If it fails, the session gets no project.
- **FR-008**: The project slug is `<repo>` in lower case. The project name is `<repo>` as written. The
  project path is the folder up to and including `<repo>`.
- **FR-009**: The collector and the backfill MUST use the same project rule, so the same folder always
  gives the same project.
- **FR-010**: An empty entry in the configured worktree folder list MUST be ignored. A relative path or
  a drive root in the list MUST be a configuration error with a clear message at start.
- **FR-011**: All 015 behavior for folders that are not worktree folders MUST stay the same, including
  secret redaction before storage (015 FR-011).

### Key Entities

- **Worktree folder**: A session folder inside a known worktree layout. It belongs to the project of its
  repository.
- **Worktree layout**: A path pattern that shows the repository name: two built-in (Claude Code, herdr)
  and one per configured worktree folder (Orca).
- **Configured worktree folder**: A folder in the user configuration whose direct sub-folders are
  repositories, and whose next level holds worktrees.
- **Project**: Unchanged from 015. The slug is the only identity.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: The 4 real worktree folders from the 015 manual check give `stargazer`, `acme-b2c`,
  `acme-b2c` and `personal-devkit`: 4 of 4 right.
- **SC-002**: On a copy of the 015 manual check database, with `C:\Work\orca` configured, the backfill
  creates 0 projects named after a worktree. The project count drops from 16 to 12, and the skipped
  sessions drop from 3 to 2.
- **SC-003**: 100% of the 015 test cases for folders that are not worktree folders give the same result
  as before.
- **SC-004**: With no configured worktree folder, the Claude Code and herdr cases still give the right
  project, with 0 setup steps by the user.
- **SC-005**: 0 secrets appear in stored project names, slugs and paths on the secret test set, including
  a masked worktree name.

## Assumptions

- The user uses three worktree tools today: Claude Code, herdr and Orca. Other tools are out of scope
  until the user names them.
- The Claude Code and herdr layouts are stable enough to be built in. Orca's folder depends on the
  machine, so it comes from the configuration.
- The rule uses only the folder path. It does not read the file system or git, because worktree
  folders are often deleted before or after collection.
- The live database has no projects yet (checked on 2026-11-10). The first live backfill runs after this
  feature. Data that the 015 rule already linked is not changed: the 015 backfill never changes a linked
  session (015 FR-009).
- Aliases, project merge and re-linking of already linked sessions are out of scope.
- Sub-folder grouping for folders that are not worktrees stays as in 015.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3, G-5
- **PRD**: FR-05 (search filters by project), FR-50 (MCP `project` argument); §5 feature 016
- **Deferred**: Project aliases, merge and re-linking — none planned yet; sub-folder grouping — none
  planned yet
