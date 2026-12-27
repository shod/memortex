# Research: Card Exchange Between Instances

Decisions for [plan.md](plan.md). Requirements: [spec.md](spec.md). Flow: [exchange-flow.md](exchange-flow.md).

## R1. Where the instance id lives

- **Decision**: The instance id is a ULID in the file `<data_dir>/instance.json`
  (`{"id": "...", "created_at": "..."}`). The daemon creates it on the first start with an atomic write.
  The file is next to `memortex.db`, but it is not in the database file.
- **Rationale**: FR-001 forbids the database file only. `data_dir` is under `%LOCALAPPDATA%`, which never
  roams between machines. A copy of `memortex.db` alone does not copy the id (spec US3 scenario 4).
- **Alternatives considered**: a row in `settings` (copied with the database, rejected by FR-001);
  `%APPDATA%` next to `config.toml` (this folder can roam in a domain profile); the machine GUID from the
  registry (Windows only, and a re-imaged machine would keep the id).

## R2. Unique ids without a new module

- **Decision**: A small ULID generator in `internal/brainsync/ulid.go` (stdlib only: `crypto/rand`,
  `time`, Crockford base32, 26 characters). The store gets the generator as a function, so the store does
  not depend on `brainsync`. The same generator makes card uids and instance ids.
- **Rationale**: Constitution VIII: standard library first. A ULID is 48 bits of time plus 80 random bits.
  It needs about 40 lines. Its text order is time order, which helps in logs and file lists.
- **Alternatives considered**: `github.com/oklog/ulid/v2` (a new module for 40 lines); UUID v4 from
  `crypto/rand` (no time order); the local card id plus the instance id (the local id changes when the
  carder re-makes a card, which breaks FR-003).

## R3. Card identity in the schema and for old cards

- **Decision**: Migration `0005_brain_sync.sql` adds `cards.uid TEXT`, `cards.origin TEXT` and
  `cards.sync_hash TEXT` (NULL for own cards), and a unique index on `(origin, uid)`. SQL cannot make a
  ULID, so a Go step `store.EnsureCardIdentity(ctx, instanceID, newUID)` runs after `migrate` on every
  writer open. It sets `origin` and `uid` on every row where they are NULL, in one transaction. The daemon
  refuses to start if the step fails.
- **Rationale**: FR-004 asks for no data loss. The step is idempotent: a second run finds no NULL rows.
  The existing pre-upgrade backup (`backupBeforeUpgrade`) still runs before the migration.
- **Alternatives considered**: a SQL `randomblob` hex id (not a ULID, no time order); a `NOT NULL`
  column with a default (SQLite `ALTER TABLE` needs a constant default; it cannot be unique per row).

## R4. The uid stays the same when the carder re-makes a card

- **Decision**: Every card insert gets a uid and the own origin. `storeCardsTx` (re-carding of a batch)
  reads the uids of the old cards of the batch in `seq` order before it deletes them, and gives them to the
  new cards in the same order. A new card without an old partner gets a new uid. An old uid without a new
  partner is gone, and the export writes a tombstone for it (R8). `ReplaceProfileCards` and `ApplyReuse`
  follow the same rule. `UpdateCard` never changes `uid` or `origin`.
- **Rationale**: FR-003. Re-carding is a delete and an insert today, so the local id changes, but the
  uid must not.
- **Alternatives considered**: update the old rows in place (a large change to the carder transaction);
  a new uid on each re-carding plus a tombstone for the old one (the other machine sees a delete and an
  add; links from other cards break).

## R5. Ownership guard

- **Decision**: The store gets the own instance id at open (`store.WithInstance(id)`). Write methods
  that change a card check the origin first and return `store.ErrForeignCard` for a foreign card:
  `UpdateCard`, `DeleteCard`, `UpsertCardLink` with origin `manual` (when either card is foreign), and
  `BackfillProjects` (it skips foreign cards). Only `ApplyImport` (R9) writes foreign cards.
  `apiproto` gets the error code `foreign_card`; the API maps `ErrForeignCard` to HTTP 409 with a message
  that names the origin instance.
- **Rationale**: FR-016, FR-019. Today no API, MCP tool or panel action changes a card, pins it, changes
  its importance or adds a manual link (checked: only store tests call `UpdateCard`, `DeleteCard` and
  `UpsertCardLink`). A guard in the store protects every future caller in one place.
- **Alternatives considered**: checks in each API handler (easy to forget in a new handler); a SQLite
  trigger (it cannot know the own instance id, and its error text is not friendly).

## R6. Folder layout and note format

- **Decision**: The sync folder holds one instance folder per instance, named
  `<sanitized name>--<instance id>`. The export reuses `internal/export/obsidian` with a sync option:
  - only own cards are in the snapshot;
  - a card note has the stable name `cards/<project folder>/<uid>.md`, so a new title does not rename the
    file;
  - the frontmatter gets the machine fields: `format`, `uid`, `origin`, the full `occurred_at`, the raw
    `summary`, `keywords`, `questions`, `atoms_json`, `entities` (as `kind:display name`), the project
    name and namespace, the manual links and `body_sha256`.
  The body stays the 010 body, so the folder is readable in Obsidian. The import reads only the
  frontmatter. Entity and project notes are written as in 010; the import does not need them.
  Contract: [contracts/sync-folder.md](contracts/sync-folder.md).
- **Rationale**: FR-006 asks for the 010 format plus all search fields. Parsing the Markdown body back is
  fragile; the frontmatter of the 010 writer has only JSON-quoted scalars and lists of JSON-quoted
  strings, so a small strict reader can read it back without a YAML module (constitution VIII).
- **Alternatives considered**: a JSON file per card (not the 010 format, not readable in Obsidian);
  a full YAML module (a new dependency for a format that the project writes itself); a body parser (any
  change of the body layout would break the import).

## R7. Partial files and cloud placeholders

- **Decision**: The import checks each file in this order and skips it with a warning on the first
  failure:
  1. `platform.IsCloudPlaceholder(path)` reads the file attributes without opening the file (Windows:
     `FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS` or `FILE_ATTRIBUTE_OFFLINE`; other OS: false). A placeholder
     is never opened, so no download starts (spec edge case).
  2. Names with a temporary pattern (`~*`, `*.tmp`, `.~*`, a leading `.`) are ignored without a warning.
  3. The frontmatter must parse, `format` must be a known version, and `body_sha256` must match the body.
     A half-written file fails the hash check.
  A skipped file is not in the import state, so the next run tries it again (FR-015).
- **Rationale**: OneDrive can write a file in place, so the atomic rename on the writer side is not
  enough. The hash check finds a cut file without timing rules.
- **Alternatives considered**: wait until the size is stable for N seconds (slow, and still not safe);
  an end marker line (a cut file that ends exactly after the marker is not possible, but a hash also
  finds corrupt bytes).

## R8. Deletion markers (tombstones)

- **Decision**: The export compares the own card notes in its manifest with the snapshot. For each
  own uid that is gone, it writes `tombstones/<uid>.json` (`{"format":1,"origin":"...","uid":"...",
  "deleted_at":"..."}`) before it removes the note. On each run it removes own tombstones older than 30
  days. The import reads all tombstones of a folder first. It deletes a matching foreign card with its
  links, and records the pair in the local table `sync_tombstones`, so a late copy of the note does not
  bring the card back (FR-018, SC-008). A tombstone for an unknown card is recorded without a warning.
- **Rationale**: The manifest already tells which notes the export wrote, so the delete needs no trigger
  and no new delete hook in every store path (re-carding, profile, a future delete API).
- **Alternatives considered**: a SQLite trigger that logs deletes (it fires also on re-carding, where the
  uid lives on); a full list of live uids per instance (the import cannot tell "deleted" from "not yet
  arrived").

## R9. Import write path

- **Decision**: A new store method `ApplyImport(ctx, ImportBatch)` writes up to 500 cards per
  transaction. For each foreign instance it upserts one source (`kind = 'brain_sync'`,
  `name = 'sync:<instance id>'`) and one item per card (`external_id = uid`, `kind = 'card'`). For each card
  it:
  - finds the project by slug, or creates it with the slug, name and namespace of the note (FR-012);
  - inserts the card, or updates it in place when `sync_hash` differs (the local id stays, so local links
    stay; FR-011);
  - replaces the card entities: upsert by `(kind, normalized name)` (FR-012);
  - deletes the automatic links of the card and runs `autoLinkCardTx` again (FR-012);
  - replaces the manual links whose source is this card; a target that is not here yet goes to
    `sync_pending_links`, and every import run tries the pending links again (spec edge case).
  The import never touches segments, the queue or `llm_calls` (FR-010).
- **Rationale**: It reuses the carder graph code, so imported cards get the same automatic links as own
  cards. Chunks of 500 keep one transaction short, so readers in WAL mode are not blocked for long.
- **Alternatives considered**: one transaction per file (10,000 commits are too slow for SC-003); one
  transaction for all cards (a long writer lock).

## R10. Fast repeated import

- **Decision**: The table `sync_files` keeps per file: instance id, relative path, size, change time,
  file hash, uid. A file with the same size and change time is not read. A file with a new size or time
  is read; when its hash is the same, only the row is updated. The card is written only when the hash
  differs from `cards.sync_hash`.
- **Rationale**: SC-004 (10,000 unchanged files in less than 5 s). A directory walk with `os.ReadDir`
  gives size and time without a read.
- **Alternatives considered**: hash every file every run (about 10,000 reads, slower on OneDrive);
  a manifest of the other instance (it can be older than the notes when OneDrive copies files in a
  different order).

## R11. Conflict copies and an own folder

- **Decision**: The import groups files by `(origin, uid)` from the frontmatter, not by name. When two
  files have the same pair and different hashes, the one with the later change time wins, and the import
  raises a warning `conflict_copy` for the other. A folder whose header has the own instance id gets a
  warning `own_instance_folder` and is skipped. A folder without a valid header gets `bad_header`.
- **Rationale**: Spec edge cases. OneDrive names conflict copies `<name>-<PC name>.md`.

## R12. Where the exchange runs and how the user starts it

- **Decision**: A new runner in `internal/app/exchange.go`, like the export runner of 010. It runs at
  start, every 15 minutes, and 30 s after `card.created` (debounce). One run is: export of own cards,
  then import. The export part reads through a `ReadOnly` store; the import writes through the daemon
  writer store (constitution IV). A lock file `.memortex-exchange.lock` in the own instance folder
  serializes runs.
  The command is `memortex exchange [--json]`. When the daemon runs, the command calls the new API
  endpoint `POST /exchange` and prints the result. When the daemon does not run, the command takes the
  daemon lock and runs the exchange in its own process.
- **Rationale**: FR-009, FR-020, SC-002 (15 minutes). The name `exchange` is used because the command
  runs both directions; `sync` already means the source sync (`POST /sync`). The spec input named the
  command `sync-import`; `exchange` covers export and import, as FR-020 asks.
- **Alternatives considered**: a scheduler job per foreign source (the scheduler runs collectors per
  source; the exchange is one run over all folders); a command that works only with a stopped daemon
  (bad for the first setup on a running machine).

## R13. Status and warnings

- **Decision**: Table `exchange_state` (one row: last start, last end, counts, last error) and table
  `exchange_warnings` (one row per file or folder: instance folder, relative path, kind, message, time).
  A warning row is removed when the file imports well, or when the file is gone. `memortex status`,
  the API status and the panel status show the block "Exchange". Foreign instance sources
  (`kind = 'brain_sync'`) are not scheduled: the scheduler skips this kind without a warning.
- **Rationale**: FR-021 needs one warning per file (SC-006). `source_warnings` allows one warning per
  `(source, kind)`, so it cannot hold one row per file.

## R14. Configuration

- **Decision**: New keys:

  ```toml
  [instance]
  name = "home-pc"            # default: the machine name

  [sync]
  dir = 'C:\Users\me\OneDrive\memortex-sync'   # empty or absent: exchange off
  import_projects = ["acme-b2c"]                 # optional filter (FR-014)
  import_namespaces = ["personal"]               # optional filter (FR-014)
  ```

  `sync.dir` follows the rules of `export.obsidian_dir` (absolute, not a drive root, not inside
  `data_dir`) and must not be the Obsidian export folder. Contract:
  [contracts/sync-config.md](contracts/sync-config.md).
- **Rationale**: The spec input names `[instance] name`. A changed filter applies to the next import;
  cards that were imported before stay (the user can start again with an empty database).

## R15. Redaction

- **Decision**: The export uses the redaction of the 010 renderer for all text, including the new
  frontmatter fields. The import runs `redact.Default()` on every text field of every card (title,
  summary, keywords, questions, atom texts, entity names, project name) before `ApplyImport`.
- **Rationale**: Constitution II, FR-007, FR-013, SC-005. The other machine can have an older rule set.
