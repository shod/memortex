# Quickstart: Due Items

Feature 033. This guide checks the feature end to end. Contracts: [contracts/](contracts/). Rules:
[data-model.md](data-model.md).

## Prerequisites

- A build of this branch: `mise run build` (gives `bin/memortex`).
- A test data folder, for example `C:\Temp\due-notes`, and a config with a markdown source for it
  (feature 031, `docs/markdown-source.md`).

## 1. Prepare the notes

Create these files in the folder. Use today = the real date; write dates relative to it.

| File | Frontmatter | Expected |
| --- | --- | --- |
| `late.md` | `owner: anna`, `next_action: send the draft`, `next_action_date: <today − 3>` | overdue 3d |
| `today.md` | `owner: oleg`, `next_action_date: <today>` | due today |
| `soon.md` | `owner: anna`, `next_action_date: <today + 3>` | upcoming 3d |
| `later.md` | `owner: anna`, `next_action_date: <today + 30>` | not listed with the default 7 days |
| `done.md` | `status: done`, `next_action_date: <today − 10>` | not listed |
| `bad.md` | `owner: anna`, `next_action_date: soon` | counted as a bad date |
| `plain.md` | no frontmatter | never listed |

Give `bad.md` an old modification time (more than 14 days ago), for example in PowerShell:
`(Get-Item bad.md).LastWriteTime = (Get-Date).AddDays(-20)`. Expected: stalled 20d.

## 2. Index the notes

1. Start the daemon: `bin/memortex run`.
2. Wait until `bin/memortex status` shows the source with 7 files.

## 3. Check the CLI

1. Run `bin/memortex due`.
   Expected: the order `late.md`, `today.md`, `soon.md`, then `bad.md` (stalled, no date), and the
   last line `Total 4: 1 overdue, 1 due today, 1 upcoming, 1 stalled, 1 bad date.`
2. Run `bin/memortex due --days 30`. Expected: `later.md` is added after `soon.md`.
3. Run `bin/memortex due --owner ANNA`. Expected: only the notes of `anna`.
4. Run `bin/memortex due --days 400`. Expected: exit code 1 and `invalid days: must be 0–365`.
5. Run `bin/memortex due --json`. Expected: one JSON line with the fields of
   [contracts/mcp-list-due.md](contracts/mcp-list-due.md).

## 4. Check the status line

1. Run `bin/memortex status`. Expected: a line `due: 1 overdue` after the markdown block.
2. Remove the markdown source from the config and restart the daemon.
   Expected: no `due:` line in `status`.

## 5. Check the MCP tool

1. Start an agent with the memortex MCP server.
2. Ask "what is due this week?". Expected: the agent calls `list_due` and lists the same items.
3. Call `list_due` with `scope: "team"` while no bundle is configured. Expected: an empty list.

## 6. Automated checks

1. Run `mise run test`. The table tests of `SelectDue`, the store query test, the config tests, the
   CLI test and the scope control-set test pass.
2. Run `mise run check`. It must pass.
