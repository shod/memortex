---

description: "Task list for feature 025: sync export project filter"
---

# Tasks: Sync Export Project Filter

**Input**: Design documents from `/specs/025-sync-export-filter/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic. The filter and the export
change are core sync logic. A test task that comes before its implementation task also adds a
compiling stub, so the pre-commit lint passes with red tests.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1, US2, US3)

## Path Conventions

Single Go module. Packages in `internal/`, docs in `docs/`. Run all tools through `mise`.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: API stubs and new fields, so the red tests of the stories compile. No behavior change.

- [x] T001 Add the stub file `internal/brainsync/export_filter.go`: `type ExportFilter struct { Projects []string }` with the doc comment "Project slugs that the export may write. Empty: no limit." and `func (f ExportFilter) apply(snap store.ExportSnapshot) (store.ExportSnapshot, map[string]bool)` that returns `snap, map[string]bool{}` unchanged. Add `@created-by T001` and `@spec FR-001, FR-002` tags as in `exchange.go`.
- [x] T002 Change `internal/brainsync/export.go`: give `Export` a fifth parameter `filter ExportFilter` (not used yet), and add the fields `FilteredOut int` and `Tombstones int` to `ExportReport` with the doc comments of `data-model.md` ("Card notes removed in this run because the filter drops their live card." / "Card notes removed in this run because their card is gone. Equals `len(Notes.RemovedCardKeys) - FilteredOut`."). Set `Tombstones = len(rep.Notes.RemovedCardKeys)` at the end of `Export` for now. Update every call of `Export` in `internal/brainsync/export_test.go` and `internal/brainsync/exchange.go` to pass `ExportFilter{}`.
- [x] T003 Add `ExportFilter ExportFilter` to `Deps` in `internal/brainsync/exchange.go` (doc: "limits the export; the zero value exports all own cards") and pass `d.ExportFilter` to `Export` in `Run`.

**Checkpoint**: `mise run test` passes; behavior is unchanged.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The config key and the wire fields that every story uses

- [x] T004 [P] Write config tests in `internal/config/config_test.go`: (a) `sync.export_projects = ["a", "b"]` loads into `File.SyncExportProjects` and, after `Resolve`, into `Config.SyncExportProjects` in the same order, with no trim; (b) an absent key gives a nil list; (c) `export_projects = "a"` (not a list) gives a `*config.Error` with the file path, line, column and the text `invalid value for sync.export_projects`. Add `export_projects = ["acme-b2c"]` to `internal/config/testdata/sync-valid.toml` and extend the test that reads that file.
- [x] T005 Add the key in `internal/config/config.go`: `ExportProjects []string \`toml:"export_projects"\`` in `rawSync`, `SyncExportProjects []string` in `File` and in `Config` (doc: "sync.export_projects: project slugs the export writes; empty means all."), copy it in `validate` next to `SyncImportProjects`, and in `Resolve` next to `cfg.SyncImportProjects`. No trim and no other validation (research R5). Make T004 pass.
- [x] T006 [P] Add the wire fields in `internal/apiproto/types.go`: `Filtered int \`json:"filtered"\`` in `ExchangeExport` (doc: "card notes removed because the export filter drops their live card"), and `ExportProjects []string \`json:"export_projects,omitempty"\`` in `ExchangeStatus` (doc: "the active export filter; absent means all projects; set only when Enabled is true"). Update any golden JSON test in `internal/apiproto` or `internal/api` that the new `filtered` field changes.
- [x] T007 Wire the config into the exchange in `internal/app/exchange.go` (`buildExchangeRunner`) and `internal/app/exchange_cli.go` (`exchangeLocalRun`): set `ExportFilter: brainsync.ExportFilter{Projects: cfg.SyncExportProjects}` in `brainsync.Deps`. Depends on T003, T005.

**Checkpoint**: `mise run check` passes; the key loads but the filter does nothing yet.

---

## Phase 3: User Story 1 - Only chosen projects leave my PC (Priority: P1) 🎯 MVP

**Goal**: With a non-empty `export_projects`, the export writes only the notes of own cards of the
listed projects, with their project and entity notes.

**Independent Test**: Create cards in projects `a` and `b` and one without a project. Export with
`ExportFilter{Projects: ["a"]}`. The instance folder holds notes of `a` only (quickstart scenario 1).

### Tests for User Story 1 (write first, they must fail)

- [x] T008 [P] [US1] Write table tests for `ExportFilter.apply` in `internal/brainsync/export_filter_test.go` (research R4): (a) empty `Projects` returns the input snapshot unchanged and an empty set; (b) `["a"]` keeps only cards whose project slug is `a`, and the dropped set holds the uids of the cards of `b` and of the card without a project; (c) only the project `a` stays in `Projects`, and a listed project without kept cards is dropped; (d) only entities linked from kept cards stay; (e) on a kept card, a link to a dropped own card is removed, a link to a kept card stays, and a link to a card that is not in the snapshot (another origin) stays; (f) matching is exact: `["A"]`, `[" a"]` and `[""]` keep no card; (g) an unknown slug keeps no card and is not an error; (h) the input snapshot is not changed (compare a deep copy).
- [x] T009 [P] [US1] Write export tests in `internal/brainsync/export_test.go`: (a) with `ExportFilter{Projects: ["a"]}`, the instance folder holds `instance.json` and the card notes of project `a` only; no note of `b`, no note of the card without a project, no project note of `b`, no entity note that only `b` cards link; no `tombstones/` file (FR-002, SC-001); (b) a filter with only unknown slugs writes no card note, and `instance.json` is still written (spec edge case); (c) with `ExportFilter{}` the folder and the `ExportReport` counts equal those of a run before this feature (FR-003, SC-003); (d) a written note of `a` holds no text of a `b` card (grep the folder for a marker title of `b`); (e) a card of project `a` with a fake secret in its summary (use a token pattern from the `internal/redact` tests) is written with `[REDACTED:` in its note and without the raw secret, with `ExportFilter{Projects: ["a"]}` (FR-014, PRD FR-20).
- [x] T010 [P] [US1] Extend `internal/brainsync/twoinstances_test.go`: instance X exports with `ExportFilter{Projects: ["a"]}`; instance Y runs the exchange with no import filter; Y has only the cards of project `a` from X (US1 scenario 4). Y's own export is not filtered.

### Implementation for User Story 1

- [x] T011 [US1] Implement `ExportFilter.apply` in `internal/brainsync/export_filter.go` by the rules of research R4 and `contracts/sync-export-config.md` rule 6: "A card without a project is not written"; exact match on `store.ExportProject.Slug` through `ExportCard.ProjectID`; keep projects with at least one kept card; keep entities linked from kept cards; drop a link whose `OtherUID` is the uid of a dropped card; copy slices, never change the input. Make T008 pass.
- [x] T012 [US1] Use the filter in `Export` in `internal/brainsync/export.go`: call `filter.apply(snap)` once; pass the **full** `snap` to `writeTombstones` (so a dropped live card never gets a tombstone, FR-005, FR-007) and the **kept** snapshot to `obsidian.Export`. Update the doc comment of `Export`. Make T009 and T010 pass.

**Checkpoint**: US1 works on its own: a filtered export writes only the listed projects.

---

## Phase 4: User Story 2 - A project I remove from the list disappears from the folder (Priority: P1)

**Goal**: Notes that the filter no longer allows leave the folder without a tombstone, come back when
allowed again, and the manual exchange reports how many were removed.

**Independent Test**: Export with `["a", "b"]`, then with `["a"]`. The notes of `b` are gone, there is
no tombstone, and `filtered` equals the number of `b` cards (quickstart scenario 2).

### Tests for User Story 2 (write first, they must fail)

- [x] T013 [P] [US2] Write export tests in `internal/brainsync/export_test.go`: (a) export with `["a", "b"]`, then with `["a"]`: the card notes of `b` are gone, no file in `tombstones/`, `ExportReport.FilteredOut` equals the number of `b` cards and `Tombstones` is 0 (FR-004, FR-005, SC-002); (b) then export with `["a", "b"]` again: the notes of `b` are written again and count in `Notes.Written` (FR-006); (c) a card of `a` moves to project `c` with filter `["a"]`: its note is removed, `FilteredOut` is 1, no tombstone (US2 scenario 4); (d) with filter `["a"]`, a deleted card of `b` whose note an earlier unfiltered run wrote gets a tombstone and counts in `Tombstones`, not in `FilteredOut` (FR-007); (e) a deleted card of `a` gets a tombstone as before; (f) a filtered note whose removal fails is not counted in `FilteredOut`, stays in the manifest and counts in `Notes.Failed`. To force the failure, replace the note file with a non-empty folder of the same name; do not use a read-only file, because Linux removes a read-only file in a writable folder (constitution X). Add a test in `internal/app/exchange_test.go` that a report with `Notes.Failed > 0` records the run status `partial`.
- [x] T014 [P] [US2] Write app tests: in `internal/app/exchange_cli_test.go`, the text output is `exchange: export written W, updated U, removed R, tombstones T, filtered F` and `--json` has `"filtered"` in `export` (`contracts/exchange-output.md`); in `internal/app/exchange_test.go` (or the test of `recordExchange` and `exchangeResult`), `TombstonesWritten` and `ExchangeExport.Tombstones` come from `ExportReport.Tombstones` and `Filtered` from `ExportReport.FilteredOut`, not from `len(RemovedCardKeys)`.

### Implementation for User Story 2

- [x] T015 [US2] Compute the counts in `Export` in `internal/brainsync/export.go` (research R3): before `obsidian.Export`, count the card notes in the manifest whose uid (file name without `.md`) is in the dropped set; after it, count the same in the new manifest; `FilteredOut` is the difference; `Tombstones = len(rep.Notes.RemovedCardKeys) - FilteredOut`. Use the uid rule of `removedUIDs`. Make T013 pass.
- [x] T016 [US2] Map the counts in `internal/app`: in `recordExchange` (`internal/app/exchange.go`) set `TombstonesWritten: rep.Export.Tombstones`; in `exchangeResult` (`internal/app/api.go`) set `Tombstones: rep.Export.Tombstones` and `Filtered: rep.Export.FilteredOut`; in `printExchangeResult` (`internal/app/exchange_cli.go`) append `, filtered %d` to the export line. Update the contract `exchange-cli` tests that compare the old line. Make T014 pass.

**Checkpoint**: US1 and US2 work: changing the list cleans the folder and the CLI reports it.

---

## Phase 5: User Story 3 - I see the filter in the status (Priority: P2)

**Goal**: `memortex status`, the TUI and the panel show the active export filter.

**Independent Test**: Set `export_projects = ["a"]`; `status` shows `export filter: a`. Remove it;
`status` shows `export filter: all projects` (quickstart scenario 3).

### Tests for User Story 3 (write first, they must fail)

- [x] T017 [P] [US3] Write status tests in `internal/app/status_test.go`: (a) `buildExchangeStatus` with a sync dir and `["a", "b"]` sets `ExportProjects` to `["a", "b"]`; with an empty list it leaves it nil; with no sync dir it leaves it nil; (b) the text Exchange block has `export filter: a, b` right after the head line, `export filter: all projects` for an empty list, and no filter line when the exchange is off; (c) a slug with a line break prints on one line. Cover both the daemon path (`GET /status`) and the offline path of `status`.
- [x] T018 [P] [US3] Write client tests: in `internal/tui/status_test.go`, `exchangeLines` has `Export filter: a` / `Export filter: all projects` when on and no line when off; in `internal/panel` (test of `newExchangeBlock`), the details hold the same line.

### Implementation for User Story 3

- [x] T019 [US3] Fill `ExportProjects` in `internal/app/api.go`: add a parameter `exportProjects []string` to `buildExchangeStatus` and set `out.ExportProjects` only when the exchange is on and the list is not empty. Pass `s.cfg.SyncExportProjects` at `internal/app/api.go` and add an `exportProjects` field to the exchange view struct in `internal/app/status.go` (next to `syncDir` and `inst`) for both calls there.
- [x] T020 [US3] Print the line in `exchangeLines` in `internal/app/status.go`: first detail line `export filter:` + the slugs joined with `,` through `oneLineText`, or `all projects`. Make T017 pass.
- [x] T021 [P] [US3] Print the same line in `exchangeLines` in `internal/tui/status.go` and in `newExchangeBlock` in `internal/panel/page_summary.go` (`Export filter: …`, first detail line). Make T018 pass.

**Checkpoint**: All user stories work on their own.

---

## Phase 6: Polish & Cross-Cutting Concerns

**Purpose**: Template, docs and the final gates

- [ ] T022 [P] Add the key to the config template of feature 024, if `internal/config/template.toml` exists: the three commented lines from `contracts/sync-export-config.md` ("Config template") inside the `# [sync]` block, and `sync.export_projects` in `internal/config/testdata/template_keys.txt`. Run the template tests. If the file does not exist (feature 024 not merged), write a note in the PR body that feature 024 must add the key, and skip this task.
- [x] T023 [P] Add a section "## 10. Brain sync: export filter" to `docs/setup.md` in English (FR-012): what the key does, the default (empty = all projects), the privacy purpose (a sync folder in a work cloud drive), an example `[sync]` block, the restart rule, how to check it with `memortex status` and `memortex exchange`, that a removed project's notes leave the folder on the next run without deleting local cards, and that cards already imported on other PCs stay there.
- [x] T024 [P] Update `docs/design/architecture.md`: in the sync part (the "Import." bullet area), add one "Export." line: the export writes only the own cards that `sync.export_projects` allows; tombstones use the full own card set.
- [x] T025 Run `mise exec -- graphify update .` to refresh the knowledge graph.
- [x] T026 Run `mise run check`. Fix every failure. Then run the manual scenarios of `specs/025-sync-export-filter/quickstart.md` against a test sync folder (not a real cloud drive) and record the result in the PR body.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies. T001 → T002 → T003 (same package, sequential).
- **Foundational (Phase 2)**: after Setup. T004 → T005; T006 parallel; T007 after T003 and T005.
- **US1 (Phase 3)**: after Foundational.
- **US2 (Phase 4)**: after US1 (T015 uses the dropped set from T011 and the split from T012).
- **US3 (Phase 5)**: after Foundational only (needs T005, T006). It can run in parallel with US1/US2.
- **Polish (Phase 6)**: after all stories. T022 also depends on feature 024.

### Within Each User Story

- Tests first, red, with the stub from Setup; then the implementation makes them green.
- One commit per task (`feat(t011): ...`, lower-case scope).

### Parallel Opportunities

- T004 and T006 (different packages).
- T008, T009, T010 (different test files of US1).
- T013 and T014 (different packages).
- T017 and T018; T021 next to T019/T020 once T019 is done.
- T022, T023, T024 (different files).

---

## Parallel Example: User Story 1

```text
Task: "T008 [US1] ExportFilter.apply table tests in internal/brainsync/export_filter_test.go"
Task: "T009 [US1] filtered export tests in internal/brainsync/export_test.go"
Task: "T010 [US1] two-instance test in internal/brainsync/twoinstances_test.go"
```

## Parallel Example: User Story 3

```text
Task: "T017 [US3] status tests in internal/app/status_test.go"
Task: "T018 [US3] TUI and panel tests in internal/tui/status_test.go and internal/panel"
```

---

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate with quickstart scenario 1. The privacy boundary already holds for new folders.

### Incremental Delivery

1. Setup + Foundational → the key loads, nothing changes.
2. US1 → only listed projects are written (MVP).
3. US2 → old notes leave the folder; correct tombstone and filtered counts. Ship US1 and US2 together
   for a real cloud drive, because without US2 old notes of a removed project stay in the drive.
4. US3 → the user can see the filter.
5. Polish → template, docs, gates.

### Notes

- Do not edit the specs of feature 020; `contracts/sync-export-config.md` replaces its export rule.
- Collected text still goes through redaction in `obsidian.Export`; the filter adds no export path.
