# Code Review: Phase 4

**Date**: 2026-11-14
**Feature**: specs/020-brain-sync
**Scope**: git diff 020-brain-sync...HEAD (T034–T044, User Story 2)
**Files reviewed**: 41
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 1 | 1 |
| Correctness | 1 | 1 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **2** | **3** | **6** |

## Must fix (CRITICAL)

1. Re-carding writes a tombstone for a live card uid — `internal/brainsync/export.go:118`
2. MCP `get_card` shows `Origin:` on every own card — `internal/app/mcp.go:69`

## Findings

### [CRITICAL] Re-carding writes a tombstone for a live card uid

- **Category**: Correctness
- **File**: `internal/brainsync/export.go:118`
- **Problem**: `removedUIDs` decides that a card is gone by the manifest key
  `card:<local id>`. Re-carding (`storeCardsTx`, `internal/store/cardresult.go:116`) and
  `ApplyReuse` delete the old rows and insert new rows. The new rows keep the uid (research R4)
  but get a new local id. The note path `cards/<project>/<uid>.md` stays the same, but its old
  manifest key `card:<old id>` is not in the snapshot. So the next export writes
  `tombstones/<uid>.json` for a card that still lives, and then writes the note again. The other
  instance drops the note (`dropTombstoned`), deletes the card and records the pair in
  `sync_tombstones`. `importCardTx` (`internal/store/syncimport.go:413`) then refuses the card
  forever, also after the origin prunes the tombstone. Result: silent, permanent loss of own cards
  on every other instance after each re-carding. This breaks FR-003/FR-018 and SC-008 ("delete
  the right card only"). No test covers re-carding before an export.
- **Recommendation**: Build the live set from the uids of the snapshot cards (or from the planned
  note paths), not from local ids. A manifest card note is removed only when its uid is not in the
  snapshot. Also skip (or delete) an existing own tombstone when its uid is live again. Add a test:
  export, re-card the batch (new ids, same uids), export again, and assert that no tombstone exists.

### [CRITICAL] MCP `get_card` shows `Origin:` on every own card

- **Category**: Spec compliance
- **File**: `internal/app/mcp.go:69`
- **Problem**: The MCP server opens its store with `store.Open(ctx, dbPath, store.ReadOnly)`
  and no `WithInstance` option. `cardOrigin` (`internal/store/mcpread.go:252`) sets
  `Own = o.ID == "" || o.ID == s.instanceID`. With an empty `s.instanceID`, every own card that has
  an origin (all cards after `EnsureCardIdentity`) gets `Own = false`. `getCardTool`
  (`internal/mcpserver/tools.go:196`) then sets `Origin`, and `formatCardText` prints
  `Origin: <own instance id>` for own cards. T039/T044 and FR-017 ask for the line only on a foreign
  card. The unit tests use a store with an instance id, so they do not find this. This is not the
  accepted "store without an instance id does not guard" case: the MCP server is a separate process
  that the daemon does not open.
- **Recommendation**: Pass the instance option to the MCP store (`loadInstance(cfg)` or a
  read-only instance id lookup), as `internal/app/api.go:173` does for the API store. Add an
  app-level test that `get_card` on an own card has no `Origin` line.

### [WARNING] `ImportReport.Deleted` is always 0

- **Category**: Correctness
- **File**: `internal/store/syncimport.go:233`
- **Problem**: `applyImportChunk` counts `rep.Deleted`, but the loop in `ApplyImport` adds only
  `Created`, `Updated` and `Unchanged` of each chunk. The `Deleted` count is lost.
  `brainsync.Run` (`internal/brainsync/exchange.go:104`) sums `ir.Deleted`, so the exchange report
  and later the status (US4) never show deletions.
- **Recommendation**: Add `rep.Deleted += part.Deleted` in the chunk loop. Assert `rep.Deleted == 1`
  in `TestApplyImportTombstoneDeletesCard`.

### [WARNING] A tombstoned late note counts as Unchanged

- **Category**: Spec compliance
- **File**: `internal/store/syncimport.go:413`
- **Problem**: A note whose pair is in `sync_tombstones` returns `importUnchanged`. The report then
  counts a refused, deleted card as "unchanged". FR-020 asks for clear counts. The user cannot see
  that a late copy was blocked.
- **Recommendation**: Return a separate result (for example count it in `Refused` or in a new
  `Tombstoned` count) and keep the report honest. Update `TestApplyImportTombstoneBlocksLateNote`
  to check the count.

### [WARNING] No test for tombstones of another origin

- **Category**: Test quality
- **File**: `internal/store/syncimport.go:260`
- **Problem**: `applyImportChunk` skips a tombstone whose origin differs from the batch instance.
  This is the main guard that a foreign folder can never delete an own card or a card of a third
  instance. No test in `internal/store/syncimport_test.go` sends such a tombstone (own origin, or
  a third instance id with an existing card uid). The scan side checks the origin too
  (`internal/brainsync/scan.go:238`), but the store guard has no test.
- **Recommendation**: Add a test: an own card and a card of instance C exist; a batch of instance B
  holds tombstones with the own origin and with origin C for those uids; assert that both cards stay
  and that `sync_tombstones` has no row for them.

### [INFO] Foreign card error message can name an empty instance

- **Category**: Correctness
- **File**: `internal/store/identity.go:141`
- **Problem**: When `sync_instances` has no row for the origin, the message is
  `card belongs to instance ""; change it there`. FR-019 asks for a reason that names the origin.
  This is possible only in rare cases (a row removed, or test data).
- **Recommendation**: Fall back to `e.Origin` when `e.Name` is empty, as the panel and TUI do.

### [INFO] `LinkCardEntity` has no ownership guard

- **Category**: Spec compliance
- **File**: `internal/store/graph.go:139`
- **Problem**: Possible gap. `LinkCardEntity` adds an entity link to any card, also a foreign one.
  Research R5 does not list it, and today only tests call it. A future caller could change a
  foreign card without a refusal.
- **Recommendation**: Call `s.foreignOwner` here too, or document why entity links are local data.

### [INFO] An `auto` upsert can turn an imported manual link into an auto link

- **Category**: Correctness
- **File**: `internal/store/graph.go:239`
- **Problem**: Possible issue. `UpsertCardLink` with origin `auto` is allowed on a foreign card. Its
  `ON CONFLICT ... origin = excluded.origin` changes an existing manual link of the origin to
  `auto`. The next import of that card then does not delete it as a manual link, and the auto
  rebuild deletes it. The manual link of the origin is lost locally until the note changes.
- **Recommendation**: Keep `origin = 'manual'` on conflict when the old row is manual
  (`CASE WHEN card_links.origin = 'manual' THEN 'manual' ELSE excluded.origin END`).

### [INFO] Pending links to own cards resolve only on an import with cards

- **Category**: Correctness
- **File**: `internal/store/syncimport.go:270`
- **Problem**: Possible issue. `resolvePendingLinksTx` runs only in a chunk with cards. A pending
  link whose target is an own card that the carder makes later resolves only when some later
  import brings a changed card. A pending row whose target is an own card that is later deleted
  stays forever (own deletes do not go into `sync_tombstones`).
- **Recommendation**: Run `resolvePendingLinksTx` at the end of every `ApplyImport`, also for
  tombstone-only batches, and drop pending rows whose own target does not exist.

### [INFO] A late copy of a tombstoned note is read and hashed on every run

- **Category**: Performance
- **File**: `internal/brainsync/scan.go:268`
- **Problem**: `dropTombstoned` also drops the `sync_files` row of a tombstoned note. A late copy
  that stays in the folder has no state row, so each run reads and hashes it again until the
  tombstone is pruned. The cost is small for a few files.
- **Recommendation**: Keep the file row (with the uid) and drop only the card, so the size and
  time check skips the file.

### [INFO] No end-to-end deletion test across two instances

- **Category**: Test quality
- **File**: `internal/brainsync/twoinstances_test.go:416`
- **Problem**: `TestTwoWayExchange` covers create and exchange, but no test deletes or re-cards an
  own card on A and then runs export on A and import on B. Such a test would find the CRITICAL
  re-carding finding above.
- **Recommendation**: Add a two-instance test for delete (card gone on B) and re-card (card stays
  on B).

## Positives

- The ownership guard sits in the store (`foreignOwner`), so `UpdateCard`, `DeleteCard`, manual
  `UpsertCardLink` (both ends) and `BackfillProjects` are covered in one place; the CLI backfill
  opens the store with the instance option.
- Tombstones are checked twice: the scan checks format, origin, uid and file name, and the store
  applies only tombstones whose origin equals the batch instance; an own-instance batch is refused.
- The tombstone is written atomically before the note is removed, so a crash does not lose a delete.
- Conflict-copy resolution is deterministic (change time, then path) and also sees unchanged
  copies from the state rows.
- Warning messages never contain file text, and the header name is redacted.
- `ForeignCardError` maps to HTTP 409 `foreign_card` with a message that holds only the instance
  name.

REVIEW_RESULT: critical=2 warning=3 info=6 report=specs/020-brain-sync/reviews/phase-4-workflow-kit-review.md

## Fix round 1

Commit `8304f16` fixed both CRITICAL findings, all WARNING findings and one INFO finding before the merge.

- CRITICAL 1: `removedUIDs` decides "removed" by uid. A live card also removes an old own tombstone. New tests: `TestExportRecardedCardKeepsNoteAndWritesNoTombstone`, `TestRecardedCardStaysOnOtherInstance`, `TestDeletedCardGoesFromOtherInstance`.
- CRITICAL 2: `openReadOnly` keeps the instance id. MCP, search and export CLI load the instance with the new read-only `brainsync.LoadInstance`. New test: `TestMCPGetCardOwnCardHasNoOrigin`.
- WARNING 1: `ApplyImport` adds `Deleted` from each chunk.
- WARNING 2: new `ImportReport.Blocked` counts notes that a tombstone blocks (FR-020 "skipped").
- WARNING 3: new test `TestApplyImportIgnoresTombstoneOfAnotherOrigin`.
- INFO: `ForeignCardError` uses the origin id when the name is empty.

CHECKS after the fix round: all packages ok, golangci-lint 0 issues, go-arch-lint OK.
