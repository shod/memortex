# Contract: Status Output for Profiles

## `apiproto.ProfilesStatus` (new block in the status response)

```json
{
  "profiles": {
    "packs": ["base", "meetings"],
    "custom_types": 2,
    "items": [
      {"id": "default", "version": 1, "layer": "builtin", "state": "active", "drift": false},
      {"id": "meeting-notes", "version": 3, "layer": "bundle", "state": "active", "drift": true},
      {"id": "runbook", "version": 1, "layer": "pack:base", "state": "disabled", "drift": false}
    ],
    "problems": [
      {"file": "packs/base/profiles/runbook.yaml", "line": 7, "column": 3,
       "message": "card type \"outage\" is not declared"}
    ],
    "requeued_total": 42,
    "checked_at": "2026-11-28T10:15:00Z"
  }
}
```

- The block is present only when a bundle path is set. With no bundle, `status` has no new lines
  (intent SC-9).
- All text in the block is redacted.

## Text `status` (CLI)

```text
profiles: 3 (2 active, 1 disabled) · packs: base, meetings · custom types: 2
  default        v1  builtin
  meeting-notes  v3  bundle     ! content changed, profile_version is the same
  runbook        v1  pack:base  disabled
! profile error: packs/base/profiles/runbook.yaml:7:3: card type "outage" is not declared
```

- One line per profile, sorted by id.
- The `!` lines use the same format as the bundle errors of feature 030.
