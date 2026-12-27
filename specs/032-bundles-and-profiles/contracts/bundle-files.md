# Contract: Bundle Files for Profiles, Rules, Card Types and Packs

Feature 032 adds these files to the settings bundle of feature 030. Feature 030 still owns
`sources.yaml` and the allowlist. All files are YAML. Unknown keys are errors on every level.

## Layout

```text
<bundle>/
├── bundle.yaml              # feature 030 + new key `packs`
├── sources.yaml             # feature 030, unchanged
├── profiles/
│   ├── rules.yaml           # path glob → profile
│   └── <name>.yaml          # one profile per file
├── card-types/
│   └── <name>.yaml          # one card type per file
└── packs/
    └── <pack-id>/
        ├── profiles/        # same format as above (rules.yaml optional)
        └── card-types/
```

Only files with the extension `.yaml` count. Other files are ignored. Nested folders inside
`profiles/` and `card-types/` are ignored with a warning.

## `bundle.yaml` (new key)

```yaml
version: 1
id: acme-team
name: ACME team
packs:            # optional; order = layer order, a later pack is higher
  - base
  - meetings
```

- Each entry is a pack id (`^[a-z0-9][a-z0-9-]{0,62}$`) with a folder `packs/<id>/`.
- A missing folder or a repeated id: a problem at the entry position; the other packs load.

## `profiles/<name>.yaml`

```yaml
version: 1                # file format version, must be 1
id: meeting-notes
profile_version: 3        # the profile version that cards record (FR-024, FR-026)
title: Meeting notes
instructions: |
  The record is a meeting note. Make one card per decision. Put the owner of each
  action item into an atom of type todo.
card_types: [decision, task, incident]
```

| Key | Required | Rules |
|-----|----------|-------|
| `version` | yes | `1` |
| `id` | yes | Profile id; `default` is reserved |
| `profile_version` | yes | Integer ≥ 1. Only a higher value re-queues old cards |
| `title` | no | ≤ 90 characters |
| `instructions` | yes | 1…4000 characters |
| `card_types` | yes | 1…20 ids; each one is declared on some layer |

## `profiles/rules.yaml`

```yaml
version: 1
rules:
  - source: markdown            # optional; the default is markdown
    glob: "notes/meetings/**/*.md"
    profile: meeting-notes
  - glob: "runbooks/*.md"
    profile: runbook
```

- `source` is optional. The only valid value is `markdown`, which is also the default. A later
  feature adds other values (for example `email`) with their own match keys, so the format of
  this file does not change.
- `glob` is a relative slash path. `*` matches inside one segment, `?` matches one character,
  `**` matches zero or more segments. The match ignores case.
- The path is the file path relative to its markdown source folder (feature 031).
- Order: rules of the highest layer first; inside one file, top to bottom. The first rule with an
  active profile wins.
- A rule with an unknown or disabled profile is skipped and gives a problem.

## `card-types/<name>.yaml`

```yaml
version: 1
id: incident
description: A production incident with its cause, impact and fix.
```

| Key | Required | Rules |
|-----|----------|-------|
| `version` | yes | `1` |
| `id` | yes | `^[a-z][a-z0-9-]{1,39}$`, or a built-in id (then it replaces only the description in the profile block) |
| `description` | yes | 1…300 characters |

## Problems

Each problem has the form `<file>:<line>:<column>: <message>`, the same as feature 030 and
`config.toml`. `<file>` is relative to the bundle root, for example
`packs/base/profiles/notes.yaml`.

| Case | Message (example) | Effect |
|------|-------------------|--------|
| Broken YAML | `yaml: did not find expected key` | the file is disabled |
| Unknown key | `unknown key "instruction"` | the file is disabled |
| Bad or reserved id | `profile id "default" is reserved` | the profile is disabled |
| Undeclared type | `card type "outage" is not declared` | the profile is disabled |
| Empty type list | `card_types must not be empty` | the profile is disabled |
| Missing pack | `pack "meetings" not found` | the pack is skipped |
| Rule to a missing profile | `rule profile "x" is not active` | the rule is skipped |
| Unknown rule source | `rule source "email" is not supported` | the rule is skipped |
| Lower profile version | `profile_version went down from 3 to 2` | the profile stays active; no re-queue |

A problem in these files never changes the scope state of feature 030.

## `config.toml` (local layer)

No new keys. `[bundle] path` and `[bundle.folders]` stay as in feature 030. A key such as
`[bundle.profiles]` is an unknown key and gives `config error: <path>:<line>:<column>: ...`.
