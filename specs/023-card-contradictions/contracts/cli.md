# Contract: CLI Changes

Extends [022 cli](../../022-manual-notes-cli/contracts/cli.md). Global flags and exit codes stay.

## `reject-link <id> <id>` (new)

Removes the automatic contradiction links between two cards and stops the detection from creating
them again (FR-011).

| Item | Rule |
|---|---|
| Store access | none; the command calls the daemon (`POST /links/reject`) |
| Arguments | exactly two positive card ids, in any order; else exit 2 with usage |
| Flags | `--json` prints the API answer |
| Output | `Removed 1 link between #812 and #1290. The pair will not be linked again.` (the count is the number of removed rows) |
| No link | `no automatic link between #812 and #1290` on stderr, exit 1, nothing changes |
| Daemon down | `the brain daemon does not run; start it. Nothing was changed`, exit 1 |

## `decisions`, `recent`, `card`, `search` (changed output)

A card with marks gets one line per mark, after the card's own lines (text mode):

```text
   Superseded by #1290
   Conflicts with #1301, #1302
```

- `card` prints the lines after the title line.
- With `--json` the card objects get `superseded_by` and `conflicts_with` (arrays of ids), only when
  not empty.
- Cards without marks print exactly as before (FR-010).
- `decisions`, `recent` and `card` keep the same answer as the MCP tools (022 SC-002).
