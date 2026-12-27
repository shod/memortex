# Contract: `log_dir` in `GET /status` (change to the 007 local API)

Research: R6. Spec: FR-024.

## Change

`apiproto.Status` gets one optional field:

| Field | JSON | Type | Rule |
|-------|------|------|------|
| LogDir | `log_dir` | string, `omitempty` | absolute path of the daemon log folder: `filepath.Dir(config.LogPath(dataDir))` |

## Rules

- The field is additive. Clients that do not know it ignore it (007 FR-041 / constitution IX).
- The value is a folder path only. It has no secret, no user text.
- `memortex status --json` is not changed by this feature.

## Example

```json
{"state":"running","version":"v0.8.0","started_at":"2026-11-08T09:00:00Z","pid":4242,
 "cards_total":1312,"queue":{"pending":3,"processing":1,"failed":0},
 "carder":{"state":"idle","today_cards":12,"today_usd":0.07},"paused":false,
 "api":{"state":"on","addr":"127.0.0.1:47321"},"warnings":[],
 "log_dir":"C:\\Users\\me\\AppData\\Local\\memortex\\logs"}
```
