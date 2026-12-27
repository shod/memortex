# Contract: `memortex export`

## Synopsis

```text
memortex [global flags] export [--dir <path>] [--json]
```

## Flags

| Flag | Default | Meaning |
|------|---------|---------|
| `--dir` | `[export] obsidian_dir` | Export folder for this run. Must pass the same checks as the config key |
| `--json` | false | Print the report as JSON |

## Behavior

1. Resolve the folder: `--dir`, else the config value. If both are empty, print
   `export is off: set [export] obsidian_dir in <config path> or pass --dir` and exit with code 2
   (usage).
2. Create the folder if it does not exist.
3. Take the export lock (`<dir>/.memortex-export.lock`). Wait up to 60 s. If it stays busy, print
   `another export is running in <dir>; try again later` and exit with code 1.
4. Open the store read only. The daemon may run at the same time.
5. Read the snapshot, run the export, release the lock.
6. Print the report. Exit 0 when `failed` is 0, else exit 1.

The command never writes to the database.

## Output (text)

```text
written:   120
updated:   3
removed:   1
unchanged: 876
failed:    0
duration:  1.4s
```

## Output (`--json`)

```json
{"dir":"<path>","written":120,"updated":3,"removed":1,"unchanged":876,"failed":0,"bad_atoms":0,"duration_ms":1400}
```

## Daemon Runner (same export function)

- Starts only when `obsidian_dir` is set.
- Runs at daemon start, 30 s after the last `card.created` or `sync.finished` event, and every 60 min.
- Skips a run when the export lock is busy.
- Logs `export.finished` with the counts (info) or `export.failed` with the error class (warn). Never logs
  a path or a title.
- A failed run never stops the daemon.
