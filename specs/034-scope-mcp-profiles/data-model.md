# Data Model: Scope in MCP and Client Profiles

**Feature**: `034-scope-mcp-profiles` | **Spec**: [spec.md](spec.md) | **Research**:
[research.md](research.md)

## Config entities (not stored in the database)

### Instance mode

| Field | Values | Default | Rule |
|-------|--------|---------|------|
| `instance.mode` | `normal`, `team-only` | `normal` | Applies to the whole daemon and database (FR-018). |

### Instance default scope

| Field | Values | Default | Rule |
|-------|--------|---------|------|
| `mcp.default_scope` | `personal`, `team`, `all` | `all` | Default of the built-in profile `default` (FR-005). |

### Client profile

| Field | Values | Required | Rule |
|-------|--------|----------|------|
| name | `[a-z0-9_-]{1,40}`, not `default` | yes | The key of `[mcp.profiles.<name>]`. |
| `max_scope` | `personal`, `team`, `all` | yes | The ceiling (FR-006). |
| `default_scope` | `personal`, `team`, `all` | yes | Must be a subset of `max_scope` (R3). |

The built-in profile `default` is `max_scope = all`, `default_scope = mcp.default_scope`.

### Effective scope (per call)

```text
requested := call.scope, or profile.default_scope when the call has no scope
allowed   := set(requested) ∩ set(profile.max_scope)      # set(all) = {personal, team}
if allowed is empty        -> error "scope_outside_ceiling" (names the ceiling), no items
effective := all | personal | team, from allowed
if allowlist state != ok and team in allowed:
    reply.scope_warning := "allowlist not valid: team items are hidden"
    team-only mode: hide all items (the reply has no items)
```

The effective scope does not change when the allowlist is broken. In normal mode, items are
already `personal` in the database after a broken allowlist (feature 030), so a `team` call
returns no items and the warning. In `team-only` mode, the database keeps `team` rows (research
R7), so the read path hides them. Each reply carries `effective_scope`.

## Database changes (migration `0011_scope_mcp.sql`)

Forward-only. No change to existing tables except new rows.

### `scope_deletions` (new)

One row per source whose items the `team-only` purge deleted (FR-024).

| Column | Type | Rule |
|--------|------|------|
| `id` | INTEGER PK | |
| `source_kind` | TEXT | `repo` or `folder` |
| `source_key` | TEXT | Origin, or root path when there is no origin; redacted. |
| `reason` | TEXT | The reason of the scope change (for example `no match`). |
| `items` | INTEGER | Number of deleted items. |
| `cards` | INTEGER | Number of deleted cards. |
| `deleted_at` | TEXT | UTC RFC 3339. |

### Rows that change

- `scope_repos`, `scope_folders`: in `team-only` mode, the gate writes the scope `team` and the
  reason (the rule) at write time (R6).
- `items`, `segments`, `cards`, `entities`, `card_links`: in `team-only` mode, rows have only
  `scope = 'team'` after each transaction (R6, R7).

## Read models

### Scoped item (in every data tool reply)

Each card, related card, group member, due item and source has `scope: personal | team`.

### Scope explanation (`explain_scope` reply)

| Field | When | Meaning |
|-------|------|---------|
| `effective_scope` | always | The scope of this call. |
| `kind` | always | `repo`, `folder`, `item` or `hidden`. |
| `scope` | not hidden | `personal` or `team`. |
| `indexed` | repo, folder | `true` when the daemon knows the source. |
| `origin` | repo | Normalized `host/owner/name`, or empty. |
| `rule` | repo, folder | `pattern <p>`, `folder <n>`, `bundle repository` or `no match`. |
| `reason` | item | `strictest scope of its sources`, with `sources` inside the effective scope. |
| `checked_at` | indexed | The last recompute that read this source. |
| `message` | hidden | The fixed text `not in team scope`. |

### Source row (`list_sources` reply)

| Field | Meaning |
|-------|---------|
| `kind` | `repo` or `folder` |
| `name` | Origin, folder name, or the redacted root when there is no origin. |
| `scope` | `personal` or `team` |
| `rule` | As in the explanation. |
| `items`, `cards` | Counts of this source inside the effective scope. |
| `checked_at` | Last recompute. |

The reply also has `total` (sources inside the effective scope only) and `truncated`.

### Status scope block (local API, additions)

| Field | Meaning |
|-------|---------|
| `scope.mode` | `normal` or `team-only` |
| `scope.items` | `{personal, team}` counts of items |

Existing fields stay: `state`, `path`, `problems`, `last_ok_read_at`, `checked_at`, `cards`.

## State transitions in team-only mode

```text
collector pass
  ├─ allowlist not ok          -> defer (keep position, store nothing)
  ├─ source personal           -> skip (advance position); drop earlier rows of this item
  └─ source team               -> admit (store with scope team)
scope recompute (allowlist ok)
  └─ source team -> personal   -> purge rows, write scope_deletions, log
scope recompute (allowlist not ok)
  └─ no scope writes; reads hide all items
daemon start
  └─ any personal row          -> exit 2 with "use a new data folder"
```
