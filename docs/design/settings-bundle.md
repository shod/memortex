# Settings bundle: packs, profiles, rules and card types

The settings bundle is a folder of YAML files. Feature 030 added `bundle.yaml` and `sources.yaml`
(scope isolation). Feature 032 adds packs, profiles, rules and custom card types. A team can then
shape the cards of its own sources without a change in the code.

Specs: [030](../../specs/030-scope-isolation/spec.md), [032](../../specs/032-bundles-and-profiles/spec.md).
Exact file rules: [bundle-files.md](../../specs/032-bundles-and-profiles/contracts/bundle-files.md).
The prompt text that a profile adds: [card-prompt.md](card-prompt.md#profile-block).

memortex ships no industry pack. A pack is only a folder that a team writes (FR-007).

## 1. Layout

```text
<bundle>/
├── bundle.yaml              # id, name and the list of enabled packs
├── sources.yaml             # feature 030: allowlist of repositories and folders
├── profiles/
│   ├── rules.yaml           # path glob → profile
│   └── <name>.yaml          # one profile per file
├── card-types/
│   └── <name>.yaml          # one card type per file
└── packs/
    └── <pack-id>/
        ├── profiles/        # same format as above (rules.yaml is optional)
        └── card-types/
```

- Only files with the extension `.yaml` count. Other files are ignored.
- A folder inside `profiles/` or `card-types/` is ignored, with a warning.
- A module can register a folder of the bundle. The core never reads it. `memortex bundle check`
  lists a top-level folder that no module of the build reads as `skipped`.
- All files are YAML with `version: 1`. An unknown key is an error on every level.
- A pack is used only when `bundle.yaml` lists it in `packs`. An unlisted folder is ignored.

## 2. Layer order

A layer is one source of profiles, card types and rules. A higher layer wins.

| Order | Layer | Source |
|-------|-------|--------|
| 1 (lowest) | `builtin` | Shipped with memortex: the 8 built-in card types and the profile `default` |
| 2… | `pack:<id>` | `packs/<id>/`. A later pack in the `packs` list is higher |
| after all packs | `bundle` | The bundle folder itself |
| highest | `local` | `config.toml`. It holds paths and keys only, so it is empty for this feature |

Resolution:

1. Start with the `builtin` layer.
2. Add each enabled pack in the order of `bundle.yaml`, then the bundle itself.
3. For each id, the item of the highest layer replaces the lower item as a whole. There is no merge
   of single keys.
4. Check each winning profile. All its `card_types` must be declared, the list must not be empty,
   and the id must not be `default`. A failed check disables the profile and gives a problem.
5. Keep the rules of all layers. Skip a rule whose profile is missing or disabled, with a problem.

A rule is chosen in this order: the highest layer first, then top to bottom inside one file. The
first rule whose glob matches and whose profile is active wins. A path with no match uses the
profile `default`. Every source that is not markdown uses `default` too.

## 3. Files

### `bundle.yaml`

| Key | Required | Rules |
|-----|----------|-------|
| `version` | yes | `1` |
| `id` | yes | The bundle id |
| `name` | no | A display name |
| `packs` | no | A list of pack ids. The list order is the layer order |

A pack id matches `^[a-z0-9][a-z0-9-]{0,62}$` and has a folder `packs/<id>/`. A missing folder or a
repeated id gives a problem at that entry. The other packs still load.

### `profiles/<name>.yaml`

| Key | Required | Rules |
|-----|----------|-------|
| `version` | yes | The file format version, always `1` |
| `id` | yes | The profile id. `default` is reserved |
| `profile_version` | yes | An integer 1 or higher. Cards record it |
| `title` | no | Up to 90 characters |
| `instructions` | yes | 1 to 4000 characters |
| `card_types` | yes | 1 to 20 ids. A layer must declare each id |

`profile_version` is not the file `version`. Only a higher `profile_version` re-queues the old
cards of the profile. A changed text with the same version only sets a drift flag.

### `profiles/rules.yaml`

| Key | Required | Rules |
|-----|----------|-------|
| `version` | yes | `1` |
| `rules` | yes | A list of rules |
| `rules[].glob` | yes | A relative slash path pattern |
| `rules[].profile` | yes | A profile id |
| `rules[].source` | no | The source kind. Only `markdown` is valid, and it is the default |

- `*` matches inside one path segment. `?` matches one character. `**` matches zero or more segments.
- The match ignores case.
- The path is the file path relative to its markdown source folder.

### `card-types/<name>.yaml`

| Key | Required | Rules |
|-----|----------|-------|
| `version` | yes | `1` |
| `id` | yes | `^[a-z][a-z0-9-]{1,39}$`, or a built-in id |
| `description` | yes | 1 to 300 characters |

A file with a built-in id replaces only the description of that type in the profile block.

## 4. Example

One pack, one profile, one custom type and one rule.

```text
team-bundle/
├── bundle.yaml
├── sources.yaml
├── profiles/
│   └── rules.yaml
└── packs/
    └── base/
        ├── card-types/
        │   └── incident.yaml
        └── profiles/
            └── meeting-notes.yaml
```

`bundle.yaml`:

```yaml
version: 1
id: team-bundle
packs:
  - base
```

`packs/base/card-types/incident.yaml`:

```yaml
version: 1
id: incident
description: A production incident with its cause, impact and fix.
```

`packs/base/profiles/meeting-notes.yaml`:

```yaml
version: 1
id: meeting-notes
profile_version: 1
title: Meeting notes
instructions: |
  The record is a meeting note. Make one card per decision. Put the owner of each
  action item into an atom of type todo.
card_types: [decision, task, incident]
```

`profiles/rules.yaml`:

```yaml
version: 1
rules:
  - glob: "notes/meetings/**/*.md"
    profile: meeting-notes
```

A markdown file `notes/meetings/2026/standup.md` matches the rule. Its cards come from the profile
`meeting-notes`, and their `card_type` is one of `decision`, `task` or `incident`. Any other file
uses the profile `default`.

## 5. Problems

Each problem has the form `<file>:<line>:<column>: <message>`. The file is relative to the bundle
root, for example `packs/base/profiles/meeting-notes.yaml`. A problem disables only the broken
item. The rest of the bundle still loads. A problem in these files never changes the scope state
of feature 030.

| Case | Effect |
|------|--------|
| Broken YAML or an unknown key | The file is disabled |
| A reserved or bad id | The profile is disabled |
| A profile lists a type that no layer declares | The profile is disabled |
| `card_types` is empty | The profile is disabled |
| A pack in `bundle.yaml` has no folder | The pack is skipped |
| A rule points to a missing or disabled profile | The rule is skipped |
| A rule has a `source` other than `markdown` | The rule is skipped |
| `profile_version` went down | The profile stays active. No re-queue |

`config.toml` has no keys for profiles, types or rules. Such a key is a config error with a line
and a column.
