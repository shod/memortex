# Feature Specification: Obsidian Export

**Feature Branch**: `010-obsidian-export`

**Created**: 2026-11-11

**Status**: Draft

**Input**: User description: "read ./docs/prd.md 010-obsidian-export" — the PRD §5 input for feature
010: "Incremental export of cards to an Obsidian vault. Covers FR-80."

## Clarifications

### Session 2026-11-11

- Q: The user edits an exported card note, and later the card changes. What must the export do? → A:
  Overwrite the note. The export owns its notes; user edits in them are lost on the next change.
- Q: How must the export name card note files? → A: Card title plus a short card id, for example
  `Choose FTS5 for search (c1234).md`. A title change renames the file.
- Q: How must the export arrange card notes in the export folder? → A: One folder per project
  (`cards/<project>/`), cards without a project in `cards/_no-project/`. Entity notes and project notes
  are in their own folders.

## User Scenarios & Testing *(mandatory)*

The user is the owner of the machine (one person). The daemon already makes search cards, entities
(technologies, people, topics) and links between cards. Today the user can see them only through
agents, the TUI and the panel. Obsidian is a notes application that reads a plain folder of Markdown
files (a "vault"). It shows each note, the links between notes, the backlinks and a graph view.

This feature writes the cards into such a folder, so the user can open the knowledge base in Obsidian.
The user does not edit these files: the system makes the cards (intent OOS-4). The export keeps the
folder up to date by itself, and it writes only what changed.

### User Story 1 - Open the cards as an Obsidian vault (Priority: P1)

The user sets an export folder once in the configuration. After the next export, the folder holds one
Markdown note per card. The user opens the folder in Obsidian and reads the cards there.

**Why this priority**: This is the core of FR-80 and of US-9. Without it, there is no feature.

**Independent Test**: Put 3 cards in a test database. Set an empty export folder. Run the export. Check
that the folder has 3 card notes, and that each note shows the card title, summary, atoms, type,
project, date and a reference to the source.

**Acceptance Scenarios**:

1. **Given** an export folder is set and the database has cards, **When** the export runs, **Then** the
   folder holds exactly one note for each card.
2. **Given** a card note, **When** the user opens it in Obsidian, **Then** its properties (frontmatter:
   the data block at the top of a note) show the card id, type, project, namespace, date, importance,
   pinned flag and keywords, and its body shows the title, summary, atoms and source reference.
3. **Given** no export folder is set, **When** the daemon runs, **Then** no export happens and no files
   are written.
4. **Given** two cards with the same title, **When** the export runs, **Then** each card gets its own
   note and no note overwrites the other.

---

### User Story 2 - Follow links between cards and entities (Priority: P1)

Each card note links to its related cards and to its entities. Each entity has its own note. In
Obsidian the user clicks a link, sees backlinks, and sees the cards grouped around entities in the graph
view.

**Why this priority**: The PRD asks for `[[...]]` links (FR-80). The links give the graph that the panel
does not have in M2 (FR-74 is deferred).

**Independent Test**: Put 2 cards that share the entity `sqlite` and have a link between them. Run the
export. Check that each card note links to the other card note and to the `sqlite` entity note, and that
the entity note exists.

**Acceptance Scenarios**:

1. **Given** card A has a link to card B, **When** the export runs, **Then** the note of A links to the
   note of B, and the note of B links to the note of A.
2. **Given** a card with entities, **When** the export runs, **Then** the card note links to one note per
   entity, and each of these entity notes exists in the folder.
3. **Given** a card with a project, **When** the export runs, **Then** the card note links to a project
   note, and the project note exists in the folder.
4. **Given** any exported note, **When** Obsidian reads the folder, **Then** every `[[...]]` link in the
   export points to a note that exists (no broken links).

---

### User Story 3 - The export stays up to date by itself (Priority: P1)

After new cards appear, the export updates the folder without any action from the user. It writes only
the notes that changed. Notes of cards that no longer exist go away.

**Why this priority**: The PRD asks for an incremental export (FR-80). The system must live by itself
(intent G-3), and a full rewrite of thousands of files on each run wastes disk work and confuses sync
tools.

**Independent Test**: Export 100 cards. Add 1 card. Run the export again. Check that the run writes the
new card note plus only the notes whose content changed (linked cards, entity and project notes), and
leaves all other files untouched.

**Acceptance Scenarios**:

1. **Given** an export folder is set, **When** the daemon makes new cards, **Then** their notes appear in
   the folder within one sync interval, with no action from the user.
2. **Given** nothing changed since the last export, **When** the export runs, **Then** it writes 0 files.
3. **Given** a card changed (for example it was rebuilt), **When** the export runs, **Then** its note
   shows the new content, and the notes that link to it still resolve.
4. **Given** a card was deleted from the database, **When** the export runs, **Then** its note is removed
   from the folder, and no other note links to it.
5. **Given** an entity or project has no cards any more, **When** the export runs, **Then** its note is
   removed.
6. **Given** the export folder was deleted or emptied by the user, **When** the export runs, **Then** it
   writes the full set of notes again.

---

### User Story 4 - Run a full export by hand (Priority: P2)

The user runs one command to export all cards now, for example after the first setup or after a manual
change in the folder. The command reports how many notes it wrote, updated and removed.

**Why this priority**: Useful for the first export and for recovery, but the automatic export (US 3)
covers daily use.

**Independent Test**: Set an export folder. Run the command. Check that the folder holds all notes and
that the command prints the counts.

**Acceptance Scenarios**:

1. **Given** an export folder is set, **When** the user runs the export command, **Then** all notes are
   written or checked, and the command prints the counts of written, updated, removed and unchanged
   notes.
2. **Given** no export folder is set and no folder is given to the command, **When** the user runs it,
   **Then** it stops with a clear message that names the configuration key.
3. **Given** the daemon also exports at the same time, **When** the user runs the command, **Then** the
   folder ends in the same correct state, with no half-written note.

---

### Edge Cases

- A card title holds characters that a Windows file name or an Obsidian link cannot hold
  (`\ / : * ? " < > | # ^ [ ]`), a trailing dot or space, or a reserved Windows name (`CON`, `NUL`).
  The note name replaces or removes them and stays readable.
- A very long title gives a shortened note name. The full path stays inside the Windows path limit.
- A card title changes. The note gets the new name, the old file is removed, and all links use the new
  name.
- A card moves to another project (for example after a backfill). Its note moves to the folder of the
  new project, the old file is removed, and all links still resolve.
- A project slug is not a valid folder name on Windows. The folder name replaces the bad characters and
  stays unique.
- The export folder path has spaces or non-Latin letters (for example Cyrillic).
- The export folder is inside an existing Obsidian vault with the user's own notes. The export writes and
  removes files only inside its own folder and never touches other files.
- The user puts or edits a file in the export folder. A file that the export did not make stays as it is.
  A note that the export made is overwritten on the next change of its card, and the user's edits in it
  are lost.
- The export folder cannot be written (no rights, full disk, a file is locked by another program). The
  export logs a warning with the reason, tries again on the next run, and the daemon keeps working.
- The export stops in the middle (crash, shutdown). The next run completes the export. No note is left
  half-written.
- The text of a card holds a secret that was missed before storage. The export masks it again before it
  writes the file.
- Two entities have the same display name but a different kind (for example a topic and a technology
  `go`). Each gets its own note.
- The database has 10 000 cards. The first export finishes, and later runs stay small.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The system MUST export cards to a folder that the user sets in the configuration. With no
  folder set, the export MUST be off, and the system MUST write no files.
- **FR-002**: The export MUST write exactly one Markdown note per card in the database.
- **FR-003**: Each card note MUST start with Obsidian properties (frontmatter) that hold at least: card
  id, card type, project, namespace, occurred date, importance, pinned flag, keywords and the list of
  entity names. The values MUST be valid for Obsidian, so it shows them as properties.
- **FR-004**: The body of each card note MUST show the title, summary, questions, atoms (with their kind:
  decision, error, fact, command) and a reference to the source of the card (the session or record it
  came from).
- **FR-005**: Each card note MUST hold `[[...]]` links to all related cards, in both link directions,
  with the relation kind.
- **FR-006**: Each card note MUST hold `[[...]]` links to the notes of its entities and of its project.
- **FR-007**: The export MUST write one note per entity and one note per project that has at least one
  exported card. An entity note MUST show the entity kind and its display name. A project note MUST
  show the project name.
- **FR-008**: Every `[[...]]` link that the export writes MUST point to a note that the export also
  writes.
- **FR-009**: Note names MUST be unique in the export folder, valid on Windows and Linux, and valid as
  Obsidian link targets. A card note name MUST be the card title plus a short card id (for example
  `Choose FTS5 for search (c1234).md`), so it is readable and stays unique when two cards have the same
  title.
- **FR-009a**: The export MUST put each card note in the folder of its project (`cards/<project>/`), and
  each card without a project in `cards/_no-project/`. Entity notes and project notes MUST be in their
  own folders. When a card changes project, its note MUST move to the new folder.
- **FR-009b**: The export MUST overwrite a note that it made when the content of that note changes, also
  if the user edited the note. The export does not keep user edits.
- **FR-010**: The export MUST be incremental: a run MUST write only notes whose content changed, and a
  run with no changes MUST write 0 files.
- **FR-011**: When a card, entity or project no longer has a note to export, the next run MUST remove its
  old note. When a note gets a new name, the old file MUST be removed.
- **FR-012**: The export MUST write, change and remove only files that it made itself, inside the export
  folder. It MUST NOT touch any other file.
- **FR-013**: When an export folder is set, the daemon MUST run the export by itself after each sync and
  after new cards appear, so a new card note appears within one sync interval.
- **FR-014**: The system MUST give a command that runs a full export now and prints the counts of
  written, updated, removed and unchanged notes. The command MUST accept an export folder that overrides
  the configured one.
- **FR-015**: Each note MUST be written in full or not at all: a stop in the middle MUST NOT leave a
  half-written note.
- **FR-016**: If the export cannot write to the folder, it MUST log a warning with the reason, MUST NOT
  stop the daemon, and MUST try again on the next run. Missed changes MUST be exported on a later
  successful run.
- **FR-017**: All text MUST pass secret masking (redaction) before the export writes it to a file
  (constitution principle II).
- **FR-018**: The export MUST only read the database. It MUST NOT change cards, entities, links or
  projects (constitution principle IV).
- **FR-019**: If the export folder or its state is lost, the next run MUST rebuild the full set of notes.

### Key Entities

- **Export folder**: The folder that the user sets for the export. It can be a full Obsidian vault or a
  sub-folder of one.
- **Card note**: One Markdown file for one card: properties at the top, then the card text and the links.
- **Entity note**: One Markdown file for one entity (technology, person, topic, organization, file). The
  cards link to it.
- **Project note**: One Markdown file for one project. The cards of the project link to it.
- **Export state**: What the export remembers about the files it made (which card, entity or project,
  which name, which content), so it can skip unchanged notes and remove old ones.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: After the export of a test database, 100% of cards have exactly one note, and 0 notes exist
  for cards that are not in the database.
- **SC-002**: Obsidian opens the export folder and reports 0 broken links in the exported notes.
- **SC-003**: A repeat run with no changes writes 0 files. A run after 1 new card on a database of 1 000
  cards writes no more than the new note plus the notes linked to it.
- **SC-004**: A new card note appears in the folder no later than one sync interval after the card is
  made, with 0 actions by the user.
- **SC-005**: On the secret test set, 0 secrets appear in exported files.
- **SC-006**: The first export of 10 000 cards finishes in under 2 minutes on the user's machine, and a
  run with no changes finishes in under 5 seconds.
- **SC-007**: A file that the user put in the export folder is still there, unchanged, after 10 export
  runs.

## Assumptions

- The export is one-way: from the database to the folder. Changes that the user makes in the notes do
  not go back to the database (intent OOS-4).
- The export folder belongs to the export. The user can still put other files in it; the export leaves
  them alone, but it overwrites its own notes when their content changes (see FR-009b).
- All namespaces and all card types are exported, including pinned profile cards. A filter by project,
  namespace or type is out of scope for this feature.
- The daemon runs the automatic export, because it already knows when cards appear. The export reads the
  database and does not write to it, so the single writer rule holds.
- Notes use plain Markdown with YAML properties and `[[...]]` wiki links. The export needs no Obsidian
  plugin and does not write Obsidian settings (the `.obsidian` folder).
- The card text in the database is already masked. The export masks it again, because the constitution
  requires redaction on every export path.
- Note language: the card text stays as the LLM wrote it (Russian or English). Labels that the export
  adds (section names) are in English.
- Manual links from the panel (origin `manual`) and auto links are exported the same way.

## Traceability *(shod-speckit)*

- **Intent**: G-2, G-3, G-5; SC-5; OOS-4
- **PRD**: US-9; FR-80; FR-20 (redaction before export); NFR-05 (only the daemon writes to the
  database); §5 feature 010
- **Deferred**: Graph view in the panel (FR-74) — after M2; two-way sync from Obsidian — out of scope
  (OOS-4); export filters by project, namespace or type — none planned yet
