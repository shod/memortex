# Quickstart: Automatic Projects

How to check that the feature works. Data model: [data-model.md](data-model.md). Command:
[contracts/backfill-projects-cli.md](contracts/backfill-projects-cli.md).

## Prerequisites

1. Run `mise install` and `mise run setup`.
2. Run `mise run build`.

## 1. Automated checks

1. Run `mise run test`. The slug, store, collector and backfill tests must pass.
2. Run `mise run check`. It must pass.

## 2. New sessions get a project

1. Stop the daemon if it runs.
2. Start it: `bin/memortex run`.
3. Work one short session in a folder, for example `C:\Projects\demo`.
4. After the next collection, run `bin/memortex search --project demo <word from the session>`.
5. Expect: the card of that session appears.

## 3. Backfill of old data

1. Stop the daemon.
2. Run a dry run: `bin/memortex backfill-projects --dry-run`.
   Expect: projects created is the number of different slugs (not more than 23); nothing is written.
3. Run the real command: `bin/memortex backfill-projects`.
   Expect: a backup path in the output and a file `memortex.db.pre-projects.*.bak` in the data folder.
4. Run the command again.
   Expect: all numbers are 0, backup is `none`.
5. Start the daemon and run `bin/memortex search --project scribe <word>`.
   Expect: only cards from `scribe` sessions.

## 4. Edge checks

- Two folders with the same last name in different places give one project.
- `C:\Projects\Tripbot` and `c:\projects\tripbot` give one project `tripbot`.
- A session in the home folder or in a drive root has no project.
- The stored `local_path` of every project has no secret (use the redaction test set).

## Rollback

Stop the daemon. Copy the `memortex.db.pre-projects.*.bak` file over `memortex.db`. Delete `memortex.db-wal`
and `memortex.db-shm`. Start the daemon.
