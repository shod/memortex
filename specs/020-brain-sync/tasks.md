# Tasks: Card Exchange Between Instances

**Input**: Design documents from `/specs/020-brain-sync/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/sync-folder.md,
contracts/sync-config.md, contracts/exchange-cli.md, quickstart.md

**Tests**: Included. The constitution (VI) requires test-first for core logic. Write each test task
before its implementation task and see it fail first. A test task may add a compile stub (zero values)
of the API it tests, so the package builds.

**Organization**: Tasks are grouped by user story so each story can be built and tested alone.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: The user story of the task (US1, US2, US3, US4)
- Each description names the exact file path

## Path Conventions

- Store: `internal/store/`, migrations in `internal/store/migrations/`
- Exchange logic: `internal/brainsync/` (new); 010 writer: `internal/export/obsidian/`
- Wiring: `internal/app/`; API: `internal/api/`, `internal/apiproto/`, `internal/apiclient/`
- Decisions: `specs/020-brain-sync/research.md` (R1–R15); schema and types: `data-model.md`
- Contracts: `contracts/sync-folder.md`, `contracts/sync-config.md`, `contracts/exchange-cli.md`

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: The new package and its architecture rule.

- [x] T001 Add the component `brainsync: { in: internal/brainsync/** }` with the comment `# card exchange between instances (feature 020, plan.md); needs human approval` to `.go-arch-lint.yml`, and the rule `brainsync: mayDependOn: [store, redact, export, platform]`. Allow `app` to use it (it has `anyProjectDeps`). Create `internal/brainsync/doc.go` with the package comment: "Package brainsync exchanges cards between instances through a shared folder (feature 020)." Run `mise run check`; it must pass.
- [x] T002 [P] Create the fixture folder `internal/brainsync/testdata/` with a `README.md` that lists the planned fixtures: `good/` (valid instance folder), `partial/`, `badfm/`, `unknownformat/`, `conflict/`, `tombstone/`, `secrets/`. The fixtures themselves come with the tests that use them.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Instance id, card identity, schema version 5, configuration, the cloud placeholder check
and the frontmatter reader. Every story needs them.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T003 [P] Write the failing tests in `internal/brainsync/ulid_test.go` for `NewULID(now time.Time) string` (research R2): the result has 26 characters of the Crockford base32 alphabet `0123456789ABCDEFGHJKMNPQRSTVWXYZ`; two ids made at a later millisecond sort after earlier ids (text order = time order); 10,000 ids made in one millisecond are all different; add `ValidULID(s string) bool` with table cases (good, 25 chars, 27 chars, lower case, `I`, `L`, `O`, `U`). Add a compile stub in `internal/brainsync/ulid.go`.
- [x] T004 Implement `NewULID`, `NewULIDNow() string` (= `NewULID(time.Now())`, the uid maker for `store.WithInstance`) and `ValidULID` in `internal/brainsync/ulid.go` with stdlib only: 48 bits of Unix milliseconds plus 80 bits from `crypto/rand`, Crockford base32 upper case. Make the T003 tests pass.
- [x] T005 [P] Write the failing tests in `internal/brainsync/instance_test.go` for `LoadOrCreateInstance(dataDir, name string) (Instance, error)` (research R1, data-model "Instance"): a missing `<data_dir>/instance.json` is created with a valid ULID `id` and `created_at` and the file is written by temp file plus rename; a second call returns the same id; a file that does not parse returns an error and the file is not changed ("it never makes a new id silently"); `Instance.Name` is the given name. Add tests for `FolderName(inst Instance) string` = `<sanitized name>--<id>` (use the 010 name rules from `obsidian.FolderName`) and for `ParseFolderName(dir string) (id string, ok bool)`. Add compile stubs in `internal/brainsync/instance.go`.
- [x] T006 Implement `Instance`, `LoadOrCreateInstance`, `FolderName` and `ParseFolderName` in `internal/brainsync/instance.go`. Make the T005 tests pass.
- [x] T007 Create `internal/store/migrations/0005_brain_sync.sql` (schema version 5, data-model.md): `ALTER TABLE cards ADD COLUMN uid TEXT`, `origin TEXT`, `sync_hash TEXT`; `CREATE UNIQUE INDEX idx_cards_origin_uid ON cards(origin, uid)`; tables `sync_instances`, `sync_files` (PK `(instance_id, rel_path)`), `sync_tombstones` (PK `(origin, uid)`), `sync_pending_links` (PK of all five columns), `exchange_state` (`id INTEGER PRIMARY KEY CHECK (id = 1)`), `exchange_warnings` (`UNIQUE (folder, rel_path)`) with the columns of data-model.md. Use a header comment in the style of `0003_carder.sql`. Extend `internal/store/migrate_test.go` and `internal/store/schema_test.go`: a store at version 4 with cards migrates to 5 with no data loss and a backup file.
- [x] T008 Write the failing tests in `internal/store/identity_test.go` (research R3, FR-004): open a store with `WithInstance("A…", gen)`; cards created before identity (insert rows with NULL `uid`/`origin` by SQL) get `origin = A` and a uid from `gen` after `EnsureCardIdentity(ctx)`, which returns the count; a second call returns 0; `CreateCard`, `ApplyCardResult`, `RecordOutcome`, `ReplaceProfileCards` and `ApplyReuse` set `uid` and `origin = A` on new cards; a writer store without `WithInstance` refuses a card insert with `ErrNoInstance`; `Card` scans carry `UID`, `Origin`, `SyncHash`. Add compile stubs in `internal/store/identity.go`.
- [x] T009 Implement in `internal/store/identity.go`: the `Option` `WithInstance(id string, newUID func() string)`, `ErrNoInstance`, `EnsureCardIdentity` (one transaction, only rows `WHERE uid IS NULL OR origin IS NULL`). Add `UID`, `Origin`, `SyncHash` to `Card` and to `cardColumns`/`scanCard`/`cardArgs` in `internal/store/cards.go`; set them in `insertCardTx` (`internal/store/cardresult.go`) and `CreateCard`. Call `EnsureCardIdentity` after `migrate` in the writer open path of `internal/store/store.go`; a failure fails the open. Make the T008 tests pass and keep all store tests green.
- [x] T010 Write the failing test in `internal/store/cardresult_test.go` for research R4 (FR-003): a batch carded into 3 cards and then re-carded into 2 cards keeps the uids of the first two old cards in `seq` order; re-carding into 4 cards keeps the 3 old uids and gives a new uid to the fourth; `ReplaceProfileCards` and `ApplyReuse` keep the uid of a replaced card the same way (add cases in `internal/store/profile_test.go` and `internal/store/queue_reuse_test.go`).
- [x] T011 Implement uid reuse in `storeCardsTx` (`internal/store/cardresult.go`): before `DELETE FROM cards WHERE batch_id = ?`, read the old uids `ORDER BY seq` and give them to the new cards by index; the same in `internal/store/profile.go` and `ApplyReuse` in `internal/store/queue.go`. `UpdateCard` never changes `uid` or `origin`. Make the T010 tests pass.
- [x] T012 [P] Write the failing config tests in `internal/config/config_test.go` with TOML fixtures in `internal/config/testdata/` (contract `contracts/sync-config.md`): `[instance] name` default is `os.Hostname()`; a name of 0 or more than 64 characters after trim is an error with line and column; `[sync] dir` absent or `""` means off; a relative dir, a drive root, a dir inside `data_dir`, and a dir equal to or inside `export.obsidian_dir` are errors that name `sync.dir`; `import_projects` and `import_namespaces` are read as lists. Add compile stubs in `internal/config/config.go`.
- [x] T013 Implement the keys in `internal/config/config.go`: raw tables `rawInstance`, `rawSync`; `Config.InstanceName`, `Config.SyncDir`, `Config.SyncImportProjects`, `Config.SyncImportNamespaces`; validation that reuses `checkExportShape` and `CheckExportDir`. Make the T012 tests pass.
- [x] T014 [P] Write the failing test `internal/platform/cloudfile_test.go` for `IsCloudPlaceholder(path string) (bool, error)` (research R7): a normal file returns false; a missing file returns an error with `fs.ErrNotExist`. On Windows add a table test of the attribute check function `placeholderAttrs(attrs uint32) bool` for `FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS` (0x400000), `FILE_ATTRIBUTE_OFFLINE` (0x1000) and a plain archive file (0x20).
- [x] T015 Implement `internal/platform/cloudfile_windows.go` (`windows.GetFileAttributes`, no file open, so no download starts) and `internal/platform/cloudfile_other.go` (stat only, always false). Make the T014 tests pass on both platforms.
- [x] T016 [P] Write the failing tests in `internal/brainsync/frontmatter_test.go` for `ParseFrontmatter(raw []byte) (fm Frontmatter, body []byte, err error)` (research R6): it reads the subset that the 010 YAML writer makes (`internal/export/obsidian/yaml.go`): `key: <JSON scalar>`, `key: <bare number|true|false|date>`, `key: []`, and `key:` followed by `- <JSON string>` lines; CRLF input works; unknown keys are kept and ignored; a missing closing `---`, a bad JSON string and a tab indent are errors; `body` is every byte after the closing `---` line. Use a note rendered by `obsidian.RenderCard` as one round-trip case.
- [x] T017 Implement `Frontmatter` (map of scalars and string lists with typed getters `String`, `Int`, `Bool`, `List`) and `ParseFrontmatter` in `internal/brainsync/frontmatter.go`. Make the T016 tests pass.

**Checkpoint**: Every card has a stable uid and origin; the daemon config knows the instance name and the
sync folder. No exchange runs yet.

---

## Phase 3: User Story 1 - Cards from the other machine become searchable here (Priority: P1) 🎯 MVP

**Goal**: Instance A writes its own cards to its instance folder; instance B imports them without an
LLM, and B search finds them.

**Independent Test**: Make cards on store A, run the exchange of A and then of B on one `t.TempDir()`
sync folder, and search on B: the cards of A are found with the same title, summary, atoms, project,
type and date (spec US1).

### Tests for User Story 1

- [x] T018 [P] [US1] Write the failing golden tests in `internal/export/obsidian/render_test.go` for the sync mode of `RenderCard` (contract `contracts/sync-folder.md` "Card note"): with `RenderOptions{Sync: true}` the frontmatter has `format: 1`, `uid`, `origin`, `project_name`, `occurred_at` (full UTC time), `title`, `summary`, `keywords_raw`, `questions_raw`, `atoms_json`, `entity_refs` (`kind:display name`), `links` (manual outgoing links only, `<relation> <uid>@<origin>`) and `body_sha256` (hex SHA-256 of all bytes after the closing `---` line); the file name is `cards/<project folder>/<uid>.md`; without the option the output is byte-equal to the current golden files. Add golden files `internal/export/obsidian/testdata/sync_card*.md`.
- [x] T019 [P] [US1] Write the failing tests in `internal/store/export_test.go` for `ExportSnapshot(ctx, ExportOptions{OwnOnly: true})`: only cards with `origin` = own instance id are in `Cards`; `ExportCard.Card` carries `UID` and `Origin`; `ExportLink` carries `OtherUID`, `OtherOrigin` and `Manual` (link origin `manual`); entities and projects are those of the selected cards. Keep the existing callers working with the zero options.
- [x] T020 [P] [US1] Write the failing tests in `internal/brainsync/note_test.go` for `ParseCardNote(raw []byte, folderInstanceID string) (ParsedNote, error)` (data-model "Validation rules"): a good note gives all fields; a body hash mismatch returns `ErrPartial`; a missing required key (`shodbrain: card`, `format`, `uid`, `origin`, `type`, `namespace`, `occurred_at`, `importance`, `pinned`, `title`, `summary`, `body_sha256`) returns `ErrBadFrontmatter`; `format` ≠ 1 returns `ErrUnknownFormat`; `origin` ≠ folder instance id returns `ErrBadFrontmatter`; "`uid` and `origin`: 26 Crockford base32 characters"; "`importance`: 1..4"; "`title`, `summary` not empty"; every text field (title, summary, keywords, questions, atom texts, entity names, project name) passes `redact.Default()` (FR-013, R15). Add fixtures in `internal/brainsync/testdata/good/` and `testdata/partial/`.
- [x] T021 [P] [US1] Write the failing tests in `internal/store/syncimport_test.go` for `ApplyImport(ctx, ImportBatch) (ImportReport, error)` (research R9): a batch of 3 new cards of instance B creates one source `kind = 'brain_sync'`, `name = 'sync:<B id>'`, one item per card (`kind = 'card'`, `external_id = uid`), cards with `origin = B`, `sync_hash` set, and their entities by `(kind, normalized name)`; the cards are found by `SearchCandidates`; a second apply of the same batch reports `Unchanged 3` and changes no row (FR-011); a changed hash updates the card in place with the same local id and uid; no row is added to `segments` or `llm_calls` (FR-010); a card with `origin` = own instance id is refused; `sync_files` rows are written for the files of the batch; `SyncFileStates(ctx, instanceID)` returns them.
- [x] T022 [P] [US1] Write the failing tests in `internal/brainsync/scan_test.go` for `Scan(ctx, syncDir string, self Instance, states map[string]map[string]store.SyncFile) (ScanResult, error)` (research R7, R10): it finds foreign instance folders by header and name; it skips the own folder; it reads only files that are new or have a new size or change time; a file with the same hash as its state is reported unchanged; a partial file gives a `partial` warning and no state row (so it is retried); temporary names (`~*`, `*.tmp`, leading `.`) are ignored without a warning; a placeholder (inject `isPlaceholder` as a func field for the test) gives a `placeholder` warning and the file is never opened.
- [x] T023 [P] [US1] Write the failing tests in `internal/brainsync/export_test.go` for `Export(ctx, snap store.ExportSnapshot, syncDir string, self Instance) (ExportReport, error)`: it writes `instance.json` (`format`, `instance_id`, `name`, `written_at`) and the sync-mode notes into `<syncDir>/<FolderName(self)>/`; a second run writes nothing; it never writes outside the own instance folder (FR-005).
- [x] T024 [US1] Write the failing end-to-end test `TestOneWayExchange` in `internal/brainsync/twoinstances_test.go`: stores A and B (two `t.TempDir()` databases with `WithInstance`), 50 cards on A with `storetest.SeedCards`; `Run` on A, then `Run` on B; B has 50 cards with origin A and the same title, summary, atoms, project slug, type and `occurred_at`; B search finds them; `llm_calls` on B is empty (US1 scenarios 1, 2, 4); after a summary change on A and a new run on A and B, B shows `updated 1` and the same uid (scenario 3).

### Implementation for User Story 1

- [x] T025 [US1] Implement the sync mode in `internal/export/obsidian/render.go` and `internal/export/obsidian/sync.go`: `RenderOptions{Sync bool}`, the new frontmatter fields with the existing YAML writer (`yaml.go`), the uid file name, `body_sha256`; `Export` gets `ExportOptions{Sync bool}` and returns in `Report.RemovedCardKeys` the card keys whose notes it removed (for tombstones in US2). Redaction stays as in 010 (R8 of 010). Make the T018 tests pass.
- [x] T026 [US1] Implement `ExportOptions{OwnOnly bool}` and the new card and link fields in `internal/store/export.go` (the store knows the own id from `WithInstance`; a `ReadOnly` store gets it through `WithInstance` too). Make the T019 tests pass.
- [x] T027 [US1] Implement `ParsedNote` and `ParseCardNote` in `internal/brainsync/note.go` on top of `ParseFrontmatter`, with the error values `ErrPartial`, `ErrBadFrontmatter`, `ErrUnknownFormat` and redaction of every text field. Make the T020 tests pass.
- [x] T028 [US1] Implement in `internal/store/syncimport.go`: the types `ImportBatch`, `ImportCard`, `ImportProject`, `ImportEntity`, `ImportLink`, `SyncFile`, `ImportReport`; `ApplyImport` (chunks of 500 cards per transaction, research R9: source and item upsert, project by slug with `ensureProjectTx`, card insert or update in place when `sync_hash` differs, replace `card_entities`, delete the `auto` links of the card and run `autoLinkCardTx`, write `sync_files` rows, upsert `sync_instances`); `SyncFileStates`. Make the T021 tests pass.
- [x] T029 [US1] Implement `Scan`, `ScanResult` (batches per instance, warnings `[]Warning{Folder, RelPath, Kind, Message}`, counts) in `internal/brainsync/scan.go` with `os.ReadDir` walks, the size and change-time check, the hash check and `platform.IsCloudPlaceholder`. Make the T022 tests pass.
- [x] T030 [US1] Implement `Export` in `internal/brainsync/export.go`: write the header file atomically, call `obsidian.Export` with `ExportOptions{Sync: true}` on the instance folder. Make the T023 tests pass.
- [x] T031 [US1] Implement `Run(ctx, Deps) (Report, error)` in `internal/brainsync/exchange.go`: `Deps{Self Instance; SyncDir string; Filter Filter; Snapshot func(ctx) (store.ExportSnapshot, error); Writer *store.Store}`; one run is export, then scan, then `ApplyImport` per instance batch; `Report` holds the export and import counts, the warnings and the duration. Make the T024 test pass.
- [x] T032 [US1] Wire the exchange into the daemon in `internal/app/exchange.go` and `internal/app/run.go`: load the instance with `brainsync.LoadOrCreateInstance(cfg.DataDir, cfg.InstanceName)` before the store opens and pass `store.WithInstance(inst.ID, brainsync.NewULIDNow)` to the writer and the `ReadOnly` stores (also in `internal/app/export.go`, `cli.go` paths that open a writer); when `cfg.SyncDir` is set, start an exchange runner built like `exportRunner` (run at start, every 15 minutes, 30 s after a Wake); a run takes the lock `.memortex-exchange.lock` in the own instance folder (`platform` lock as in 010); `card.created` in `internal/app/carder.go` wakes it. A failed run logs a safe warning and the daemon keeps working. Add tests in `internal/app/exchange_test.go` with a fake clock (start run, timer run, debounce, a failing run does not stop the runner).
- [x] T033 [US1] Skip sources of kind `brain_sync` in `internal/app/scheduler/scheduler.go` without the "no job factory" warning, and add `brain_sync` to `sourceKinds` in `internal/store/sources.go`. Add a case to `internal/app/scheduler/scheduler_test.go`.

**Checkpoint**: One-way exchange works end to end; B finds A's cards; no LLM call on B.

---

## Phase 4: User Story 2 - Both machines exchange cards at the same time (Priority: P1)

**Goal**: Both instances export and import; each has the union of cards with no duplicates; foreign
cards are read-only; deletions travel; entities and projects merge; the origin is visible.

**Independent Test**: Two stores on one sync folder, new cards on both, exchange on both: each has all
cards once, each card keeps its origin, foreign writes are refused (spec US2).

### Tests for User Story 2

- [x] T034 [P] [US2] Write the failing test `TestTwoWayExchange` in `internal/brainsync/twoinstances_test.go`: A and B both make cards with the shared entity `SQLite (tech)` and the project `acme-b2c`; after export and import on both, each store has all cards once, each card keeps its origin, each store has one entity `(tech, sqlite)` and one project `acme-b2c` linked to the cards of both machines (US2 scenarios 1, 4); after the import, A's instance folder holds no note with origin B (scenario 2); automatic links exist on both sides and are not in any note.
- [x] T035 [P] [US2] Write the failing test `TestForeignCardWritesRefused` in `internal/store/identity_test.go` (research R5, FR-016, FR-019): on a foreign card, `UpdateCard` (text change, `Pinned = true`, a new importance), `DeleteCard` and `UpsertCardLink` with origin `manual` (foreign card as source or as target, own card as source) return an error that `errors.Is(err, ErrForeignCard)` and `errors.As` to `*ForeignCardError{Origin, Name}` with the name from `sync_instances`; an `auto` link to a foreign card is allowed; `BackfillProjects` does not change a foreign card.
- [x] T036 [P] [US2] Write the failing tests for deletion (research R8, FR-018, SC-008): in `internal/brainsync/export_test.go`, a run after an own card is deleted writes `tombstones/<uid>.json` (`format`, `origin`, `uid`, `deleted_at`) before the note is removed, and a tombstone older than 30 days is removed by the next run; in `internal/store/syncimport_test.go`, a batch with a tombstone deletes the foreign card and its links, records `(origin, uid)` in `sync_tombstones`, and a later batch with the old note does not insert it again; a tombstone for an unknown card is recorded without a warning; in `internal/brainsync/scan_test.go`, a tombstone in the same folder wins over a note with the same pair.
- [x] T037 [P] [US2] Write the failing tests for manual links and pending links in `internal/store/syncimport_test.go`: an imported card with `links: ["fixes <uid>@<origin>"]` gets the manual link when the target is present; when the target is absent, the link goes to `sync_pending_links` and is made by the import run that brings the target; a changed note replaces the manual links of its card.
- [x] T038 [P] [US2] Write the failing tests for conflict copies and folder checks in `internal/brainsync/scan_test.go` (research R11): two files with the same `(origin, uid)` and different hashes → the file with the later change time is imported and the other gets a `conflict_copy` warning; a folder whose header has the own instance id gets `own_instance_folder` and is skipped; a folder with a missing or bad header, or a header id that does not match the folder name, gets `bad_header`. Add fixtures `internal/brainsync/testdata/conflict/` and `testdata/tombstone/`.
- [x] T039 [P] [US2] Write the failing tests for the origin in card details: `CardDetail` in `internal/store/mcpread_test.go` and `CardGraph` in `internal/store/apiread_test.go` carry the origin id, name and `own`; `apiproto.CardOrigin` encodes as `{"id","name","own"}` in `internal/apiproto/types_test.go`; the MCP `get_card` text in `internal/mcpserver/format_test.go` has `Origin: cloudpc` only for a foreign card (FR-017).

### Implementation for User Story 2

- [x] T040 [US2] Implement the ownership guard in `internal/store/identity.go`, `internal/store/cards.go` (`UpdateCard`, `DeleteCard`), `internal/store/graph.go` (`UpsertCardLink` with origin `manual`) and `internal/store/backfill_projects.go` (`AND cards.origin = <own id>`); `ForeignCardError.Error()` = `card belongs to instance "<name>"; change it there`. Add `CodeForeignCard = "foreign_card"` in `internal/apiproto/errors.go` and the mapping to HTTP 409 in the API error helper in `internal/api/`. Make the T035 tests pass.
- [x] T041 [US2] Implement tombstones: in `internal/brainsync/export.go` write a tombstone for each uid in `Report.RemovedCardKeys` (atomic write) and prune own tombstones older than 30 days; in `internal/brainsync/scan.go` read `tombstones/*.json` first and drop notes with a tombstoned pair; in `internal/store/syncimport.go` delete the card, its links and its `sync_files` row and insert into `sync_tombstones`; never insert a pair that is in `sync_tombstones`. Make the T036 tests pass.
- [x] T042 [US2] Implement manual links and `sync_pending_links` in `internal/store/syncimport.go` (resolve pending rows at the end of each `ApplyImport`), and the manual link export fields in `internal/store/export.go`. Make the T037 tests pass.
- [x] T043 [US2] Implement the conflict-copy rule and the folder header checks in `internal/brainsync/scan.go`. Make the T038 tests pass.
- [x] T044 [US2] Implement the origin in card details: `internal/store/mcpread.go`, `internal/store/apiread.go` (join `sync_instances`), `apiproto.CardOrigin` in `internal/apiproto/types.go`, the API card handler in `internal/api/handlers_read.go`, `internal/mcpserver/format.go`, the card view of the panel (`internal/panel/views.go` and its template) and of the TUI (`internal/tui/`) with the line `Origin: <name>` only for a foreign card. Make the T039 tests and `TestTwoWayExchange` (T034) pass.

**Checkpoint**: Two instances exchange in both directions; deletes travel; foreign cards are read-only.

---

## Phase 5: User Story 3 - A new machine starts with the full history (Priority: P2)

**Goal**: An empty instance imports the existing instance folders, with an optional project and
namespace filter; a copied database keeps the instance id of this machine.

**Independent Test**: An empty store and a sync folder with another instance's 1,000 cards and the
filter `project = acme-b2c`: after the import only the cards of that project are in the store (spec US3).

- [x] T045 [P] [US3] Write the failing tests in `internal/brainsync/scan_test.go` and `internal/brainsync/twoinstances_test.go` for `Filter{Projects, Namespaces}` (FR-014, contract `sync-config.md`): no filter imports all cards (US3 scenario 1); `Projects: ["acme-b2c"]` imports only cards of that project, and "a card without a project passes only when the list is empty" (scenario 2, SC-007); `Namespaces: ["work"]` imports only `work` cards (scenario 3); filtered cards count as skipped and get no warning.
- [x] T046 [P] [US3] Write the failing test `TestCopiedDatabaseKeepsInstance` in `internal/app/exchange_test.go` (US3 scenario 4, FR-001): copy `memortex.db` of data dir A into data dir B, start the daemon wiring on B: B keeps the id of its own `instance.json` (or creates a new one), never the id of A; the cards of the copy stay with origin A and are read-only on B.
- [x] T047 [US3] Implement the filter in `internal/brainsync/scan.go` (applied after parsing, before the batch) and pass `Filter{Projects: cfg.SyncImportProjects, Namespaces: cfg.SyncImportNamespaces}` from `internal/app/exchange.go`. Make the T045 and T046 tests pass.
- [x] T048 [US3] Write `internal/brainsync/perf_test.go` (skipped with `-short`): import of 10,000 cards into an empty store ends in less than 2 minutes (SC-003); a repeated import with no change ends in less than 5 seconds and changes 0 cards (SC-004). Use `storetest` helpers to build the source folder. Fix the hot spots if a limit fails (for example a missing index on `sync_files` or one transaction per card).

**Checkpoint**: A new machine gets the history at $0 LLM cost, filtered as configured.

---

## Phase 6: User Story 4 - The user runs and checks the exchange by hand (Priority: P3)

**Goal**: `memortex exchange` runs the exchange now and prints counts; the status shows the last run
and the warnings.

**Independent Test**: Run the command on an instance with a known sync folder and check the counts in the
output and in `memortex status` (spec US4).

- [x] T049 [P] [US4] Write the failing tests in `internal/store/exchange_test.go`: `SetExchangeState` writes the one row of `exchange_state` (trigger "`start`, `timer`, `card`, `manual`", status "`ok`, `partial`, `failed`, `skipped`", all counts); `ExchangeStatus` reads it with the warnings; `ReplaceExchangeWarnings(ctx, ws, clearedFiles)` inserts or replaces by `(folder, rel_path)` and removes the rows of files that imported well or are gone; the warning kind must be one of "`placeholder`, `partial`, `bad_frontmatter`, `unknown_format`, `conflict_copy`, `bad_header`, `own_instance_folder`, `folder_unavailable`, `write_failed`"; a message is safe text with no card text.
- [x] T050 [US4] Implement `internal/store/exchange.go` (`SetExchangeState`, `ExchangeStatus`, `ReplaceExchangeWarnings`). Call them from the runner in `internal/app/exchange.go` after each run. Make the T049 tests pass.
- [x] T051 [P] [US4] Write the failing test for an unavailable sync folder in `internal/brainsync/exchange_test.go` and `internal/app/exchange_test.go` (FR-022): when `sync.dir` does not exist or cannot be read, the run ends with status `skipped`, one `folder_unavailable` warning, and the runner keeps its schedule.
- [x] T052 [US4] Implement the unavailable-folder path in `internal/brainsync/exchange.go`. Make the T051 tests pass.
- [x] T053 [P] [US4] Write the failing API tests in `internal/api/exchange_test.go` (contract `exchange-cli.md`): `POST /exchange` with the token runs the exchange through a fake dependency and answers 200 with the JSON body of the contract; without `sync.dir` it answers 409 `exchange_off`; during a run it answers 409 `busy`; no token answers 401; `GET /status` carries the `exchange` object (`enabled`, `instance`, `last_run`, `warnings`), and `enabled: false` with no other field when off. Add the types `ExchangeResult` and `ExchangeStatus` in `internal/apiproto/types.go` with encode tests in `internal/apiproto/types_test.go`.
- [x] T054 [US4] Implement `internal/api/handlers_exchange.go`, the route `{"POST /exchange", s.handleExchange}` in `internal/api/server.go`, the dependency interface in `internal/api/deps.go`, the status block in `internal/api/handlers_read.go`, the codes `exchange_off` and `busy` in `internal/apiproto/errors.go`, and `Client.Exchange(ctx)` in `internal/apiclient/client.go` with a test in `internal/apiclient/exchange_test.go`. Wire the dependency to the runner in `internal/app/api.go`. Make the T053 tests pass.
- [x] T055 [P] [US4] Write the failing CLI tests in `internal/app/exchange_cli_test.go` (contract `exchange-cli.md`, FR-020): with the daemon running (fake API), `memortex exchange` prints the three text lines and the warning lines; `--json` prints the JSON body; without `sync.dir` it prints `exchange is off: set [sync] dir in <config path>` and exits 2; with no daemon it takes the daemon lock and runs in its own process; a busy lock for 60 s exits 1; `failed` > 0 exits 1.
- [x] T056 [US4] Implement `internal/app/exchange_cli.go` and the command table entry `exchange` ("run the card exchange with the other instances now") in `internal/app/cli.go`. Make the T055 tests pass.
- [x] T057 [P] [US4] Write the failing tests in `internal/app/status_test.go` for the Exchange block of `memortex status` (text and JSON) as in the contract: `Exchange: on (<name>, <short id>)`, the last run line, the export and import lines, one line per warning; `Exchange: off (sync.dir is not set)` when off.
- [x] T058 [US4] Implement the Exchange block in `internal/app/status.go` (read `ExchangeStatus` in `fillStoreStatus`). Show the block in the panel status page (`internal/panel/`) and in the TUI status view (`internal/tui/`) with tests next to the existing status tests. Make the T057 tests pass.

**Checkpoint**: The user can run and check the exchange by hand; problem files are visible.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [x] T059 [P] Write `internal/brainsync/secrets_test.go` (SC-005, constitution II): a store with cards that hold every secret type of the `internal/redact` corpus; after the export, no file in the instance folder holds a secret; a hand-made foreign note with the raw secrets imports with 0 secrets in the database. Reuse the corpus of `internal/export/obsidian/secrets_test.go`.
- [x] T060 [P] Write `internal/brainsync/badfiles_test.go` (SC-006): a foreign folder with good, partial, placeholder, bad-frontmatter and unknown-format files; the run imports all good files, shows one warning for each bad file, and never returns an error that stops the runner. Add fixtures `internal/brainsync/testdata/badfm/` and `testdata/unknownformat/`.
- [x] T061 [P] Add the log safety case to `internal/app/logsafety_test.go`: exchange runs, warnings and errors log no card text, no title and no file content.
- [x] T062 [P] Update `docs/design/architecture.md` (component `brainsync`, the exchange flow, the arch rule) and `docs/design/schema.sql` (schema version 5). Add `POST /exchange` to the endpoint list of `docs/prd.md` FR-60 and the read endpoints line of `docs/design/architecture.md`. Do not change other text.
- [x] T063 Run the steps of `specs/020-brain-sync/quickstart.md` sections 2–7 with two config files and record the result in `specs/020-brain-sync/quickstart.md` under a new heading "Run log" (date, pass or fail per section).
- [x] T064 Run `graphify update .` and `mise run check`. Both must pass.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Setup. Blocks all user stories.
- **US1 (Phase 3)**: depends on Foundational. MVP.
- **US2 (Phase 4)**: depends on US1 (it extends `Scan`, `Export`, `ApplyImport` and the two-instance test).
- **US3 (Phase 5)**: depends on US1. It can run in parallel with US2 (different code paths: the filter),
  but T046 needs the ownership guard of US2 for its read-only check.
- **US4 (Phase 6)**: depends on US1 (the runner). It can run in parallel with US2 and US3.
- **Polish (Phase 7)**: depends on all stories.

### Within Each Phase

- A test task comes before its implementation task and must fail first.
- Store work (migration, identity, import) comes before `brainsync`, and `brainsync` before `app` wiring.

### Parallel Opportunities

- Phase 2: T003, T005, T012, T014, T016 (different packages).
- Phase 3: the tests T018–T023 (different files).
- Phase 4: the tests T034–T039.
- Phase 6: T049, T051, T053, T055, T057.
- Phase 7: T059–T062.

## Parallel Example: User Story 1

```text
Task: "T018 sync-mode golden tests in internal/export/obsidian/render_test.go"
Task: "T019 OwnOnly snapshot tests in internal/store/export_test.go"
Task: "T020 note parse tests in internal/brainsync/note_test.go"
Task: "T021 ApplyImport tests in internal/store/syncimport_test.go"
Task: "T022 Scan tests in internal/brainsync/scan_test.go"
Task: "T023 Export tests in internal/brainsync/export_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 (Setup) and Phase 2 (Foundational).
2. Complete Phase 3 (US1).
3. Stop and validate: run `TestOneWayExchange` and quickstart section 2.

### Incremental Delivery

1. Setup + Foundational → every card has a uid and an origin.
2. US1 → one-way exchange (MVP).
3. US2 → two-way exchange, deletes, read-only foreign cards.
4. US3 → new machine with filter.
5. US4 → command and status.
6. Polish → secrets, bad files, docs, quickstart run, quality gates.
