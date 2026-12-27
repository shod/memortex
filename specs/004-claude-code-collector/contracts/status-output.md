# Contract: status output additions

`memortex status` (text and `--json`) gets two additions per source. Existing fields do not
change (feature 002 contract).

## JSON

```json
{
  "sources": [
    {
      "id": 1, "name": "claude-code", "kind": "claude_code", "enabled": true,
      "interval_s": 900, "last_sync_at": "2026-11-05T19:00:00Z", "last_status": "ok",
      "backfill": {"processed": 340, "total": 1200},
      "warnings": [
        {"kind": "retention", "message": "cleanupPeriodDays is missing or < 365 for root C:\\Users\\me\\.claude\\projects", "raised_at": "2026-11-05T18:59:00Z"}
      ]
    }
  ]
}
```

- `backfill` is present only while `processed < total` (research R9).
- `warnings` is always present for a source, `[]` when none.
- Warning kinds: `format`, `retention`, `root_missing`, `watch_failed`.

## Text

```text
source claude-code (claude_code): enabled, every 900s, last ok at 2026-11-05 19:00
  backfill: 340 of 1200 sessions processed
  warning retention: cleanupPeriodDays is missing or < 365 for root C:\Users\me\.claude\projects
```

Messages never hold collected text; they may hold a root path.
