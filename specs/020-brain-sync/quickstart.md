# Quickstart: Card Exchange Between Instances

Validation steps for feature 020. Contracts: [sync-folder](contracts/sync-folder.md),
[sync-config](contracts/sync-config.md), [exchange-cli](contracts/exchange-cli.md).

## Prerequisites

- `mise install` done; `mise run build` gives `bin/memortex`.
- Two data folders and two config files on one machine simulate two instances. A plain local folder
  replaces OneDrive.

## 1. Automated checks

1. Run `mise run check`. All gates pass.
2. Run `mise exec -- go test ./internal/brainsync/... ./internal/store/... ./internal/app/...`.
   Expected: the two-instance tests pass (US1, US2, US3), the secret corpus test passes (SC-005), the
   bad-file test passes (SC-006).

## 2. Two instances on one machine

1. Create `C:\tmp\sync`, `C:\tmp\a\config.toml` and `C:\tmp\b\config.toml`.
2. In A, set `data_dir = 'C:\tmp\a\data'`, `api_port = 47831`, `[instance] name = "inst-a"`,
   `[sync] dir = 'C:\tmp\sync'`.
3. In B, set `data_dir = 'C:\tmp\b\data'`, `api_port = 47832`, `[instance] name = "inst-b"`, the same
   `[sync] dir`.
4. Give A some cards: copy a test database with cards into `C:\tmp\a\data\memortex.db`, or let A card a few
   sessions.
5. Run `bin\memortex exchange --config C:\tmp\a\config.toml`.
   Expected: `export written N`; the folder `C:\tmp\sync\inst-a--<id>\cards\` has N notes.
6. Run `bin\memortex exchange --config C:\tmp\b\config.toml`.
   Expected: `import imported N`, no LLM call (the B status shows the same LLM cost as before).
7. Run `bin\memortex search --config C:\tmp\b\config.toml "<a word from an A card>"`.
   Expected: the A card is in the result (US1).
8. Run step 6 again. Expected: `imported 0, updated 0`, `unchanged N` (US1 scenario 2).

## 3. Delete and update

1. Change the summary of one A card in a test database and run the exchange on A, then on B.
   Expected: B shows `updated 1`; the card has the same uid (US1 scenario 3).
2. Delete one A card and run the exchange on A. Expected: `tombstones 1`; the file
   `tombstones/<uid>.json` exists.
3. Copy the old note back into the A folder by hand. Run the exchange on B.
   Expected: `deleted 1`; the card is not in B search (SC-008).

## 4. Bad files

1. Put a copy of a note with the last lines of the body removed into the A folder under a new name.
   Do not cut the front matter: that gives `bad_frontmatter`, not `partial`.
2. Run the exchange on B. Expected: exit 0, `skipped 1`, one warning of kind `partial`.
3. Run `bin\memortex status --config C:\tmp\b\config.toml`. Expected: the Exchange block shows the
   warning with the file name.
4. Remove the cut file and run the exchange on B. Expected: the warning is gone.

## 5. Filter and a new machine

1. Create instance C with an empty data folder and `import_projects = ["<one project>"]`.
2. Run the exchange on C. Expected: only cards of that project are in C (US3, SC-007).

## 6. Ownership

1. Run the store test `TestForeignCardWritesRefused`. Expected: update, delete, pin, importance and a
   manual link on a foreign card return `ErrForeignCard` with the origin name (FR-016, FR-019).

## 7. Exchange off

1. Run `bin\memortex exchange` with a config without `[sync]`.
   Expected: `exchange is off: set [sync] dir in <path>`, exit code 2.

## Run log

Run on 2026-11-14 (T063). Build: `mise run build` (`bin/memortex.exe`). Instances A, B and C used
separate data folders, API ports 47831, 47832 and 47833, one local sync folder and no daemon. A had 6
cards in 3 projects, made with the store API (no LLM).

- Section 2 (two instances): PASS. A: `export written 9` (6 cards and 3 project notes). B: `import
  imported 6`. Search on B finds the A card. Second B run: `imported 0, updated 0`. Notes:
  the run printed `unchanged 0`, but the quickstart says `unchanged N`. The cause was a code
  bug: `Run` did not add the scan count of unchanged files to the report. It is fixed (see the
  line at the end of this log). The export count N includes project notes. `search` needs
  `--config` before the query words (`search --config <file> <query>`); after the query it is
  ignored and the real store is read.
- Section 3 (delete and update): PASS. Update on A, then B: `updated 1`, same uid. Delete on A:
  `removed 1, tombstones 1`, and `tombstones/<uid>.json` exists. Old note copied back, then B:
  `deleted 1`, and the card is not in B search.
- Section 4 (bad files): PASS with doc mismatches. A note cut in the body gives exit 0 and one
  warning, "the note is cut or not fully synced; it will be read again". `status` shows the warning with
  the file name. After the file is removed, the next run is `ok` and the warning is gone. Mismatches:
  the warning text is not `partial file, will retry`, and the `skipped` count stays 0. A note cut
  in the front matter (first half) gives a `bad frontmatter` warning, not the partial one.
- Section 5 (filter): PASS. C with `import_projects = ["proj-1"]`: `imported 1, skipped 4`. Only
  the proj-1 card is in C (the deleted proj-1 card is not there).
- Section 6 (ownership): PASS. `go test ./internal/store/ -run TestForeignCardWritesRefused -count=1`
  gives `ok`. The test name matches.
- Section 7 (exchange off): PASS. Output `exchange is off: set [sync] dir in <path>`, exit code 2.

2026-11-14: steps 2.7, 2.8, 4.1 and 4.2 were corrected after the phase 7 review. The `unchanged` and
`skipped` counts were fixed in the code.
