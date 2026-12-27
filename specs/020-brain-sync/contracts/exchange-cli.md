# Contract: `memortex exchange`, API and status

Decisions: [research.md](../research.md) R5, R12, R13.

## Command

```text
memortex exchange [--json]
```

Runs one export of own cards and one import of foreign cards now (FR-020).

- The daemon runs: the command calls `POST /exchange` on the local API and prints the result.
- The daemon does not run: the command takes the daemon lock, opens the store as the writer and runs the
  exchange in its own process. When the lock is busy for 60 s, it stops with exit code 1.

Text output:

```text
exchange: export written 3, updated 1, removed 0, tombstones 1
exchange: import imported 50, updated 2, deleted 1, unchanged 940, skipped 4, failed 1
exchange: duration 1.8s
warning: cloudpc--01JCY…/cards/acme-b2c/01JCY….md: partial file, will retry
```

`--json`:

```json
{
  "export": {"written": 3, "updated": 1, "removed": 0, "tombstones": 1},
  "import": {"imported": 50, "updated": 2, "deleted": 1, "unchanged": 940, "skipped": 4, "failed": 1},
  "duration_ms": 1800,
  "warnings": [{"folder": "cloudpc--01JCY…", "path": "cards/acme-b2c/01JCY….md", "kind": "partial", "message": "partial file, will retry"}]
}
```

Exit codes:

The codes follow the 010 `export` command.

| Code | When |
|------|------|
| 0 | The run ended and `failed` is 0; skipped files with warnings are allowed |
| 1 | Another exchange run holds the lock, the sync folder is not available, the run failed, or `failed` > 0 |
| 2 | `sync.dir` is not set: `exchange is off: set [sync] dir in <config path>` (FR-020) |

## API

`POST /exchange` (token as other write endpoints).

- 200: the JSON body above.
  When the sync folder is not available, the run is skipped: the body has `"skipped": true` and one
  `folder_unavailable` warning, and the command exits with code 1.
- 409 `{"error": {"code": "exchange_off", "message": "sync.dir is not set"}}`.
- 409 `{"error": {"code": "busy", ...}}` when a run is in progress.

New error code for every write endpoint that changes a card (now and later):

- 409 `{"error": {"code": "foreign_card", "message": "card belongs to instance \"cloudpc\"; change it there"}}`
  (FR-016, FR-019).

`GET /status` gets an `exchange` object:

```json
"exchange": {
  "enabled": true,
  "instance": {"id": "01JCX…", "name": "home-pc"},
  "last_run": {"finished_at": "…", "status": "partial", "trigger": "timer", "export": {…}, "import": {…}},
  "warnings": [{"folder": "…", "path": "…", "kind": "partial", "message": "…", "raised_at": "…"}]
}
```

`enabled` is false and the other fields are absent when `sync.dir` is not set.

`warnings` holds the 20 newest warnings; `warnings_total` (left out when 0) is the count of all of them.
The status views print `... and N more warnings` for the rest. A run that finishes replaces the whole
warning set; a skipped run only adds `folder_unavailable`; a failed run keeps the old warnings.

## Card detail

`GET /cards/{id}` (`apiproto.CardDetail`), the MCP tool `get_card`, the panel and the TUI card view get:

- `origin`: `{"id": "…", "name": "cloudpc", "own": false}` (FR-017).
- Text views show `Origin: cloudpc` only for a foreign card.

## `memortex status`

A new block after the sources:

```text
Exchange: on (home-pc, 01JCX4ZK…)
  last run: 2026-11-13 10:15 (timer), partial
  export: written 3, updated 1, tombstones 1
  import: imported 50, updated 2, deleted 1, unchanged 940, skipped 4, failed 1
  warning: cloudpc--…/cards/acme-b2c/01JCY….md: partial file, will retry
```

`Exchange: off (sync.dir is not set)` when the exchange is off.
