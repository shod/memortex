# Contract: `memortex backfill-projects`

## Synopsis

```text
memortex [global flags] backfill-projects [--dry-run] [--json]
```

## Flags

| Flag | Default | Meaning |
|------|---------|---------|
| `--dry-run` | false | Compute and print the report. Write nothing. Make no backup. |
| `--json` | false | Print the report as JSON |

## Behavior

1. Take the single-instance lock. If the daemon holds it, print the message
   `the daemon is running; stop it first` and exit with the existing "already running" code.
2. Open the store read-write (applies pending migrations as usual).
3. If at least one item can be linked and this is not a dry run, write the backup first. If the
   backup fails, exit with an error and change nothing.
4. Run the backfill in one transaction.
5. Print the report.

## Output (text)

```text
projects created: 22
items linked:     443
cards linked:     1385
items skipped:    1
backup:           <path or "none">
```

## Output (`--json`)

```json
{"projects_created":22,"items_linked":443,"cards_linked":1385,"items_skipped":1,"backup":"<path>","dry_run":false}
```

## Exit codes

Use the codes that exist in `internal/app`: OK, usage, config, already running, and the general
error code. This command adds none.

## Guarantees

- Idempotent: a second run reports zeros and writes nothing.
- Does not change an item or card that already has a project.
- Output has no folder paths, only counts and the backup path.
