# Feature Specification: Complete project list in the TUI and the web panel

**Feature Branch**: `019-complete-project-list`

**Created**: 2026-11-11

**Status**: Draft

**Input**: User description: "Complete project list in the TUI and the web panel. The project picker of the TUI and the project filter of the web panel build the list of projects only from the newest cards. When the newest cards come from few projects, the user sees 4 of 12 projects and cannot filter by the others, although the database holds them. Show every project that has at least one card, in both clients, independent of which cards were loaded."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - See every project in the panel filters (Priority: P1)

The user opens the web panel and wants to filter the feed or the search by a project. The project filter lists every project that has at least one card. The user does not need to scroll the feed first or search first.

**Why this priority**: Today the filter shows only the projects of the newest 100 cards. A project with older cards is not in the list. The user cannot reach its cards through the filter. This is the main defect.

**Independent Test**: Store cards for 12 projects. Make the newest 100 cards belong to 4 of them. Open the panel feed and the panel search. Both filters list all 12 projects.

**Acceptance Scenarios**:

1. **Given** 12 projects have cards and the newest 100 cards come from 4 projects, **When** the user opens the feed page, **Then** the project filter lists all 12 projects.
2. **Given** the same data, **When** the user opens the search page, **Then** the project filter lists all 12 projects.
3. **Given** the user picks an older project that was missing before, **When** the feed or the search reloads, **Then** it shows only the cards of that project.

---

### User Story 2 - See every project in the TUI picker (Priority: P1)

The user opens the project picker in the terminal interface, on the search screen or on the feed screen. The picker lists every project that has at least one card, from the first moment, without loading cards first.

**Why this priority**: The TUI has the same defect: the picker lists only the projects of the cards that the screen has already loaded. After a restart the list is short.

**Independent Test**: Start the TUI against a store with 12 projects, where the newest cards belong to 4 of them. Open the picker right after the start. It lists "all projects" and the 12 projects.

**Acceptance Scenarios**:

1. **Given** 12 projects have cards, **When** the user starts the TUI and opens the project picker before any search, **Then** the picker lists "all projects" first and then all 12 projects in alphabetical order.
2. **Given** the picker is open on the feed screen, **When** the user looks at the list, **Then** it has the same projects as the picker on the search screen.

---

### User Story 3 - The list stays correct while the user works (Priority: P2)

The list keeps its existing rules. The chosen project stays in the list. A project that gets its first card while a client is open appears in the list without a restart of the client.

**Why this priority**: These rules exist today. The new source of the list must not break them.

**Independent Test**: Open a client. Add the first card of a new project. Open the picker or the filter again. The new project is listed.

**Acceptance Scenarios**:

1. **Given** the user chose a project, **When** the list is refreshed and that project is not in the refreshed list, **Then** the chosen project is still shown and selected.
2. **Given** a client is open, **When** a card of a new project is created, **Then** the next time the user opens the picker or the filter the new project is in the list.
3. **Given** a list has projects, **When** the client shows it, **Then** the projects are sorted by name and "all projects" is the first entry.

---

### Edge Cases

- The store has no project with a card: the list shows only "all projects".
- A project exists but has no card (for example, all its cards were removed): it is not in the list.
- The daemon is not running or the request for the list fails: the client does not stop. It shows the projects it already knows (from loaded cards, as today) and the next successful refresh replaces them.
- The list is long (more than 100 projects): the TUI picker scrolls, as today. The panel filter shows all entries.
- A project name has control characters or very long text: clients show it safely, as they do now for card text.
- Project names differ only in letter case: the list keeps the names as stored, with no duplicates of the same name.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The system MUST give clients a way to read the list of all projects that have at least one card.
- **FR-002**: The project filter of the panel feed page MUST list every project of FR-001, independent of the cards on the page.
- **FR-003**: The project filter of the panel search page MUST list every project of FR-001, independent of the search result.
- **FR-004**: The project picker of the TUI search screen and of the TUI feed screen MUST list every project of FR-001, independent of the cards loaded in the screen.
- **FR-005**: Every list MUST be sorted by project name. The entry "all projects" MUST be the first entry.
- **FR-006**: A project that the user chose MUST stay in the list and stay selected, also when the refreshed list does not contain it.
- **FR-007**: A project that gets its first card MUST appear in the list of an open client no later than the next time the user opens the picker or the filter, without a restart of the client.
- **FR-008**: If the list cannot be read, the client MUST keep working and MUST show the projects it already knows. It MUST NOT show an empty list as a result of the error.
- **FR-009**: The read of the list MUST need the same access check as the other reads of the local interface of the daemon.
- **FR-010**: The TUI and the panel MUST get the list only through the local interface of the daemon, not from the database.
- **FR-011**: The feature MUST NOT change the paging of cards, the order or the ranking of search results, or the tools for AI agents.

### Key Entities

- **Project**: A named work area that cards belong to. It has a name (the slug that the filters use). Only a project with at least one card is part of the list.
- **Project list**: The sorted, unique list of project names that a client shows in its picker or filter. It is separate from any page of cards.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: For a store with 12 projects where the newest 100 cards come from 4 projects, the panel feed filter, the panel search filter and both TUI pickers each list all 12 projects.
- **SC-002**: A user can open the picker or the filter and select any project with cards in one step, without loading or searching cards first.
- **SC-003**: On a store of 10 000 cards, opening the picker or the filter shows the full list in under 200 ms after the page or screen is ready.
- **SC-004**: A project that gets its first card is in the list of an open client the next time the user opens the picker or the filter, in 100% of checks.
- **SC-005**: When the daemon refuses or fails the request for the list, the client stays usable and shows its known projects, in 100% of checks.

## Assumptions

- "Project" means the same thing as in the current filters: the project name (slug) stored with a card.
- The number of projects stays small (hundreds at most), so one answer holds the whole list and no paging is needed.
- The panel and the TUI already use the local interface of the daemon with a token (FR-60, FR-62, FR-76). The new read is added to that interface. The PRD list of endpoints in FR-60 needs one new entry in the same change.
- The panel and the TUI already refresh when the daemon sends a "card created" event. This is enough for FR-007.
- Hiding or renaming projects, and project grouping (worktrees), are not part of this feature.
- Out of scope: the paging of cards, the ranking of search, the tools for AI agents, and any change to how projects are detected.

## Traceability *(shod-speckit)*

- **Intent**: G-4 (the user sees what is collected)
- **PRD**: FR-60 (local interface gets one more read), FR-73 (panel feed and search filters), FR-75 (TUI filters), FR-76 (clients use only the local interface)
- **Deferred**: none
