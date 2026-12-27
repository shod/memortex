# Due items: user guide

Memortex shows which notes need action. It reads the frontmatter of your markdown notes. It needs no
LLM call. For all features, see [`features.md`](features.md).

## What a due item is

A due item is a markdown note that needs your action. A note is a due item in one of two cases:

- Its next action date is in the past, is today, or comes within the window (7 days by default).
- It is a tracked note and nobody changed its text for a long time (14 days by default).

A tracked note has at least one of these frontmatter fields: the date, the owner or the next action.
A note without them is never a due item.

## 1. Add the fields to a note

Add a YAML block at the start of the file. For the markdown source, see
[`markdown-source.md`](markdown-source.md).

```yaml
---
title: Contract renewal
owner: anna
next_action: send the draft
next_action_date: 2026-11-25
status: open
---
```

- `owner` is the person who acts. A list of owners is joined with a comma and a space.
- `next_action` is the short text of the next step.
- `next_action_date` is the date. Use the form `YYYY-MM-DD`. A time after the date is allowed. Only
  the day counts.
- `status` closes the note. A closed note is not a due item.

A date in another form (for example `30.11.2026`), a list or a map is a **bad date**. Memortex counts
bad dates and shows the count. The note can still be stalled.

## 2. Change the settings

All settings are optional. A change of `config.toml` needs a daemon restart.

Add a `[due]` table to `config.toml`:

```toml
[due]
date_field = "next_action_date"
owner_field = "owner"
next_action_field = "next_action"
status_field = "status"
closed_statuses = ["done", "closed", "cancelled"]
days = 7
stall_days = 14
```

| Key | Default | Meaning |
| --- | --- | --- |
| `date_field` | `next_action_date` | The frontmatter key of the due date. |
| `owner_field` | `owner` | The frontmatter key of the owner. |
| `next_action_field` | `next_action` | The frontmatter key of the next action. |
| `status_field` | `status` | The frontmatter key of the status. |
| `closed_statuses` | `["done", "closed", "cancelled"]` | The status values that close a note. Case does not matter. `[]` turns the rule off. |
| `days` | `7` | The default window in days. Allowed: 0 to 365. |
| `stall_days` | `14` | A tracked note with no change for more days is stalled. Allowed: 0 to 3650. `0` turns the rule off. |

Each key name has 1 to 100 characters. For the full template, see
[`template.toml`](../internal/config/template.toml).

## 3. Read the marks

Each due item has one or more marks:

| Mark | Meaning |
| --- | --- |
| `OVERDUE 3d` | The date is 3 days in the past. |
| `TODAY` | The date is today. |
| `UPCOMING 4d` | The date comes in 4 days. |
| `STALLED 20d` | The text did not change for 20 days. |

- "Today" is the calendar day in the time zone of the machine that runs the daemon.
- "Last change" is the last time that Memortex saw a new text. A new file time alone does not count.
- Items with a date mark come first. Items that are only stalled come after them.

## 4. Run `memortex due`

Run:

```text
memortex due [--days N] [--owner NAME] [--scope personal|team|all] [--limit N] [--json]
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--days` | `[due].days` | The window in days. Allowed: 0 to 365. |
| `--owner` | none | Show only the items of this owner. 1 to 200 characters. Case does not matter. |
| `--scope` | `all` | `personal`, `team` or `all`. |
| `--limit` | `20` | The maximum number of items. Allowed: 1 to 100. |
| `--json` | off | Print the answer as one line of JSON. |

The command reads the database. It does not need the daemon. Example output:

```text
OVERDUE 3d, STALLED 20d | 2026-11-25 | Contract renewal | owner: anna | next: send the draft | contracts/acme.md (notes, team) | card 412
TODAY | 2026-11-28 | Weekly report | owner: oleg | reports/week.md (notes, personal) | card 77
STALLED 31d | no date | Vendor list | owner: anna | lists/vendors.md (notes, team)
Total 3: 1 overdue, 1 due today, 0 upcoming, 2 stalled, 1 bad date.
```

- A missing field is left out of the line.
- With no items, the command prints `Nothing is due in the next 7 days.` With `--days 0`, it prints
  `Nothing is due today.`
- With more items than the limit, the last line adds `Showing 20 of 32.`
- An empty list is not an error. The exit code is `0`.
- A bad flag value gives exit code `1` and a message, for example `invalid days: must be 0–365`.
- An extra argument gives exit code `2`.

## 5. Ask the agent: MCP tool `list_due`

The MCP server has the read-only tool `list_due`. It takes the same values as the command: `scope`,
`owner`, `days` and `limit`. It gives the same items in the same order.

Example questions for your agent:

- "What is due this week?"
- "What is overdue?"
- "What does anna have to do?"

The agent calls `list_due`. Each item has a `card_id`. The agent can call `get_card` with this id to
see the details.

## 6. Read the `status` line

When at least one markdown source is enabled, `memortex status` shows one line after the
`Markdown sources:` block:

```text
due: 2 overdue
```

- `0 overdue` is shown too. It tells you that the check ran.
- The count covers all scopes and ignores the stall rule.
- `GET /status` has the same number in `"due": {"overdue": 2}`.
- Without an enabled markdown source, the line is not shown.

## Scope

Each due item has a scope: `personal` or `team`. The scope comes from the source of the note. For
the rules, see [`team-scope.md`](team-scope.md).

- A request with `team` never returns a `personal` item.
- A request with `all` returns both. Each item shows its scope.

## What is out of scope

- Only markdown notes give due items. Session cards and manual notes do not.
- Memortex sends no reminder and no push message.
- The tray, the TUI and the panel do not show due items.
- Memortex does not change your notes. It only reads the stored frontmatter.
