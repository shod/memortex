# Research: Obsidian Export

## R1 — Where the export runs

- **Decision**: In the daemon, as a Runner next to the scheduler and the carder, plus a CLI command
  that runs the same function once.
- **Rationale**: The daemon knows when cards appear (FR-013, intent G-3). The command covers the first
  export and recovery (US 4).
- **Alternatives considered**: A separate `brain-export` binary (more setup for the user); an export
  through the local API (the API is optional and off when `api_port = 0`).

## R2 — How the export finds changes

- **Decision**: Each run reads a full snapshot, renders all notes in memory, and compares a SHA-256 hash
  of each note with the hash in the manifest. A note is written when the hash differs or the file is
  missing (one `os.Stat` per note).
- **Rationale**: A new card changes other notes too (links go both ways, FR-005). A full render catches
  every change with one simple rule. 10 000 notes of about 2 KB render and hash in well under a second.
- **Alternatives considered**: Track `cards.updated_at` and changed links (needs change tracking for
  links and entities, many edge cases); a new table with export state (FR-018 forbids writes).

## R3 — Where the export state lives

- **Decision**: A JSON manifest `.memortex-export.json` in the export folder:
  `{version, notes: {<relative path>: {kind, key, hash}}}`.
- **Rationale**: The state goes with the folder. A lost folder or manifest gives a full export (FR-019).
  Obsidian hides dot files. The export writes no database row (FR-018).
- **Alternatives considered**: State in `%LOCALAPPDATA%` (gets out of sync when the user moves or wipes
  the folder); a table in SQLite (breaks FR-018).

## R4 — Which files the export may remove

- **Decision**: Only files listed in the manifest. Before the export writes a new path, it saves the
  manifest with the path as `pending`. After the writes, it saves the final manifest.
- **Rationale**: A crash between a write and the manifest save must not leave an unknown file that the
  export never removes. User files are never in the manifest, so they stay (FR-012, SC-007).
- **Alternatives considered**: A marker property in each note (the export must read every file to find
  its own); remove all files in `cards/` (removes user files).

## R5 — Frontmatter writer

- **Decision**: A small writer in the package. Scalars are written as JSON strings (`encoding/json`),
  which are valid YAML double-quoted scalars. Lists are YAML block lists of JSON strings. Numbers and
  booleans are plain.
- **Rationale**: Obsidian reads YAML 1.2 properties. JSON strings escape quotes, backslashes, colons, `#`
  and new lines safely. No new module (Constitution VIII).
- **Alternatives considered**: `gopkg.in/yaml.v3` (a new module for a few fields; archived upstream).

## R6 — Atomic writes on Windows

- **Decision**: Write to `<name>.tmp-<random>` in the same folder, `Sync`, close, then `os.Rename` over
  the target. On error, remove the temp file. A locked target gives an error for this note only.
- **Rationale**: `os.Rename` on Windows uses `MoveFileEx` with `MOVEFILE_REPLACE_EXISTING`, so the target
  is replaced in one step (FR-015). A failed note keeps its old manifest hash, so the next run tries
  again (FR-016).
- **Alternatives considered**: Direct `os.WriteFile` (half-written note after a crash).

## R7 — File and folder names

- **Decision**: Card note: `<title> (c<id>).md`. Entity note: `<display name> (<kind>).md`. Project note:
  `<project name> (project).md`. The title is cut to 80 runes at a word end. Characters
  `\ / : * ? " < > | # ^ [ ] %` and control characters become a space; runs of spaces become one; a
  trailing dot or space is removed. A Windows reserved base name (`CON`, `PRN`, `AUX`, `NUL`, `COM1`–`9`,
  `LPT1`–`9`) gets a `_` prefix. An empty result becomes `untitled`. Folder names for projects use the
  slug with the same rules. Names are unique case-insensitively; a clash adds the entity id
  (`(tech 42)`).
- **Rationale**: Valid on Windows and Linux, and valid as `[[...]]` targets (FR-009). Kind suffixes keep
  names unique across the vault, so links need no path. With the 80-rune cap, the relative path is at
  most about 130 characters, which leaves room for the export folder under the 260 limit.
- **Alternatives considered**: id-only names (rejected in clarify); path links `[[cards/x/y]]` (the
  export folder may be a sub-folder of a vault, so the vault root is unknown).

## R8 — Redaction

- **Decision**: The snapshot builder in the export package passes every text field (title, summary,
  keywords, questions, atoms, entity names, project name, source title and location) through
  `redact.Default().Redact` before rendering and naming.
- **Rationale**: Constitution II requires redaction on every export path, even when the database text is
  already masked. The file name comes from the redacted title, so a name can hold `[REDACTED:...]`, which
  the name rules turn into `REDACTED ...`.
- **Alternatives considered**: Trust the stored text (breaks the principle; a rule added later would not
  apply to old cards).

## R9 — Triggers in the daemon

- **Decision**: The export Runner has a `Wake()` method. The carder emitter calls it on `card.created`,
  and the scheduler event receiver calls it on `sync.finished`. A wake starts a run after a 30 s quiet
  time (debounce). The Runner also runs once at start and every 60 min.
- **Rationale**: One run after a burst of cards instead of one per card. New cards appear within one sync
  interval (FR-013, SC-004). The hourly run catches changes from other paths (for example a settings
  change or a manual link) without new event wiring.
- **Alternatives considered**: Poll every minute (wasted work in idle, NFR-03); export inside the carder
  transaction (couples the carder to files).

## R10 — Store access

- **Decision**: The export Runner opens its own `store.ReadOnly` store at start. The snapshot method
  `(*Store).ExportSnapshot(ctx)` reads all rows inside one read transaction.
- **Rationale**: The daemon store has one connection (`ReadWrite`). A read-only store reads in parallel in
  WAL mode (NFR-05). One transaction gives a consistent view, so every link target is in the same
  snapshot (FR-008).
- **Alternatives considered**: Reuse the daemon store (a 1–2 s read would block the carder writes).

## R11 — Daemon run and command run at the same time

- **Decision**: Both take `platform.AcquireLock` on `<export dir>/.memortex-export.lock`. The daemon
  Runner skips the run when the lock is busy and tries on the next trigger. The command waits up to 60 s
  for the lock, then exits with a clear message.
- **Rationale**: Two writers in one folder could remove each other's new files (US 4 scenario 3). The
  platform lock already works on Windows and Linux.
- **Alternatives considered**: The command only asks the running daemon (needs the API).

## R12 — Logs and errors

- **Decision**: A run logs one info record `export.finished` with counts (`written`, `updated`,
  `removed`, `unchanged`, `failed`) and the duration. A failed note logs a warning with the note kind,
  the card or entity id and the error class, never the path or the title. A failed run (no folder, no
  rights) logs one warning and the daemon goes on.
- **Rationale**: File names hold card titles; 002 FR-026 keeps card text out of logs. FR-016 asks for a
  warning with the reason.
- **Alternatives considered**: A new SSE event (`export.finished` is not in FR-61; can come later).
