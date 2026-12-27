# Research: Sync export project filter

All Technical Context items are known. No NEEDS CLARIFICATION is left. The decisions below come from
the code of feature 020 (`internal/brainsync`, `internal/export/obsidian`, `internal/config`).

## R1. Where the filter applies

- **Decision**: `brainsync.Export` takes the full own snapshot and an `ExportFilter`. The tombstone
  step (`writeTombstones`, `removedUIDs`) uses the **full** snapshot. The note step
  (`obsidian.Export`) uses the **filtered** snapshot.
- **Rationale**: `removedUIDs` treats a manifest note whose uid is not in the snapshot as a deleted
  card. With the full snapshot, a filtered card is still live, so no tombstone is written (FR-005).
  A deleted card is not in the full snapshot, so its tombstone is written for any project (FR-007).
  `obsidian.Export` already removes every manifest note that is not planned, so a dropped card note
  leaves the folder on the same run (FR-004), and comes back when it is planned again (FR-006).
- **Alternatives considered**:
  - Filter the snapshot in `Run` before `Export`: rejected. Every filtered card would look deleted and
    get a tombstone, and other instances would delete live cards.
  - Filter in the store query (`ExportSnapshot`): rejected. The tombstone step needs the full set of
    live uids.

## R2. No extra state for filtered notes

- **Decision**: no new manifest, table or state file. The existing obsidian manifest is the only
  record of what is in the folder.
- **Rationale**: the manifest already lists every written note. A note not planned in this run is
  removed. A changed list therefore needs no fingerprint (unlike the import filter, research R14 of
  feature 020), because the export recomputes the whole planned set on every run.
- **Alternatives considered**: a fingerprint row as for the import: not needed, the export is not
  incremental per file the way the scan is.

## R3. Counts: FilteredOut and Tombstones

- **Decision**: `ExportReport` gets `FilteredOut int` and `Tombstones int`.
  - Before the note step, `Export` builds the set of **filtered uids**: uids of live own cards that the
    filter drops.
  - `FilteredOut` = card notes in the manifest before the run with a filtered uid, minus those still in
    the manifest after the run (a failed removal stays in the manifest and is not counted).
  - `Tombstones` = `len(Notes.RemovedCardKeys) - FilteredOut`.
  - `internal/app` maps `Tombstones` to `exchange_state.tombstones_written` and `TombstonesWritten`,
    and `FilteredOut` to the new API field `export.filtered`. It no longer reads
    `len(RemovedCardKeys)` directly.
- **Rationale**: `RemovedCardKeys` lists removed card notes whose key is not in the planned notes, so
  it now also holds filtered cards. Matching by uid (the file name) is the same rule as
  `removedUIDs`, so a re-carded card (same uid, new local id) is classified right.
- **Alternatives considered**: a new field in `obsidian.Report` with removed paths: rejected, it
  changes the obsidian package for a sync-only need.

## R4. What the filtered snapshot holds

- **Decision**: `ExportFilter.apply(snap)` returns:
  - cards whose project slug is in the list (a card without a project is dropped, FR-002);
  - projects whose slug is in the list and that have at least one kept card;
  - entities that at least one kept card links;
  - on each kept card, links whose target is not a dropped own card. A link to a card that is not in
    the full snapshot (for example an imported card of another origin) is kept, as before.
  - The empty filter returns the snapshot unchanged (FR-003, SC-003).
- **Rationale**: the sync mode writes project and entity notes too. An entity name or a project name of
  another project is private data and must not leave the PC. A sync link to a dropped own card would
  point to a card that the peer never receives. Wiki links (`Related`) already drop a target that is
  not in the snapshot (`names.Cards` has no entry).
- **Alternatives considered**: keep all entity and project notes: rejected, it leaks names of
  filtered projects.

## R5. Slug rules

- **Decision**: the same rules as `sync.import_projects`: a TOML array of strings, matched exactly
  (case-sensitive, no trim) against the card's project slug. An empty string in the list matches no
  project. A list with only unknown slugs writes no card note. No new validation.
- **Rationale**: FR-009 and the spec edge cases ask for the same behavior as the import filter. Today
  `import_projects` has no trim and no validation; a type error comes from the TOML decoder with
  file, line, column and key (`decodeError`).
- **Alternatives considered**: trim and lower-case the slugs: rejected, the two filters would behave
  differently. A shared normalization for both lists is a separate backlog item if needed.

## R6. Status and output shape

- **Decision**:
  - `apiproto.ExchangeStatus.ExportProjects []string` (`export_projects`, omitted when empty). The
    views print `export filter: all projects` when it is empty and `export filter: a, b` when not.
    The line is shown only when the exchange is on.
  - `apiproto.ExchangeExport.Filtered int` (`filtered`) in `POST /exchange` and in the CLI text line
    `exchange: export written W, updated U, removed R, tombstones T, filtered F`.
  - `last_run.export.filtered` in `GET /status` is not added: the count is not stored, so no schema
    change is needed. The status shows the active filter, which is what FR-011 asks.
- **Rationale**: FR-011 needs the active list; FR-013 needs the count of the manual run. Storing the
  count would need a migration for no requirement.
- **Alternatives considered**: a new `exchange_state.filtered` column: rejected (no requirement,
  constitution IV migration cost).

## R7. Config template and docs

- **Decision**: add a commented `# export_projects = []` line with a short comment to the `[sync]`
  block of `internal/config/template.toml` (feature 024). Add a section "Brain sync: export filter" to
  `docs/setup.md`: the key, the default, the privacy purpose, the restart rule and the limit that
  already imported cards stay on other instances (FR-012). Update one line in
  `docs/design/architecture.md`.
- **Rationale**: feature 024 adds a test that every config key is in the template, so the key must be
  there. The repository has no other user doc for the sync.
- **Order**: implement after feature 024 merges. If 025 merges first, feature 024 adds the key.

## R8. Config reload

- **Decision**: no reload. The daemon builds the exchange runner from the config at start
  (`buildExchangeRunner`); the `exchange` command without a daemon reads the config on each call.
- **Rationale**: the same rule as the other sync keys (spec Assumptions, FR-010).
