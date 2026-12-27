# Quickstart: validate the sync export filter

## Prerequisites

- `bin/memortex` is built (`mise run build`).
- A test data folder with own cards in two projects, for example `a` and `b`, and one card without a
  project. Use a copy of real data or a fresh daemon run on two test sessions.
- A test sync folder, for example `C:\tmp\brain-sync-test`. Do not use a real cloud drive.

## Automated checks

1. Run `mise run test`.
2. Confirm that these tests pass:
   - `internal/brainsync`: the filter table tests and the export tests for US1 and US2;
   - `internal/brainsync`: the two-instance test, where the peer imports only project `a`;
   - `internal/config`: `export_projects` load, absent key and type error with position;
   - `internal/app`: status text, CLI text and JSON with `filtered`.
3. Run `mise run check`.

## Manual scenario 1 — only chosen projects leave the PC (US1)

1. Stop the daemon.
2. Set `[sync] dir = "C:\\tmp\\brain-sync-test"` and `export_projects = ["a"]` in `config.toml`.
3. Run `memortex exchange`.
4. Open the own instance folder under `C:\tmp\brain-sync-test`.
5. Expected: the card notes are only notes of project `a` (check the `project:` field in the
   frontmatter). No note of project `b`. No note of the card without a project. No project note of
   `b`. The `tombstones` folder has no new file.

## Manual scenario 2 — a removed project leaves the folder (US2)

1. Set `export_projects = ["a", "b"]`.
2. Run `memortex exchange`. Expected: notes of `a` and `b` are in the folder.
3. Set `export_projects = ["a"]`.
4. Run `memortex exchange`.
5. Expected: the text line shows `filtered N` with N equal to the number of `b` cards, and
   `tombstones 0`. The folder has no note of `b`. No tombstone for a `b` card.
6. Run `memortex search` (or the panel) for a `b` card. Expected: the local card is still there.
7. Set `export_projects = ["a", "b"]` again and run `memortex exchange`. Expected: the notes of
   `b` are written again.

## Manual scenario 3 — status (US3)

1. Start the daemon with `export_projects = ["a"]`.
2. Run `memortex status`. Expected: the Exchange block has `export filter: a`.
3. Stop the daemon. Remove the key. Start the daemon.
4. Run `memortex status`. Expected: `export filter: all projects`.

## Manual scenario 4 — empty filter is unchanged (SC-003)

1. Remove `export_projects`.
2. Run `memortex exchange` twice.
3. Expected: the second run shows `written 0, updated 0, removed 0, tombstones 0, filtered 0`. The
   folder holds the notes of all own cards, as before this feature.

## Clean up

1. Delete `C:\tmp\brain-sync-test`.
2. Restore `config.toml`.
