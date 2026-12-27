# Contract: exchange output with the export filter

Changes to the outputs of feature 020 (`specs/020-brain-sync/contracts/exchange-cli.md`) and to
`GET /status`. All changes are additive.

## GET /status — `exchange` object

New field `export_projects` (omitted when the list is empty):

```json
"exchange": {
  "enabled": true,
  "instance": {"id": "…", "name": "work-pc"},
  "export_projects": ["acme-b2c"],
  "last_run": { "...": "unchanged" }
}
```

- The field is present only when `enabled` is true and the list is not empty.
- `last_run.export` gets `"filtered": 0`. The count is not stored, so it is always 0 there.

## `memortex status` — Exchange block

One new detail line, right after the `Exchange:` head line, when the exchange is on:

```text
Exchange:      on (work-pc, 3f2a9c1d…)
  export filter: acme-b2c
  last run: 2026-11-16 10:42 (timer), ok
  ...
```

- Empty list: `export filter: all projects`.
- Several slugs: joined with `,` in config order. Each slug is cut to one line.
- The exchange is off: no filter line.

The TUI status screen and the panel exchange block show the same text (`Export filter: …`).

## POST /exchange and `memortex exchange --json`

`export` gets `filtered`:

```json
"export": {"written": 0, "updated": 0, "removed": 12, "tombstones": 0, "filtered": 9}
```

- `removed`: every path removed in the run (card, project and entity notes), as before.
- `tombstones`: card notes removed because the card is gone. It no longer counts filtered notes.
- `filtered`: card notes removed because the filter drops their live card.

## `memortex exchange` — text

```text
exchange: export written 0, updated 0, removed 12, tombstones 0, filtered 9
exchange: import imported 0, updated 0, deleted 0, unchanged 4, skipped 0, failed 0
exchange: duration 0.4s
```

The exit codes do not change.
