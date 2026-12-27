# Feature Specification: Card Exchange Between Instances

**Feature Branch**: `020-brain-sync`

**Created**: 2026-11-12

**Status**: Draft

**Input**: User description: "Exchange of cards between your own memortex instances through files in a cloud
folder, in both directions. (1) Each machine has a permanent instance_id; it is stored outside the database, a copy of the database does not
carry it over. The instance name is the setting `[instance] name`. (2) Each card has a permanent uid (ULID) and
origin (the instance_id of the author); the migration sets the origin of the current machine for old cards. (3) Each machine
writes only its own cards into its own folder `<sync_dir>\<instance>\` in the note format of
specs/010-obsidian-export with the fields origin and uid. (4) Each machine, on a schedule and by the command
`memortex sync-import`, reads the folders of other instances and writes cards into the database without an LLM and without the segment
queue; key (origin, uid); its own origin is skipped; changes are detected by content hash; a repeated
import changes nothing. (5) Only its origin changes a card; foreign cards are read-only.
(6) Entities merge by (kind, name), projects by slug; each machine computes auto-links itself. (7) A new
machine starts with an empty database and gets the history by import; filter by project and namespace. (8) All text
goes through internal/redact before it is written. (9) An incomplete file (OneDrive is still writing, a Files On-Demand placeholder,
bad frontmatter) is skipped with a warning in source_warnings and retried later. Questions for
clarify: deletion and tombstone; pinning, importance and manual links for foreign cards; whether the full text of the
card (atoms) is in the 010 format. A shared live database and network access are out of scope. Covers FR-84, FR-80."

## Clarifications

### Session 2026-11-12

- Q: When the origin deletes an own card, what must the other instances do? → A: Delete it too. The
  origin writes a deletion marker (tombstone) to its instance folder; the import removes the card.
- Q: The user pins a foreign card, changes its importance or adds a manual link to it. What must the
  system do? → A: Refuse it. Only the origin instance can pin, change importance or add a manual link.

## User Scenarios & Testing *(mandatory)*

The user is one person with two or more Windows machines, for example a home computer and a remote
Cloud PC. Each machine runs its own memortex daemon with its own database. The machines have no
network path to each other. They share only a folder that a cloud file client (OneDrive) keeps in sync.
The user works on a project (for example `acme-b2c`) on one machine, then continues on the other machine.
Today the agent on the second machine does not know what happened on the first machine.

Terms used in this spec:

- **Instance**: one daemon with its own database on one machine. It has a permanent instance id and a
  human name.
- **Sync folder**: a folder that the user sets in the configuration. The cloud file client copies it
  between machines. The daemon only reads and writes local files in it.
- **Instance folder**: the sub-folder of the sync folder that belongs to one instance. Only that instance
  writes to it.
- **Origin**: the instance that created a card. Only the origin changes the card.
- **Own card / foreign card**: a card whose origin is this instance / another instance.

### User Story 1 - Cards from the other machine become searchable here (Priority: P1)

The user works with an agent on the Cloud PC. The Cloud PC daemon makes cards from the sessions. Some
time later the user opens an agent on the home computer and asks about the same project. The agent finds
the cards that the Cloud PC made, as if they were made locally.

**Why this priority**: This is the reason for the feature. Without it, knowledge from one machine is lost
for the other machine.

**Independent Test**: Make cards on instance A. Point instance B to the same sync folder (a plain local
folder is enough for the test). Run an import on B. Search on B and find the cards from A with the same
title, summary, atoms, project, type and date.

**Acceptance Scenarios**:

1. **Given** instance A has 50 own cards and wrote them to its instance folder, **When** instance B
   imports, **Then** B has 50 new foreign cards with origin A, and search on B returns them.
2. **Given** B already imported the cards from A, **When** B imports again and nothing changed in A's
   folder, **Then** B makes no changes to its database.
3. **Given** A changed one own card (for example a new summary after re-carding), **When** B imports,
   **Then** B updates only that card, and its uid stays the same.
4. **Given** B imports A's cards, **When** the import ends, **Then** no LLM call happened and the daily
   LLM budget on B is unchanged.

---

### User Story 2 - Both machines exchange cards at the same time (Priority: P1)

Both machines make new cards every day. Each machine writes only its own cards to its own instance
folder and reads the folders of the other instances. After the cloud client copies the files, each
machine has all the cards.

**Why this priority**: The user works on both machines. A one-way copy covers only half of the work.

**Independent Test**: Run two instances on one shared folder. Make new cards on both. Run export and
import on both. Each instance has the union of the cards, with no duplicates, and each card keeps its
origin.

**Acceptance Scenarios**:

1. **Given** A and B both make new cards, **When** both export and import, **Then** each instance has
   all cards of both, and no card appears twice.
2. **Given** A imported a card from B, **When** A exports, **Then** A does not write B's card to A's
   instance folder.
3. **Given** a card on A has origin B, **When** the user or the daemon on A tries to change its text,
   **Then** A refuses the change, and the card on A changes only through an import from B.
4. **Given** A and B both have the entity `SQLite (tech)` and the project `acme-b2c`, **When** they
   exchange cards, **Then** each instance still has one entity `SQLite (tech)` and one project
   `acme-b2c`, and the cards from both machines are linked to them.

---

### User Story 3 - A new machine starts with the full history (Priority: P2)

The user sets up memortex on a new Cloud PC. The new instance starts with an empty database. It
imports the instance folders that are already in the sync folder and gets the history without LLM
cost. The user can limit the import to some projects or namespaces, so that personal projects do not
come to a work machine.

**Why this priority**: It replaces the copy of the database file, which is not safe for a live database
and would copy the instance id. It is needed once per machine.

**Independent Test**: Start an instance with an empty database and a sync folder that holds another
instance's folder with 1,000 cards. Set a project filter for one project. After the import, the new
instance has only the cards of that project.

**Acceptance Scenarios**:

1. **Given** a new instance with an empty database and no filter, **When** it imports, **Then** it has
   all cards from all other instance folders.
2. **Given** a filter `project = acme-b2c`, **When** the new instance imports, **Then** it has only the
   cards of `acme-b2c`, and cards of other projects are not in its database.
3. **Given** a filter by namespace `work`, **When** the new instance imports, **Then** it has only the
   cards with namespace `work`.
4. **Given** the user copied a database file from another machine, **When** the daemon starts on the
   copy, **Then** the daemon keeps the instance id of this machine, not the id of the other machine.

---

### User Story 4 - The user runs and checks the exchange by hand (Priority: P3)

The user runs one command to export and import now, without waiting for the schedule. The command and
the daemon status show how many cards were written, imported, updated and skipped, and show any problem
files.

**Why this priority**: It helps with the first setup and with problems. The scheduled exchange works
without it.

**Independent Test**: Run the command on an instance with a known sync folder and check the counts in
the output and in the status.

**Acceptance Scenarios**:

1. **Given** a configured sync folder, **When** the user runs the exchange command, **Then** the output
   shows the counts: written, imported, updated, unchanged, skipped, failed.
2. **Given** no sync folder in the configuration, **When** the user runs the command, **Then** the
   command stops with a clear message and a non-zero exit code.
3. **Given** a skipped file, **When** the user runs the status command, **Then** the status shows a
   warning with the file name and the reason.

### Edge Cases

- The cloud client is still writing a file (half a file, or a temporary name). The import skips the file,
  shows a warning and tries it again on the next run.
- A file is a cloud placeholder (Files On-Demand, the content is not on the disk). The import does not
  start a download in a loop. It skips the file with a warning that tells the user to keep the folder on
  the device.
- A file has broken frontmatter or an unknown note kind. The import skips it, counts it and shows a
  warning. It never stops the daemon.
- The cloud client makes a conflict copy (for example `name-PC2.md`). The import uses the uid in the
  file, not the file name. Two files with the same (origin, uid) and different content: the import uses
  the one with the later change time and shows a warning.
- An instance folder has the instance id of this machine (for example after a copy of the sync folder).
  The import skips the folder and shows a warning.
- Two instances have the same human name. The instance folder names stay different, because the name of
  the folder includes the instance id.
- A foreign card refers to an entity or a related card that is not imported yet (filter, or the file did
  not arrive). The card is imported. The link appears when the other card arrives.
- A file holds a secret (the other machine had an older redaction rule set). The import redacts the text
  again before the database.
- The sync folder is not available (the drive is offline, the folder was deleted). The exchange is
  skipped, a warning is shown, and the daemon keeps working.
- An own card is in the database before this feature (no uid, no origin). After the upgrade it has a uid
  and the origin of this machine, and the next export writes it.
- An instance is offline for a long time and misses a deletion. The deletion marker is still in the
  folder when it comes back, so the card is removed on the next import.
- A card was deleted on the origin, and a late cloud copy brings the old card note back. The deletion
  marker wins; the card is not imported again.
- The clocks of the machines differ. The exchange does not depend on equal clocks for correctness,
  only for the conflict-copy rule above.

## Requirements *(mandatory)*

### Functional Requirements

#### Identity

- **FR-001**: Each instance MUST have a permanent instance id that is unique across the user's machines.
  It MUST be created on the first start and MUST NOT be stored in the database file, so that a copied
  database does not copy it.
- **FR-002**: Each instance MUST have a human name from the configuration (`[instance] name`). The
  default is the machine name. The name is for display only; matching uses the instance id.
- **FR-003**: Each card MUST have a permanent uid that is unique across instances without a shared
  counter, and an origin (the instance id of its author). The uid and the origin MUST NOT change after
  the card is created, also when the card is re-made or updated.
- **FR-004**: An upgrade MUST give every card that existed before this feature a new uid and the origin
  of the current instance, without data loss.

#### Export of own cards

- **FR-005**: When a sync folder is configured, each instance MUST write its own cards to its instance
  folder and to no other folder. An instance MUST NOT write foreign cards.
- **FR-006**: The written notes MUST use the note format of specs/010-obsidian-export, plus the origin,
  the uid and every card field that search needs (title, summary, keywords, questions, atoms, type,
  namespace, project, importance, pinned, the full date and time, entities, links). An import of the
  note MUST give the same search result as the original card.
- **FR-007**: The export MUST write only changed notes, MUST write each file so that a reader never sees
  half of a new file under the final name, and MUST pass all text through redaction before writing.
- **FR-008**: The instance folder MUST hold a small file that names the instance id, the instance name
  and the format version, so that the import can check the folder.

#### Import of foreign cards

- **FR-009**: Each instance MUST import the instance folders of the other instances on a schedule and on
  a command by the user.
- **FR-010**: The import MUST write cards, entities, projects and links directly to the database. It
  MUST NOT call an LLM and MUST NOT put the text in the segment queue.
- **FR-011**: The import MUST identify a card by (origin, uid). It MUST skip cards with the origin of
  this instance. It MUST add a new card, update a changed card and leave an unchanged card as it is.
  A repeated import of the same files MUST make no change.
- **FR-012**: The import MUST merge entities by (kind, name) and projects by slug with the local ones.
  It MUST NOT import automatic links; each instance MUST compute its own automatic links for imported
  cards with the same rules as for its own cards.
- **FR-013**: The import MUST pass all text through redaction before it writes to the database.
- **FR-014**: The import MUST support an optional filter by project and by namespace in the
  configuration. Cards outside the filter MUST NOT be written to the database.
- **FR-015**: The import MUST skip a file that it cannot read completely (partial file, cloud
  placeholder, broken frontmatter, unknown format version), record a warning with the file name and the
  reason, keep the other files, and retry the file on the next run. A bad file MUST NOT stop the daemon.

#### Ownership

- **FR-016**: Only the origin MUST change the content of a card. A foreign card MUST change only through
  an import from its origin. Writes from the panel, the local API or the MCP tools to the content of a
  foreign card MUST be refused with a clear reason.
- **FR-017**: Search, MCP tools, the panel, the TUI and the Obsidian export MUST show foreign cards like
  own cards. Card details MUST show the origin instance name.
- **FR-018**: When an own card is deleted, the origin MUST write a deletion marker (tombstone) with the
  origin and the uid to its instance folder and remove the card note. When the import reads a deletion
  marker, it MUST remove the foreign card with that (origin, uid) and its links. A deletion marker for a
  card that this instance never imported MUST be ignored without a warning. The import MUST NOT bring
  back a card that has a deletion marker.
- **FR-019**: Pinning, a change of importance and a new manual link on a foreign card MUST be refused
  with a clear reason that names the origin instance. A manual link from an own card to a foreign card
  is a change of the foreign card and MUST also be refused. These actions stay available on the origin
  instance, and their result comes to the other instances through the import.

#### Control and visibility

- **FR-020**: A command MUST run export and import now and print the counts: written, imported,
  updated, unchanged, skipped, failed, and the duration. With no sync folder configured, it MUST stop
  with a clear message and a non-zero exit code.
- **FR-021**: The daemon status MUST show the last exchange time, the counts of the last run and the
  current warnings of the exchange.
- **FR-022**: The exchange MUST work when the sync folder is unavailable: it skips the run, records a
  warning, and the daemon keeps working.

### Key Entities *(include if feature involves data)*

- **Instance**: one daemon on one machine. Attributes: permanent instance id, human name. Lives outside
  the database.
- **Card identity**: the uid and origin of a card. The pair is unique across all instances. Each card
  has exactly one.
- **Instance folder**: the folder of one instance in the sync folder. Holds the notes of the instance's
  own cards, its entities and projects, and a header file with the instance id, name and format version.
- **Import state**: what this instance last imported from each other instance (per card: content hash
  and change time), so that a repeated import changes nothing.
- **Deletion marker (tombstone)**: a record in an instance folder that says "the card (origin, uid) is
  deleted", with the deletion time. Only the origin writes it.
- **Exchange warning**: a problem with one file or folder: file name, reason, time. It clears when the
  problem is gone.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: After both machines exchange cards, a search on either machine returns cards made on the
  other machine, with 0 duplicates and 0 lost cards on a test set of 1,000 cards per machine.
- **SC-002**: A card made on one machine is searchable on the other machine not later than 15 minutes
  after the cloud client delivered the file.
- **SC-003**: An import of 10,000 cards into an empty database ends in less than 2 minutes on a normal
  laptop and costs $0 in LLM calls.
- **SC-004**: A repeated import with no new files changes 0 cards and ends in less than 5 seconds for
  10,000 cards.
- **SC-005**: On the test set with secrets of all supported types, 0 secrets are in the instance folders
  and 0 secrets are in the database after the import.
- **SC-006**: On a test set with partial, placeholder and broken files, the daemon keeps working, imports
  all good files, and shows one warning for each bad file.
- **SC-007**: With a project filter, 0 cards of other projects are in the database of the importing
  instance.
- **SC-008**: A card deleted on the origin is gone from the other instance after its next import, in
  100% of cases on the test set, also when an old copy of the card note is still in the folder.

## Assumptions

- The cloud file client (OneDrive) does the copy between machines. The daemon makes no network calls for
  this feature and only reads and writes local files. This keeps constitution principle I: the user
  chooses to place the sync folder in a cloud folder, as with the Obsidian vault in feature 010.
- The user keeps the sync folder "always on this device". The daemon does not download cloud
  placeholders; it reports them (FR-015).
- The exchange reuses the note format and the incremental writer of specs/010-obsidian-export. The
  current card note already holds the summary, questions, atoms, keywords, entities and links. The
  missing parts (uid, origin, the full time of `occurred`, a format version) are added for the sync
  folder. The sync folder is separate from the user's Obsidian vault.
- Cards from other sources in later features (git, mail) get a uid and origin the same way.
- The default schedule of the exchange is the same as the sync interval of the sources.
- The source sessions (raw transcripts, segments) are not exchanged. Only cards, entities, projects and
  links are exchanged.
- Deletion markers stay in the instance folder for 30 days, then the origin removes them. An instance
  that is offline longer than that can keep a deleted card; the user can fix it with a new full import.
- Today the MCP tools and the local API read only the `personal` namespace, and a new card takes its
  namespace from its source. So the main filter for this feature is the project filter (for example
  `project = acme-b2c`). The namespace filter works, but `work` cards are useful only after a later
  feature lets the readers use the `work` namespace.
- The daily LLM budget and the cost counters stay per instance.
- All instances belong to one user. Multi-user use stays out of scope (OOS-1).

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-2, G-3, G-5; SC-4, SC-5, SC-6; OOS-1 and OOS-3 (boundaries kept)
- **PRD**: FR-84, FR-80; FR-05 (namespace and project filter); FR-20 (redaction); §6
- **Deferred**: general network access between machines (FR-54) → feature 013; live shared database →
  out of scope (OOS-3)
