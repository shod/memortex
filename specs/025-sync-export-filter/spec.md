# Feature Specification: Sync export project filter

**Feature Branch**: `025-sync-export-filter`

**Created**: 2026-11-16

**Status**: Draft

**Input**: User description: "Add an export filter to the brain sync (feature 020). New config key `sync.export_projects`. When the list is not empty, the exchange export writes only the cards of these projects to this instance folder. Empty list: all projects. Cards of projects that leave the list are removed from the folder. Show the filter in the status and in the config template and docs. Reason: the sync folder can be in a work cloud drive, so the user must control which projects leave the PC."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Only chosen projects leave my PC (Priority: P1)

The user keeps the sync folder in a work cloud drive. The user wants only the cards of one project
(for example `acme-b2c`) to go to that folder. The user sets `sync.export_projects = ["acme-b2c"]`.
The next exchange writes only the notes of that project. Cards of all other projects stay on this PC.

**Why this priority**: This is the whole purpose. Without it, every card of every project goes to a
work drive. This is a privacy boundary, not a convenience.

**Independent Test**: Create cards in two projects. Set the filter to one project. Run the exchange.
The instance folder holds notes of that project only.

**Acceptance Scenarios**:

1. **Given** own cards in projects `a` and `b` and `export_projects = ["a"]`, **When** the exchange
   runs, **Then** the instance folder holds the notes of project `a` and no note of project `b`.
2. **Given** an own card without a project and `export_projects = ["a"]`, **When** the exchange runs,
   **Then** that card is not written.
3. **Given** `export_projects` is empty or absent, **When** the exchange runs, **Then** all own cards
   are written, as before this feature.
4. **Given** the filter is set, **When** another instance imports this folder, **Then** it receives
   only the cards of the filtered projects.

---

### User Story 2 - A project I remove from the list disappears from the folder (Priority: P1)

The user changes the list, for example removes project `b`. The notes of project `b` that an earlier
run wrote must not stay in the cloud drive. The next exchange removes them.

**Why this priority**: A filter that only stops new writes leaves old private data in the drive.

**Independent Test**: Export with `["a", "b"]`. Change the list to `["a"]`. Run the exchange. The
notes of `b` are gone from the folder. The local cards of `b` are unchanged.

**Acceptance Scenarios**:

1. **Given** notes of project `b` are in the folder and `b` leaves the list, **When** the exchange
   runs, **Then** those notes are removed from the folder.
2. **Given** the notes were removed because of the filter, **When** the exchange runs, **Then** no
   deletion marker is written for them, because the cards were not deleted.
3. **Given** the user adds `b` back to the list, **When** the exchange runs, **Then** the notes of `b`
   are written again.
4. **Given** the user changes a card to another project, **When** the new project is not in the list,
   **Then** the note of that card is removed from the folder.

---

### User Story 3 - I see the filter in the status (Priority: P2)

The user runs `memortex status` and sees which projects this instance exports. The user can check
the setting without opening the config file.

**Why this priority**: The filter protects private data. The user must be able to verify it.

**Independent Test**: Set the filter. Run `status`. The Exchange block shows the project list.

**Acceptance Scenarios**:

1. **Given** `export_projects = ["a"]`, **When** the user runs `status`, **Then** the Exchange block
   shows that the export is limited to `a`.
2. **Given** the list is empty, **When** the user runs `status`, **Then** the Exchange block shows
   that all projects are exported.

---

### Edge Cases

- The list contains a slug that no project has. Nothing is written for it. This is not an error.
- A slug has spaces around it or is empty. It is handled as the import filter handles it
  (feature 020, `import_projects`), so both filters behave the same.
- The list is set while all own cards are in other projects. The folder holds no card notes. The
  instance file stays, so other instances still see the folder.
- A card is deleted on this PC. The deletion marker is written as before, for any project, because a
  marker holds only the origin and the uid and no card text.
- Another instance imported cards before the filter was set. Those cards stay there. This feature
  cannot recall data that was already imported (same rule as a changed import filter).
- The filter changes while the folder is not available. The exchange is skipped as before. The next
  run applies the filter.
- A file of a removed note is a cloud placeholder or is half synced. The removal follows the existing
  removal rules: a file that cannot be removed counts as failed, stays in the manifest for the next
  run, and the run status is `partial`.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The configuration MUST accept an optional list of project slugs `sync.export_projects`.
  Absent or empty means "export all projects".
- **FR-002**: When the list is not empty, the export MUST write only the notes of own cards whose
  project is in the list. A card without a project MUST NOT be written.
- **FR-003**: When the list is empty, the export MUST behave as before this feature.
- **FR-004**: The export MUST remove from the instance folder every card note that the filter no
  longer allows (project left the list, or the card moved to another project).
- **FR-005**: A removal because of the filter MUST NOT write a deletion marker and MUST NOT change or
  delete any local card.
- **FR-006**: A card note that the filter allows again MUST be written again on the next exchange.
- **FR-007**: Deletion markers of deleted own cards MUST keep working for all projects.
- **FR-008**: The filter MUST NOT change the import. `import_projects` stays independent.
- **FR-009**: A config error in the list MUST name the file, the line, the column and the key, as for
  the other sync keys. The slug rules MUST be the same as for `sync.import_projects`.
- **FR-010**: A changed list MUST apply from the next exchange after the daemon reads the config
  again (see Assumptions).
- **FR-011**: The daemon status MUST show the export filter in the Exchange block: the list of
  projects, or "all projects".
- **FR-012**: The config template and the user docs MUST describe the key, its default, the privacy
  purpose, and the limit that already imported cards stay on other instances.
- **FR-013**: The manual exchange command MUST apply the filter and MUST report the number of notes
  removed because of the filter.
- **FR-014**: The filter MUST NOT bypass redaction. Every note that the filtered export writes MUST go
  through the same redaction as before this feature (PRD FR-20).

### Key Entities *(include if feature involves data)*

- **Export filter**: The list of project slugs that this instance may send to the sync folder. Empty
  means no limit.
- **Card note**: The file of one own card in the instance folder. It exists only while the filter
  allows the card.
- **Deletion marker**: The small file that tells other instances a card was deleted. The filter does
  not affect it.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With a filter of one project, 100% of the notes in the instance folder after an
  exchange belong to that project.
- **SC-002**: After a project leaves the list, 0 notes of that project remain in the folder after the
  next exchange.
- **SC-003**: With an empty list, the exchange output is the same as before this feature (same
  notes, same counts).
- **SC-004**: The user can see the active export filter with one `status` command, without opening
  any file.
- **SC-005**: The user can set the filter and confirm a clean folder in under 5 minutes using the
  docs only.

## Assumptions

- The project of a card is the project field that feature 020 already exports. No new card data is
  needed.
- Removing a note because of the filter is not a deletion. No marker is written, because a marker
  would make other instances delete cards that still exist.
- The slug matching and the normalization are the same as for `sync.import_projects`.
- The daemon reads the config only at start, as for the other sync keys. A restart applies a changed
  list. (On 2026-11-16 a running daemon ignored a new `sync.dir` until a restart.)
- Other instances that already imported cards are out of scope. The user removes those cards there by
  hand if needed.
- This feature does not filter by namespace for export. A namespace export filter is a later feature.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-5; SC-4; OOS-3 (boundaries kept)
- **PRD**: FR-84, FR-80, FR-20; §6
- **Related (not implemented here)**: FR-05 (search project filter; the same slug idea, no change)
- **Deferred**: namespace export filter → later feature; recall of already imported cards → out of
  scope
