# Quickstart: validate the Obsidian export

## Prerequisites

- A database with cards (the live one or a copy).
- Obsidian installed (for the manual check only).

## 1. Automatic tests

1. Run `mise run test`.
2. Check that the tests of `internal/export/obsidian`, `internal/store` (snapshot), `internal/config`
   (export table) and `internal/app` (export Runner and command) pass.
3. Run `mise run check`. It must pass, including the arch rules.

## 2. Manual export with the command

1. Make an empty folder, for example `C:\tmp\brain-vault`.
2. Run `memortex export --dir C:\tmp\brain-vault`.
3. Check that the report shows `written` equal to the number of notes and `failed: 0`.
4. Check that `cards\`, `entities\`, `projects\` and `.memortex-export.json` exist.
5. Run the same command again.
6. Check that the report shows `written: 0`, `updated: 0`, `removed: 0` (spec SC-003).

## 3. Open the vault in Obsidian

1. Open `C:\tmp\brain-vault` as a vault in Obsidian.
2. Open a card note. Check the properties panel: id, type, project, occurred, keywords, entities.
3. Click a link in `Related` and a link in `Entities`. Each link opens a note.
4. Open the graph view. Check that cards group around entity and project notes.
5. Check for broken links: in the file explorer, no link shows as unresolved (spec SC-002).

## 4. User files stay

1. Put a file `my-note.md` in `C:\tmp\brain-vault\cards\`.
2. Run the export command 3 times.
3. Check that `my-note.md` is still there and unchanged (spec SC-007).

## 5. Daemon export

1. Set `[export] obsidian_dir = 'C:\tmp\brain-vault'` in `config.toml`.
2. Start the daemon with `memortex run`.
3. Wait for a new card (or run a sync from the tray).
4. Check that the note of the new card appears within one sync interval (spec SC-004).
5. Check the log: one `export.finished` record with counts, and no title or path in it.

## 6. Recovery

1. Delete `C:\tmp\brain-vault\.memortex-export.json`.
2. Run the export command.
3. Check that all notes are written again and `failed: 0` (FR-019).
