# Contract: CLI `memortex due` and the `status` line

Feature 033 (FR-021…FR-023, FR-026).

## `memortex due`

```text
memortex due [--days N] [--owner NAME] [--scope personal|team|all] [--limit N] [--json]
```

| Flag | Default | Rule |
| --- | --- | --- |
| `--days` | `[due].days` (7) | 0–365 |
| `--owner` | none | 1–200 characters |
| `--scope` | `all` | `personal`, `team`, `all` |
| `--limit` | 20 | 1–100 |
| `--json` | false | print the `DueAnswer` JSON on one line |

- The command calls the same shared function as `list_due`. The text output is the tool text
  ([mcp-list-due.md](mcp-list-due.md)).
- It opens the database read-only and does not need the daemon.
- Exit codes: `0` success (also for an empty list); `2` usage error (an extra argument);
  `1` a bad flag value (the tool error text on stderr) or a store error.
- A missing database: `store not found: <path>` on stderr, exit `1` (same as `recent`).

## `memortex status`

When at least one markdown source is enabled, the text output has one new line after the
`Markdown sources:` block:

```text
due: 2 overdue
```

- `0 overdue` is printed too, so the user sees that the check ran.
- The count covers all scopes and ignores the stall rule.
- `GET /status` has `"due": {"overdue": 2}`; the field is left out without an enabled markdown source.
- Without an enabled markdown source, the text and JSON output are the same as before the feature.
