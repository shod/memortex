# Contract: Bundle files and config keys

## Local config (`config.toml`)

```toml
[bundle]
# Path of the settings bundle folder. Empty: no bundle, every item is personal.
# A relative path is resolved against the folder of this file.
# path = 'C:\Work\acme-kb\memortex-bundle'

[bundle.folders]
# Logical folder names from sources.yaml mapped to local paths.
# team-notes = 'C:\Work\acme-notes'
```

- Both tables are optional. Without `[bundle]`, behavior is the same as before (SC-9).
- Errors use the existing format `config error: <file>:<line>:<column>: <text>`.
- A change of `[bundle]` needs a daemon restart, like other config keys. The bundle files themselves
  are read again on each recompute.

## `bundle.yaml`

```yaml
version: 1
id: acme-team          # required: [a-z0-9][a-z0-9-]{0,62}
name: Acme team        # optional, free text
```

Other keys (`packs`, layers) belong to feature 032. In this feature an unknown key is an error.

## `sources.yaml`

```yaml
version: 1
repos:
  - github.com/acme/kb          # one repository
  - github.com/acme/team-*      # all repositories of acme whose name starts with team-
  - gitlab.com/acme/sub/notes   # nested groups: the whole path must match
folders:
  - team-notes                  # mapped in [bundle.folders] of the local config
```

| Rule | Result |
|---|---|
| Pattern with fewer than 3 segments (`github.com/*`, `github.com/acme`) | rejected, warning, other patterns stay |
| `*` outside the last segment (`*/acme/kb`, `github.com/*/kb`) | rejected, warning, other patterns stay |
| Folder name without a mapping | skipped, warning |
| Missing file, bad YAML, unknown key, `version` not 1 | whole allowlist invalid, every item personal |
| Both `repos` and `folders` empty | valid; only the bundle repository is team |

Matching is case-insensitive on the normalized origin: `https://user@GitHub.com/Acme/KB.git`,
`git@github.com:acme/kb.git` and `ssh://git@github.com:22/acme/kb` all match `github.com/acme/kb`.

## Problem format

Every problem has `file`, `line`, `column`, `message`, and prints as
`bundle error: <file>:<line>:<column>: <message>` in the log and in `status`. Text passes
`internal/redact` first.
