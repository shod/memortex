---

description: "Task list for feature 010 Obsidian Export"
---

# Tasks: Obsidian Export

**Input**: Design documents from `specs/010-obsidian-export/`

**Prerequisites**: plan.md, spec.md, research.md (R1–R12), data-model.md, contracts/
(note-format.md, export-cli.md, export-config.md), quickstart.md

**Tests**: Required. Constitution VI: naming, rendering and folder sync are core logic and go
test-first. Write each test task first and make sure it fails before its implementation task. When a
test task needs API that does not exist yet, add a compiling stub in the same task (bodies return zero
values or `errors.New("not implemented")`), so the pre-commit lint passes with red tests. One commit per
task; commit scopes are lower-case (`feat(t005): ...`).

**Secret scanner rule**: Never write a sample token as one string literal in a Go, JSON or Markdown
file. Build it at run time from parts; copy the builder pattern of
`internal/collector/claudecode/secrets_test.go` (`secretToken`). `betterleaks` runs in the pre-commit
hook and in CI. A fixed marker text such as `[REDACTED:high_entropy]` is not a secret and may stay a
literal.

**No schema change**: do not add a migration file. **No new module** (research R5). One new arch
component `export` (plan.md).

**Logs**: never log a note path, a title or any card text (research R12, 002 FR-026).

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green (red
tests are allowed only in a test task that its next implementation task makes green).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US4)

## Path Conventions

- Export package: `internal/export/obsidian/`; fixtures and golden notes in
  `internal/export/obsidian/testdata/`
- Snapshot: `internal/store/export.go`
- Config: `internal/config/config.go`
- Wiring, Runner and CLI: `internal/app/`

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: The new package and its place in the arch rules.

- [x] T001 Add the component `export: { in: internal/export/** }` to `.go-arch-lint.yml` with `mayDependOn: [store, redact]` and a comment `# Obsidian export (feature 010, plan.md); needs human approval`. Create `internal/export/obsidian/doc.go` with a package comment that names the spec FR-001…FR-019 and states that the package never writes to the database and never logs note paths or titles. Run `mise run check`.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The snapshot read, the config key, the name rules and the property writer. Every story
needs them.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T002 [P] Write tests in `internal/store/export_test.go` for `(*Store).ExportSnapshot(ctx) (ExportSnapshot, error)` per `specs/010-obsidian-export/data-model.md`: a temporary database with 3 cards (2 with project `scribe`, 1 without), 2 entities on 2 cards, 1 entity with no card, 1 project with no card, links `1→2 related` and `3→1 fixes`. Check: all 3 cards; `ProjectID` nil for the card without a project; `EntityIDs` sorted; `Links` in both directions with `Outgoing` set right (card 1 has `{2, related, true}` and `{3, fixes, false}`); `Source` filled from `items` and `sources`; `Entities` holds only entities with a card; `Projects` holds only projects with a card. Add a test that opens the store `store.ReadOnly` and reads the snapshot. Add a stub `internal/store/export.go` with the types `ExportSnapshot`, `ExportCard`, `ExportLink`, `ExportProject` and a stub method.
- [x] T003 Implement `ExportSnapshot` in `internal/store/export.go`: all reads in one read transaction (research R10); one query per table (cards with project, item and source join; card_entities; card_links; entities; projects); assemble in Go; sort cards by id. Make T002 green.
- [x] T004 [P] Write tests in `internal/config/config_test.go` for the `[export]` table per `specs/010-obsidian-export/contracts/export-config.md`: missing table and empty value give `ObsidianDir == ""`; an absolute Windows path and an absolute Linux path are valid; a relative path, a drive root (`C:\`, `/`) and a folder inside `data_dir` give a `*config.Error` with the key position and the exact messages of the contract; an unknown key in `[export]` gives an error. Add the stub field `Config.ObsidianDir string`.
- [x] T005 Implement the `[export]` table in `internal/config/config.go`: `rawExport{ObsidianDir *string \`toml:"obsidian_dir"\`}` in `rawFile`, validation with the contract messages, `Config.ObsidianDir`. The absolute-path check must accept Windows paths on Linux CI (reuse the check of `worktree_roots`). Make T004 green.
- [x] T006 [P] Write table tests in `internal/export/obsidian/names_test.go` for the name rules of research R7: `CardNoteName(title string, id int64) string` (`Choose FTS5 (c12)`), `EntityNoteName(display, kind string) string` (`SQLite (tech)`), `ProjectNoteName(name string) string` (`scribe (project)`), `FolderName(slug string) string`. Cases: each forbidden character `\ / : * ? " < > | # ^ [ ] %` and control characters become a space; space runs collapse; trailing dot and space removed; reserved names `CON`, `nul`, `COM1`, `LPT9` get a `_` prefix; empty becomes `untitled`; a title of 200 runes is cut to at most 80 runes at a word end; Cyrillic stays; `[REDACTED:high_entropy]` becomes `REDACTED high_entropy`. Add tests for `Uniquer` that makes names unique case-insensitively (`SQLite (tech)` and `sqlite (tech)` → the second gets `(tech 42)` with the entity id). Add stubs in `internal/export/obsidian/names.go`.
- [x] T007 Implement `internal/export/obsidian/names.go` per research R7. Make T006 green.
- [x] T008 [P] Write tests in `internal/export/obsidian/yaml_test.go` for the property writer of research R5: `WriteFrontmatter(w, []Prop)` where `Prop` holds a key and a string, int, bool, date or string list value. Check: strings are JSON-quoted (quotes, backslash, colon, `#`, new line, Cyrillic); ints and bools are plain; a date is `YYYY-MM-DD`; a list is a YAML block list of JSON strings; an empty list is `[]`; the block starts and ends with `---`. Add stubs in `internal/export/obsidian/yaml.go`.
- [x] T009 Implement `internal/export/obsidian/yaml.go`. Make T008 green.

**Checkpoint**: Snapshot, config, names and properties work. User stories can start.

---

## Phase 3: User Story 1 - Open the cards as an Obsidian vault (Priority: P1) 🎯 MVP

**Goal**: One card note per card, in the project folders, with properties and body (FR-001…FR-004,
FR-009, FR-009a, FR-015).

**Independent Test**: Put 3 cards in a snapshot. Export to an empty folder. Check 3 card notes with the
right properties, body and folders.

- [x] T010 [P] [US1] Write golden tests in `internal/export/obsidian/render_test.go` for `RenderCard(c ExportCardView) Note` per `specs/010-obsidian-export/contracts/note-format.md` (card note part only; leave out `Related`, `Entities` and the project link line for now): a full card (all fields, 4 atom kinds, a command atom with a backtick), a card without a project, a card with empty questions and atoms, a card with bad atom JSON (no `Atoms` section and `BadAtoms` flag). Golden files in `internal/export/obsidian/testdata/golden/card_*.md`; an `-update` flag rewrites them. Check `Note.Hash` is the SHA-256 hex of `Note.Body` and `Body` uses LF. Add stubs in `internal/export/obsidian/render.go` (`Note`, `ExportCardView`, `RenderCard`).
- [x] T011 [US1] Implement `RenderCard` in `internal/export/obsidian/render.go` with `yaml.go` and `names.go`: properties `shodbrain`, `id`, `type`, `project` (absent when none), `namespace`, `occurred` (UTC date), `importance`, `pinned`, `keywords`, `entities` (`[]` for now), `source`, `tags` (`shodbrain/<type>`); body sections per the contract; `RelPath` is `cards/<FolderName(slug)>/<name>.md` or `cards/_no-project/<name>.md`. Make T010 green.
- [x] T012 [P] [US1] Write tests in `internal/export/obsidian/sync_test.go` for `Export(ctx, snap store.ExportSnapshot, dir string) (Report, error)` on `t.TempDir()`: an empty folder gets one note per card at the right path; two cards with the same title get two notes (FR-009); the folder is created when missing; no `.tmp-` file is left; the manifest `.memortex-export.json` lists each path with `state: done` and the hash (data-model.md); `Report.Written` equals the card count. Add a test with an injected writer that fails after the temp write: the target file does not exist half-written (FR-015). Add stubs in `internal/export/obsidian/sync.go` and `internal/export/obsidian/manifest.go`.
- [x] T013 [US1] Implement `internal/export/obsidian/manifest.go` (load: missing or bad file or another `version` → empty manifest; save: temp file + rename, research R6) and the write path of `internal/export/obsidian/sync.go`: build the snapshot views, redact every text field with `redact.Default()` before rendering (research R8, FR-017), write each note with temp file + `Sync` + `os.Rename`, mark paths `pending` in the manifest before the writes and `done` after (research R4). Make T012 green.

**Checkpoint**: `Export` writes a readable vault of card notes.

---

## Phase 4: User Story 2 - Follow links between cards and entities (Priority: P1)

**Goal**: Links to related cards (both directions), entities and the project; entity and project notes;
no broken link (FR-005…FR-008).

**Independent Test**: 2 cards share entity `sqlite` and have one link. Export. Each card links to the
other and to `sqlite (tech)`; the entity note exists; all links resolve.

- [x] T014 [P] [US2] Extend the golden tests in `internal/export/obsidian/render_test.go`: card note with `Related` (one outgoing `fixes`, one incoming `supersedes` with `(incoming)`, sorted by relation then title), `Entities` section and `entities` property, project link line `Project: [[scribe (project)|scribe]]`; link display text with `|`, `[`, `]` replaced by a space. Add golden tests for `RenderEntity` and `RenderProject` per the contract (`entities/<name>.md`, `projects/<name>.md`; the entity note lists no cards). Add stubs for `RenderEntity` and `RenderProject`.
- [x] T015 [US2] Implement the link sections, `RenderEntity` and `RenderProject` in `internal/export/obsidian/render.go`. Resolve link names through one name table built for the whole snapshot with `Uniquer`, so every link uses the final note name. Drop a link whose target is not in the snapshot (FR-008). Make T014 green.
- [x] T016 [US2] Add a link check test in `internal/export/obsidian/sync_test.go`: export a snapshot of 20 cards with links, entities and projects (fixture `internal/export/obsidian/testdata/snapshot_links.json`); parse every `[[target|...]]` in all written files and check that a file `<target>.md` exists in the export (spec SC-002); check one note per entity with a card and one per project with a card (FR-007). Extend `sync.go` to write entity and project notes. Make the test green.

**Checkpoint**: The vault has a working link graph.

---

## Phase 5: User Story 3 - The export stays up to date by itself (Priority: P1)

**Goal**: Incremental runs, removal of old notes, user files untouched, automatic runs in the daemon
(FR-010…FR-013, FR-016, FR-019).

**Independent Test**: Export 100 cards. Add 1 card linked to 1 old card. Export again. Only the new note
and the linked old note are written; all other files keep their modification time.

- [x] T017 [P] [US3] Write tests in `internal/export/obsidian/sync_test.go` for incremental runs: a second run with the same snapshot writes 0 files (`Unchanged` = all, file modification times unchanged); a new linked card writes the new note and updates only the linked card note (spec SC-003); a changed title renames the file, removes the old one, and links use the new name; a card that moves project moves its note and removes the empty old project folder; a deleted card removes its note, and an entity or project with no cards removes its note (FR-011); a file the user deleted is written again (`Updated`); a user file `cards/my-note.md` and a user file in the export root stay unchanged after 10 runs (spec SC-007, FR-012); a user edit in an exported note is overwritten only when the note content changes (FR-009b); a deleted manifest gives a full rewrite (FR-019); a `pending` path from a crashed run that is no longer planned is removed. Add a failure test: a read-only target file (or an injected rename error) gives `Failed = 1`, keeps the old hash in the manifest, the other notes are written, and the next run retries it (FR-016).
- [x] T018 [US3] Implement the incremental part of `internal/export/obsidian/sync.go` per research R2 and R4: compare hash and `os.Stat` per note; write only changed or missing notes; remove manifest paths that are not planned (old keys and old names); remove export-made folders that became empty; never touch a path that is not in the manifest; collect `Report` counts; per-note errors go to `Failed` and do not stop the run. Make T017 green.
- [x] T019 [P] [US3] Write tests in `internal/app/export_test.go` for `exportRunner` (research R9, R11, R12) with a fake clock and a fake export function: it runs once at start; `Wake()` calls within 30 s give one run 30 s after the last call; it runs every 60 min with no wake; a busy lock skips the run; an export error logs one `export.failed` warning with the error class and the Runner keeps running; a run logs `export.finished` with counts; no log record holds a path or a title (check with a title marker string); `Run` returns when the context ends. Add stubs in `internal/app/export.go`.
- [x] T020 [US3] Implement `internal/app/export.go`: `runExport(ctx, dir string, open func() (*store.Store, error)) (obsidian.Report, error)` takes `platform.AcquireLock` on `<dir>/.memortex-export.lock`, reads `ExportSnapshot` and calls `obsidian.Export`; `exportRunner` opens its own `store.ReadOnly` store at start (research R10), implements `Run`, `Wait`, `Wake` and the triggers of T019. Make T019 green.
- [x] T021 [US3] Wire the Runner in `internal/app/run.go`: when `cfg.ObsidianDir` is set, add the `exportRunner` to the `runnerGroup`; in `internal/app/carder.go` make the carder emitter call `Wake()` on `card.created`; in `internal/app/api.go` make the scheduler receiver call `Wake()` on `sync.finished` (both also when the API is off). With `ObsidianDir` empty, no Runner starts and no file is written (FR-001). Add tests in `internal/app/export_test.go`: a daemon run with a fake carder that creates a card writes its note within the debounce time; a daemon run without `ObsidianDir` writes nothing.

**Checkpoint**: The daemon keeps the vault up to date with no user action.

---

## Phase 6: User Story 4 - Run a full export by hand (Priority: P2)

**Goal**: `memortex export [--dir] [--json]` per `specs/010-obsidian-export/contracts/export-cli.md`
(FR-014).

**Independent Test**: Set an export folder. Run the command. All notes are there and the counts are
printed.

- [x] T022 [P] [US4] Write tests in `internal/app/export_cli_test.go`: text and `--json` output with the contract fields; `--dir` overrides the config value; no folder in config and no `--dir` gives exit 2 and the contract message with the config path; a held export lock gives exit 1 with the contract message after the wait (inject a short wait in the test); `failed > 0` gives exit 1; the command works while another process holds the daemon run lock (it opens the store read only). Add a stub command `exportCommand` in `internal/app/export_cli.go`.
- [x] T023 [US4] Implement `exportCommand` in `internal/app/export_cli.go` and add the `export` entry to `commands()` in `internal/app/cli.go` (summary `export the cards to an Obsidian folder`, usage `export [--dir <path>] [--json]`, flags `--dir`, `--json`, `needsConfig: true`). Validate `--dir` with the config rules of T005. The command waits up to 60 s for the export lock. Make T022 green.

**Checkpoint**: All user stories work.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [x] T024 [P] Write `internal/export/obsidian/secrets_test.go`: build a snapshot whose title, summary, keywords, questions, atoms, entity names, project name and source fields hold one sample of each secret type of `internal/redact` (build tokens from parts, see the secret scanner rule); export; read every file and every file name; check 0 secrets and that the redaction markers are there (spec SC-005, FR-017).
- [x] T025 [P] Add a performance test in `internal/export/obsidian/perf_test.go` (skipped with `-short`): a generated snapshot of 10 000 cards, 300 entities, 20 projects and 20 000 links; the first export finishes in under 2 min and a run with no changes in under 5 s (spec SC-006). Add `BenchmarkExportUnchanged`.
- [x] T026 [P] Update `docs/design/architecture.md`: a component row for `internal/export/obsidian` (export to an Obsidian folder, reads a snapshot, redacts, manifest, no database writes), the `export` command in the CLI row, and replace the sentence that feature 010 "will connect" `internal/redact` with the fact that it does.
- [ ] T027 Run the manual check of `specs/010-obsidian-export/quickstart.md` sections 2–6 on a copy of the live database with Obsidian. Record the result (counts, broken links, time) in `specs/010-obsidian-export/checklists/manual-check.md`.
- [x] T028 Run `graphify update .` and `mise run check`. Both must pass.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: after Setup. Blocks all user stories.
- **US1 (Phase 3)**: after Phase 2.
- **US2 (Phase 4)**: after US1 (extends `render.go` and `sync.go`).
- **US3 (Phase 5)**: after US2 (incremental runs must cover links, entity and project notes).
- **US4 (Phase 6)**: after T020 (`runExport`); independent of T021.
- **Polish (Phase 7)**: after all stories.

### Within Each Phase

- A test task comes before its implementation task and is red before it.
- T002 → T003; T004 → T005; T006 → T007; T008 → T009.
- T010 → T011 → T012 → T013; T014 → T015 → T016; T017 → T018; T019 → T020 → T021; T022 → T023.

### Parallel Opportunities

- Phase 2: T002, T004, T006, T008 touch different files and can run together; then T003, T005, T007,
  T009.
- Phase 3: T010 and T012 are in different files, but T012 needs `RenderCard`; run them in order unless
  T012 uses a fake renderer.
- Phase 5: T019 (app) can run in parallel with T017/T018 (export package).
- Phase 7: T024, T025, T026 can run together.

## Parallel Example: Phase 2

```text
Task: "T002 Write tests for ExportSnapshot in internal/store/export_test.go"
Task: "T004 Write tests for the [export] table in internal/config/config_test.go"
Task: "T006 Write name rule tests in internal/export/obsidian/names_test.go"
Task: "T008 Write property writer tests in internal/export/obsidian/yaml_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate: `Export` on a test snapshot gives a vault that Obsidian opens.

### Incremental Delivery

1. US1 → a readable vault of card notes.
2. US2 → the link graph.
3. US3 → automatic, incremental updates in the daemon (the feature is useful every day from here).
4. US4 → the manual command.
5. Polish → secrets, performance, docs, manual check.
