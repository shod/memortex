# Feature Specification: Markdown Source

**Feature Branch**: `031-markdown-source`

**Created**: 2026-11-28

**Status**: Draft

**Input**: User description: "A markdown source for memortex: index `*.md` and `*.txt` files of
configured local folders or git repositories, with exclude globs in the config; `.git/` and the
settings bundle folder are always excluded. One file is one segment; a file longer than a threshold
is split by `##` headings. Incremental with fsnotify and `content_hash` (FR-46): an unchanged file
spends no LLM call, a file moved between folders keeps its card and updates the path, a deleted file
marks the card as stale and does not remove it. YAML frontmatter is parsed without an LLM and stored
as card fields. All text goes through internal/redact before the database. Scope comes from feature
030 (the origin of the repository, or the folder mapping). An unknown or broken file gives a counter
and a warning, and the daemon does not crash. Acceptance: a new file that arrives with `git pull` is
searchable in 5 minutes or less. Out of scope: git commits and Spec Kit files (feature 011), Gmail
and Notion. Covers FR-85, FR-20, FR-46, NFR-06; intent G-1, G-3."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Notes in a folder become searchable cards (Priority: P1)

A user keeps notes as markdown and text files in a local folder or in a git repository. The user adds
the folder (or the repository) to the local config as a markdown source. The daemon reads every
`*.md` and `*.txt` file in it, makes cards from the text, and an agent finds the content with the same
search that it uses for sessions.

**Why this priority**: This is the main value of the feature (US-12, G-1). Without it, notes and team
knowledge files are invisible to agents. All other stories build on it.

**Independent Test**: Configure one folder with a few markdown and text files, start the daemon, wait
for the first pass, and search for words from each file. The test passes when each file is found and
the result shows the file path.

**Acceptance Scenarios**:

1. **Given** a configured folder with three `*.md` files and one `*.txt` file, **When** the first pass
   finishes, **Then** a search for a word from each file returns a card that names that file.
2. **Given** a configured folder that also holds `*.pdf`, `*.png` and `*.go` files, **When** the
   daemon reads it, **Then** only the `*.md` and `*.txt` files make cards.
3. **Given** a configured git repository, **When** the daemon reads it, **Then** nothing inside
   `.git/` makes a card.
4. **Given** a configured folder that contains the settings bundle folder (feature 030), **When** the
   daemon reads it, **Then** nothing inside the bundle folder makes a card.
5. **Given** exclude globs in the config (for example `drafts/**` and `*.tmp.md`), **When** the daemon
   reads the folder, **Then** files that match a glob make no card.
6. **Given** a file of up to the size threshold, **When** the daemon reads it, **Then** the whole file
   is one segment.
7. **Given** a file above the size threshold with three `##` headings, **When** the daemon reads it,
   **Then** it becomes one segment for each `##` section, plus one for the text before the first
   heading if that text is not empty.

---

### User Story 2 - Changes arrive without waste (Priority: P1)

The user edits notes, runs `git pull`, moves files between folders and deletes old files. The daemon
notices each change by itself. A new file is searchable in 5 minutes or less. A file whose text did
not change spends no LLM call. A moved file keeps its card. A deleted file keeps its card, with a mark
that the file is gone.

**Why this priority**: The system must live on its own (G-3) and stay inside the LLM budget (SC-3,
FR-46). A source that re-cards everything on each change, or loses history on a move, is not usable
for a knowledge repository that changes every day.

**Independent Test**: Index a folder. Then add a file, change a file, touch a file without a text
change, move a file to another configured folder, and delete a file. Count the LLM calls and check the
cards after each step.

**Acceptance Scenarios**:

1. **Given** an indexed git repository, **When** `git pull` brings a new markdown file, **Then** a
   search finds its content in 5 minutes or less.
2. **Given** an indexed file, **When** its modification time changes but its text stays the same,
   **Then** no LLM call is made and its card does not change.
3. **Given** an indexed file, **When** the user changes its text, **Then** the daemon makes a new
   card for the changed segment, and segments with unchanged text spend no LLM call.
4. **Given** an indexed file, **When** the user moves it to another path in the same or in another
   configured source without a text change, **Then** the same card stays, it shows the new path, and
   no LLM call is made.
5. **Given** an indexed file, **When** the user deletes it, **Then** its card stays in the database,
   gets a "stale" mark with the time of the deletion, and is not removed.
6. **Given** a stale card, **When** a file with the same text appears again in a configured source,
   **Then** the card loses the stale mark and shows the new path, and no LLM call is made.
7. **Given** the daemon is stopped, **When** files are added, changed, moved and deleted, and the
   daemon starts again, **Then** the first pass finds all these changes with the same results as
   above.

---

### User Story 3 - Frontmatter fields without an LLM (Priority: P2)

Many notes start with a YAML frontmatter block (title, tags, owner, status, dates). The daemon reads
this block without an LLM and stores its fields on the card. The search result and the card show
them, and later features (due items, feature 033) can use them.

**Why this priority**: Frontmatter is the structured part of the note. It is cheap and exact, and the
due items feature depends on it. It is less urgent than the indexing itself.

**Independent Test**: Index files with valid frontmatter, with no frontmatter, and with broken
frontmatter. Check the card fields and the warnings.

**Acceptance Scenarios**:

1. **Given** a file with frontmatter `title`, `tags`, `owner`, `status` and `next_action_date`,
   **When** the daemon indexes it, **Then** the card holds these fields with their values, and the
   frontmatter block is not part of the text that goes to the LLM.
2. **Given** a file with a frontmatter `title`, **When** the daemon makes its cards, **Then** the file
   title is the frontmatter title, and the card view shows it next to the path.
3. **Given** a file without frontmatter, **When** the daemon indexes it, **Then** the card has no
   frontmatter fields and the file is indexed as usual.
4. **Given** a file with broken frontmatter (invalid YAML), **When** the daemon indexes it, **Then**
   the file text is still indexed, the card has no frontmatter fields, the error counter grows by one,
   and a warning names the file, the line and the column.
5. **Given** a frontmatter value that holds a secret, **When** the daemon stores the card, **Then** the
   stored value has the secret masked.

---

### User Story 4 - Team knowledge gets the right scope (Priority: P2)

A team keeps a knowledge repository that is on the allowlist of the settings bundle (feature 030). The
user also has a personal notes folder. Cards from the team repository are `team`. Cards from the
personal folder are `personal`. A team-level search never returns a personal note.

**Why this priority**: The team contour (G-6) must not open personal notes to the team. The scope rules
already exist in feature 030; this story applies them to the new source.

**Independent Test**: Configure an allowlisted team repository, an allowlisted folder name with a local
mapping, and a personal folder, all with shared words. Run team-level searches for those words. The
test passes when 0 personal cards come back.

**Acceptance Scenarios**:

1. **Given** a configured git repository whose `origin` matches the allowlist, **When** the daemon
   indexes it, **Then** its segments and cards are `team`.
2. **Given** a configured folder whose path is the local mapping of an allowlisted `folders` name,
   **When** the daemon indexes it, **Then** its segments and cards are `team`.
3. **Given** a configured folder or repository that the allowlist does not match, **When** the daemon
   indexes it, **Then** its segments and cards are `personal`.
4. **Given** a team file, **When** the user moves it to a personal folder, **Then** its card becomes
   `personal` in 5 minutes or less, and the log names the move.
5. **Given** the allowlist changes, **When** the scope recompute of feature 030 runs, **Then** the
   cards of the markdown source get the new scope without a new read of the files and without an LLM
   call.

---

### User Story 5 - Broken input does not stop the daemon (Priority: P3)

Some files are not valid text: binary data with a `.md` name, a wrong encoding, a huge log file saved
as `.txt`, a file that cannot be read because of permissions. The daemon skips each such file, counts
it, and shows a warning. Everything else keeps working.

**Why this priority**: A real notes folder always has some bad files (NFR-06). The daemon must survive
them, but this is a safety net, not the main flow.

**Independent Test**: Put binary data, a file in a wrong encoding, a file above the maximum size and an
unreadable file into a configured folder next to normal files. Check that the daemon keeps running,
that the normal files are indexed, and that `status` shows the counters.

**Acceptance Scenarios**:

1. **Given** a `.md` file with binary content, **When** the daemon reads it, **Then** it makes no card,
   the error counter grows by one, a warning names the file, and the other files are indexed.
2. **Given** a file above the maximum file size, **When** the daemon reads it, **Then** it skips the
   file with a warning, and the skip counter grows by one.
3. **Given** a file that the daemon cannot read, **When** the daemon reads the folder, **Then** it
   skips the file with a warning and tries again on the next pass.
4. **Given** a configured source path that does not exist, **When** the daemon starts, **Then** it
   shows a warning in `status` that names the path, and the other sources keep working.
5. **Given** any of these errors, **When** the user runs `status`, **Then** it shows, for each
   markdown source, the number of indexed files, skipped files and errors.

---

### Edge Cases

- A file is renamed and changed in the same step: it is a delete of the old file and a new file. The
  old card becomes stale; the new text gets a new card.
- Two files have the same text (a copy): each path has its own card; a later delete of one copy makes
  only that card stale.
- A file is saved many times in a few seconds (an editor auto-save): the daemon waits until the file
  is quiet and reads it once.
- `git checkout` of another branch changes hundreds of files at once: the daemon handles them in one
  batch, and unchanged texts spend no LLM call.
- A file above the threshold has no `##` headings: it is split at paragraph borders into parts that
  are not larger than the threshold.
- A `##` section alone is larger than the threshold: it is split at paragraph borders, in the same way.
- A `#` or `###` heading is not a split point; only `##` headings are.
- A `##` line inside a fenced code block is not a heading and is not a split point.
- A file holds only frontmatter and no text: it makes a card from the frontmatter fields only, or no
  card if the frontmatter is also empty.
- An empty file or a file with only spaces makes no card and is not an error.
- A file with a BOM, Windows line ends or mixed line ends is read as normal text.
- A symbolic link to a file or folder is not followed; it is skipped with no error.
- Two configured sources overlap (one folder is inside another): each file is indexed once, by the
  most specific source.
- The bundle folder, the Obsidian export folder or the card exchange folder is inside a configured
  source under any name: it is excluded.
- A configured source is removed from the config: its cards stay, become stale, and keep their scope.
- A file is in a team repository but is excluded by a glob: it makes no card.
- The file system watcher misses events (a network drive, a full event queue): the periodic full check
  finds the changes in 5 minutes or less.
- A file name or a file path holds a secret-like string: the path is masked before it goes to the
  database or to the log.

## Requirements *(mandatory)*

### Functional Requirements

#### Configuration

- **FR-001**: The local config MUST accept a list of markdown sources. Each source MUST have a local
  path (a folder or a git repository) and MAY have a list of exclude globs.
- **FR-002**: The system MUST index only files with the extensions `.md` and `.txt` (any case).
- **FR-003**: The system MUST always exclude `.git/` folders, the settings bundle folder (feature
  030), the configured Obsidian export folder (feature 010) and the card exchange folder (feature
  020), also when the config does not name them.
- **FR-004**: Exclude globs MUST match paths relative to the source root. A file that matches any
  exclude glob MUST make no segment and no card.
- **FR-005**: The system MUST NOT follow symbolic links.
- **FR-006**: When two sources overlap, the system MUST index each file once, in the most specific
  source.
- **FR-007**: Errors in the markdown source config MUST be reported with the file, the line and the
  column, in the same way as other `config.toml` errors. A broken source entry MUST be disabled; the
  other sources MUST keep working.

#### Segments

- **FR-008**: A file of up to the size threshold MUST be one segment.
- **FR-009**: A file above the size threshold MUST be split at `##` headings into one segment for
  each section, plus one segment for the text before the first `##` heading if it is not empty. A
  `##` line inside a fenced code block MUST NOT count as a heading.
- **FR-010**: A section or a file without `##` headings that is still above the threshold MUST be
  split at paragraph borders into parts that are not larger than the threshold.
- **FR-011**: The size threshold MUST have a default value and MUST be changeable in the config.
- **FR-012**: Each segment MUST keep the source, the file path relative to the source root, and the
  heading of its section (if any).

#### Incremental reading

- **FR-013**: The system MUST notice new, changed, moved and deleted files by file system events
  and by a periodic full check, so a change is searchable in 5 minutes or less (SC-001).
- **FR-014**: The system MUST compare the text of each segment by its content hash. A segment with an
  unchanged hash MUST NOT spend an LLM call (FR-46).
- **FR-015**: A file that disappears from one path while a file with the same content hash appears
  at another path of a configured source MUST be treated as a move: the existing card MUST stay, and
  its path MUST change to the new path, with no LLM call.
- **FR-016**: A deleted file MUST NOT remove its card. The card MUST get a stale mark with the time of
  the deletion.
- **FR-017**: Stale cards MUST stay searchable, MUST rank lower than active cards with the same match,
  and MUST show the stale mark in search results, in the card view and in MCP answers. Search MUST
  have an option to leave stale cards out.
- **FR-018**: A stale card MUST become active again when a file with the same content hash appears in
  a configured source.
- **FR-019**: A burst of changes to one file within 2 seconds MUST lead to one read of the file.
- **FR-020**: After a restart, the first pass MUST find all changes made while the daemon was stopped,
  with the same results as live events.
- **FR-021**: Removing a source from the config MUST make its cards stale; it MUST NOT delete them.

#### Frontmatter

- **FR-022**: The system MUST parse a YAML frontmatter block at the start of a file without an LLM.
- **FR-023**: The system MUST store the frontmatter fields (keys and values) on the cards of that file.
  A frontmatter `title` MUST become the title of the file item. Frontmatter `tags` MUST be added
  to the card keywords, without an LLM.
- **FR-024**: The frontmatter block MUST NOT be part of the segment text that goes to the LLM.
- **FR-025**: Broken frontmatter MUST NOT stop the indexing of the file text. It MUST grow the error
  counter and give a warning with the file, the line and the column.

#### Scope

- **FR-026**: The scope of each segment and card of the markdown source MUST come from the rules of
  feature 030: a git repository by its normalized `origin`, a folder by its local mapping of an
  allowlisted `folders` name. Every other source MUST be `personal`.
- **FR-027**: A move of a file to a source of another scope MUST change the scope of its cards at the
  next scope recompute. The move MUST be written to the log (file, old source, new source). It is
  not a scope change of a source, so it MUST NOT add a scope change record (FR-93 records changes of
  a source only).
- **FR-028**: The scope recompute of feature 030 MUST cover the markdown source, without a new read of
  the files and without an LLM call.

#### Privacy

- **FR-029**: All file text, frontmatter values and file paths MUST pass through the secret masking
  (FR-20) before they go to the database, to an LLM, to a log or to an export.

#### Failure handling

- **FR-030**: A file that is not valid text (binary content, an unknown encoding) MUST make no card,
  MUST grow the error counter, and MUST give a warning that names the file. The daemon MUST NOT crash
  (NFR-06).
- **FR-031**: A file above the maximum file size MUST be skipped with a warning and MUST grow the skip
  counter. The maximum file size MUST have a default value and MUST be changeable in the config.
- **FR-032**: A file that cannot be read MUST be skipped with a warning and MUST be tried again on
  the next pass.
- **FR-033**: A configured source path that does not exist or cannot be read MUST give a warning in
  `status` that names the path; the other sources MUST keep working.
- **FR-034**: Empty files and files with only spaces MUST make no card and MUST NOT count as errors.

#### Status and search

- **FR-035**: `status` MUST show, for each markdown source, its path, its scope, the number of indexed
  files, the number of skipped files, the number of errors, the number of stale cards, and the time of
  the last full check.
- **FR-036**: Search results and the card view MUST show the source file path of a markdown card, and
  the section heading if the card comes from a section.
- **FR-037**: Cards of the markdown source MUST be found by the existing search and MCP tools, with
  the existing speed target (top 8 cards in 100 ms or less on 10,000 cards).

### Key Entities

- **Markdown source**: A configured local folder or git repository, with its exclude globs. It has a
  scope (from feature 030) and status counters.
- **Markdown file**: A `*.md` or `*.txt` file inside a source. It has a path relative to the source
  root, an optional frontmatter block and a text body.
- **Segment**: One unit of text for card generation: a whole file, a `##` section, or a part of a
  large section. It keeps its source, path, heading and content hash.
- **Frontmatter fields**: The keys and values of the YAML block at the start of a file, stored on the
  card without an LLM.
- **Stale mark**: A mark on a card whose file is gone, with the time it went. The card stays and can
  become active again.
- **Source counters**: Per source: indexed files, skipped files, errors, stale cards, time of the last
  full check.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A new file that arrives with `git pull` in a configured repository is found by search
  in 5 minutes or less.
- **SC-002**: A second pass over an unchanged source of 1,000 files makes 0 LLM calls.
- **SC-003**: A move of 100 files without a text change makes 0 LLM calls and keeps 100% of the cards,
  with the new paths.
- **SC-004**: After a file is deleted, 100% of its cards stay in the database with a stale mark.
- **SC-005**: On a control set with secrets of all supported types in file text, in frontmatter and in
  file names, 0 secrets are found in the database and in LLM requests (intent SC-5).
- **SC-006**: On a control set of team and personal markdown sources with shared words, team-level
  queries return 0 personal cards (intent SC-8).
- **SC-007**: On a folder with binary, wrongly encoded, oversized and unreadable files, the daemon
  keeps running, 100% of the valid files are indexed, and each bad file appears in a counter and in a
  warning.
- **SC-008**: Frontmatter fields of 100% of the files with valid frontmatter are stored on their cards
  with 0 LLM calls for the parsing.
- **SC-009**: With no markdown source configured, the daemon behaves as before: the same search
  results and no new setup step (intent SC-9).

## Assumptions

- The default size threshold for one segment is 8,000 characters; the default maximum file size is
  1 MB. Both are config values. In this feature, "character" means one Unicode code point.
- SC-001 holds while the card generator runs. When the daily LLM budget is used up, the generator
  pauses (feature 005), and new files become searchable after the pause ends.
- The periodic full check runs at least every 5 minutes. It compares paths, sizes and modification
  times first, and reads only files that look changed, so it stays cheap.
- A change is found by file system events within seconds in the normal case; the full check is the
  safety net for missed events (network drives, `git` operations that replace many files).
- A git repository source is read from its working tree as it is on disk. The daemon does not run
  `git pull` itself and does not read git history (feature 011).
- Spec Kit files in a configured repository (`specs/`, `.specify/`) are indexed as plain markdown in
  this feature. The user can exclude them with globs. Special handling of Spec Kit files comes in
  feature 011.
- Stale cards stay searchable with a lower rank, because a deleted note can still hold a past
  decision (G-1). The ranking uses the same kind of demotion as an "outdated" quality rating (feature
  028).
- A move is found only when the text did not change. A move with a text change is a delete plus a new
  file.
- Card generation for the new segments uses the existing card pipeline and LLM budget (FR-40…FR-46).
  Card prompt profiles by path come in feature 032.
- Frontmatter values are stored as they are (text, numbers, dates, lists); the due items feature (033)
  reads `next_action_date` and other fields from them. This feature does not interpret dates.
- No new default exclude globs beyond `.git/` and the bundle folder. The user adds globs such as
  `node_modules/**` when needed.
- Files are read as UTF-8 (with or without a BOM). Other encodings count as "not valid text".
- The Obsidian export folder (feature 010) and the card exchange folder (feature 020) are excluded
  (FR-003), because their files are copies of existing cards; indexing them again would make
  duplicates.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3; SC-1 (search speed), SC-3 (LLM budget), SC-5 (secrets), SC-8 (team queries),
  SC-9 (no change without a source)
- **PRD**: US-12; FR-85; FR-20 (masking); FR-46 (`content_hash`); NFR-06 (broken input); FR-90…FR-93
  (scope rules applied from feature 030); NFR-01 (search speed)
- **Deferred**: git commits and Spec Kit files → feature 011; FR-86 (profiles by path),
  FR-88 (layers, packs) → feature 032; FR-87, US-14 (due items from frontmatter dates) → feature 033;
  Gmail and Notion sources (FR-82) → feature 012
