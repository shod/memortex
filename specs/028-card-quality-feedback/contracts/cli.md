# Contract: CLI

## New command `rate`

```text
memortex rate <card-id> useful|wrong [--reason "<text>"]
```

- Sends `POST /feedback` with `source=user`, `client=cli`.
- Output: `Card 42 marked wrong (useful 1, wrong 3).` or `Card 42: already marked wrong in the last
  10 minutes.`
- Exit codes: `0` saved or duplicate; `2` bad arguments (usage text); `1` card not found, daemon not
  running, or API error (message on stderr, the same mapping as `note` and `reject-link`).

## Changed command `status`

One new line after `MCP failures (24 h)`:

```text
Quality:            thin 7% · dup groups 3 · unused 12 · wrong 2 · built 12 min ago
```

Before the first build: `Quality:            not built yet`. After a failed build:
`Quality:            last build failed (<error class>)`, plus the counts of the last good build if any.

## Changed commands `search`, `recent`, `decisions`, `card`

They print the same `Marked wrong by feedback (useful N, wrong M).` line as the MCP text form. They do
not report usage (FR-026).
