# Feature Specification: Automatic Projects

**Feature Branch**: `015-auto-projects`

**Created**: 2026-11-09

**Status**: Draft

**Input**: User description: "Auto-create projects from the cwd of Claude Code sessions and backfill existing
data. When the collector processes a session, it takes the cwd, computes the slug as the name of the last folder of the path in lower
case, and creates a project if there is none. Projects with the same slug from different paths or with different
case count as one project. A disk root, the home folder and an empty cwd do not create a project.
Backfill: idempotently creates projects from the cwd of already collected records and sets the project on records and
cards; makes a copy of the database before changing it. Now the projects table is empty, 444 records have no project
set, 23 different cwd."

## User Scenarios & Testing *(mandatory)*

The user is the owner of the machine (one person). The system already collects Claude Code sessions
and makes cards. Every session has a working folder (cwd). Today no project exists in the database,
so no card belongs to a project. Project filters in search, MCP, the panel and the TUI show nothing.

### User Story 1 - New sessions get a project (Priority: P1)

When the system collects a session, it finds or creates the project for the session folder and links
the session to it. The user does nothing by hand.

**Why this priority**: Without it, the project list stays empty and every new card has no project.

**Independent Test**: Put a session fixture with cwd `C:\Projects\Tripbot` into the collector.
Check that one project `tripbot` exists and the session and its cards point to it.

**Acceptance Scenarios**:

1. **Given** no project `tripbot`, **When** a session with cwd `C:\Projects\Tripbot` is collected,
   **Then** project `tripbot` is created and the session is linked to it.
2. **Given** project `tripbot` exists, **When** another session with cwd `c:\projects\tripbot` is
   collected, **Then** no second project is created and the session links to `tripbot`.
3. **Given** project `tripbot` exists from `C:\Projects\tripbot`, **When** a session from
   `D:\Work\tripbot` is collected, **Then** it links to the same project `tripbot`.
4. **Given** a session whose cwd is a drive root, the user home folder, or empty, **When** it is
   collected, **Then** no project is created and the session stays without a project.

---

### User Story 2 - Old data gets projects (Priority: P1)

The user runs one backfill action. It creates projects from the folders of already collected
sessions and links old sessions and cards to them.

**Why this priority**: The database already holds 444 sessions and 1385 cards without a project. The
user wants to find them by project now.

**Independent Test**: Copy a database where all sessions have no project. Run the backfill. Check
that projects exist and that no session with a usable folder is without a project.

**Acceptance Scenarios**:

1. **Given** sessions with 23 different folders, **When** the backfill runs, **Then** one project
   exists for each different slug and each session and card has the right project.
2. **Given** the backfill already ran, **When** it runs again, **Then** nothing changes and no
   duplicate project appears.
3. **Given** the backfill starts, **When** it changes data, **Then** a copy of the database already
   exists before the first change.
4. **Given** a session has no folder or an unusable one, **When** the backfill runs, **Then** it
   stays without a project and the backfill reports how many such sessions it skipped.

---

### User Story 3 - Search by project works (Priority: P2)

After the first two stories, a search or a recent list filtered by project returns the cards of that
project, in MCP, the panel and the TUI.

**Why this priority**: This is the visible result for the user and for AI agents.

**Independent Test**: After the backfill, search with project filter `scribe`. Check that it returns
only cards from sessions in a `scribe` folder.

**Acceptance Scenarios**:

1. **Given** the backfill is done, **When** the user filters search by project `scribe`, **Then**
   only the cards of that project return.
2. **Given** a card changed its project, **When** the user searches, **Then** results use the new
   project, not the old one.

---

### Edge Cases

- Two folders with the same last name in different places (`C:\a\app` and `D:\b\app`) are one project
  by the user's decision. A different place never makes a second project.
- Folder names with spaces, dots, or non-Latin letters: the slug keeps them, in lower case.
- A session in a sub-folder (`C:\Projects\tripbot\web`) gets slug `web`. It is not merged into `tripbot`.
- A path with a trailing separator or mixed separators gives the same slug as the clean path.
- Two sessions for the same new project arrive at the same time: only one project is created.
- The backfill stops in the middle: after a restart no data is lost and a second run finishes the job.
- The cwd comes from collected text. It passes through secret redaction before storage.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The system MUST compute the project slug from a session folder as the last folder name
  of the path, in lower case, for both path styles (Windows and POSIX).
- **FR-002**: The system MUST create a project when a collected session has a usable folder and no
  project with that slug exists. The project name is the last folder name as written; the project
  path is the session folder.
- **FR-003**: The system MUST treat sessions with the same slug as one project, whatever the case or
  the place of the folder.
- **FR-004**: The system MUST NOT create a project for an empty folder, a drive root, the user
  home folder, or a folder excluded from collection (the daemon's LLM work folder and the
  `exclude_cwd` folders). Such sessions stay without a project.
- **FR-005**: The system MUST link each new session to its project when it is collected, and its
  cards MUST show the same project.
- **FR-006**: The system MUST provide a backfill that creates projects from the folders of already
  collected sessions, links these sessions and their cards to the projects, and can run many times
  with the same result.
- **FR-007**: The backfill MUST make a copy of the database before its first change and MUST stop
  without changes if the copy fails.
- **FR-008**: The backfill MUST report how many projects it created, how many sessions and cards it
  linked, and how many it skipped.
- **FR-009**: The backfill MUST NOT change a session or card that already has a project.
- **FR-010**: The system MUST keep search results consistent with the project of each card after
  the backfill, so a project filter returns the right cards without a separate rebuild step by the user.
- **FR-011**: The system MUST pass every folder path through secret redaction before it stores it.
  The slug and the project name come from the redacted value.

### Key Entities

- **Project**: A work area of the user. Has a slug (unique, lower case), a name, and the path of the
  first folder seen. The slug is the only identity: the path is not part of it.
- **Session folder (cwd)**: The working folder of a collected session. It is the only source for
  the project.
- **Session record and card**: Each can point to one project or to none.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: After the backfill on the current data, 100% of sessions with a usable folder have a
  project, and the number of projects equals the number of different slugs (not more than 23).
- **SC-002**: A second backfill run changes 0 rows.
- **SC-003**: A new session gets its project within the normal collection time, with no action by
  the user, and the project list does not grow when the slug already exists.
- **SC-004**: A search filtered by an existing project returns only cards of that project: 0 wrong
  cards in a check on the migrated data.
- **SC-005**: 0 secrets appear in stored folder paths, project names, and slugs on the secret test set.

## Assumptions

- The slug rule is the user's decision: last folder name in lower case; same slug means same project,
  from any place.
- A project name keeps the case of the first folder seen. Later sessions do not rename it.
- A sub-folder session is a separate project. The user may change this in a later feature.
- Manual project edit, merge, rename, and delete are out of scope here.
- The home folder and drive roots are known from the machine; other generic folders (for example
  `Desktop`) are not special.
- Redaction (feature 003), the collector (004) and the card links (005) exist and stay unchanged in
  their contracts. The existing copy-before-change practice of the database is reused.
- Cards created later by feature 005 take the project of their session.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3, G-5
- **PRD**: FR-05 (search filters by project), FR-50 (MCP `project` argument)
- **Deferred**: Manual project management, aliases, and sub-folder grouping — none planned yet
