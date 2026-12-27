# Data Model: Scope Isolation

**Feature**: [spec.md](spec.md) · **Research**: [research.md](research.md)

Schema version 8, migration `internal/store/migrations/0008_scope.sql` (forward only). Every change
is also written to `docs/design/schema.sql`.

## Scope value

`scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team'))`

Strictness order: `personal` is stricter than `team`. "Strictest of the sources" means: `team` only
if every source is `team` and there is at least one source.

## Changed tables

| Table | New columns | Notes |
|---|---|---|
| `items` (sessions) | `scope`; `repo_id INTEGER REFERENCES scope_repos(id) ON DELETE SET NULL`; `touched_outside INTEGER NOT NULL DEFAULT 0 CHECK (touched_outside IN (0, 1))` | `repo_id` = repository of the session working folder, NULL when outside a repository. `touched_outside` = 1 when a touched file is outside any repository. Sticky: never goes back to 0. |
| `segments` | `scope` | Always equal to the scope of its item. |
| `cards` | `scope` | Equal to the scope of `cards.item_id`. |
| `entities` | `scope` | `team` only if every card in `card_entities` for it is `team`. |
| `card_links` | `scope` | `team` only if both cards are `team`. |

Existing rows get `personal` from the column default. `namespace` does not change.

## New tables

### `scope_repos` — repositories known to the daemon

| Column | Type | Rule |
|---|---|---|
| `id` | INTEGER PK | |
| `root_path` | TEXT NOT NULL UNIQUE | Repository root after `internal/redact`. Used to read `.git/config` again. |
| `origin` | TEXT NULL | Normalized `origin` (`host/owner/name`, lower case, no user part), after redact. NULL = no `origin` remote. |
| `scope` | TEXT, scope value | Result of the last recompute. |
| `reason` | TEXT NOT NULL | `pattern <p>`, `bundle repository`, `no match`, `no origin`, `allowlist invalid`, `no bundle`, `root missing`. |
| `first_seen_at` | TEXT NOT NULL | RFC 3339 UTC. |
| `checked_at` | TEXT NOT NULL | Last recompute that read this repository. |

### `item_repos` — repositories of the files a session touched

| Column | Type | Rule |
|---|---|---|
| `item_id` | INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE | |
| `repo_id` | INTEGER NOT NULL REFERENCES scope_repos(id) ON DELETE CASCADE | |
| PK | (`item_id`, `repo_id`) | Insert-or-ignore; grows as the session file grows. |

### `scope_changes` — history of scope changes (FR-022)

| Column | Type | Rule |
|---|---|---|
| `id` | INTEGER PK | |
| `source_kind` | TEXT NOT NULL CHECK (`source_kind` IN ('repo')) | `folder` comes with feature 031. |
| `source_key` | TEXT NOT NULL | `scope_repos.origin`, or `root_path` when origin is NULL. |
| `old_scope`, `new_scope` | TEXT, scope values | `old_scope` = `personal` for a new repository. |
| `reason` | TEXT NOT NULL | Same values as `scope_repos.reason`. |
| `changed_at` | TEXT NOT NULL | RFC 3339 UTC. |

Index: `idx_scope_changes_time ON scope_changes(changed_at DESC)`.

### `scope_state` — bundle state for `status` (one row)

| Column | Type | Rule |
|---|---|---|
| `id` | INTEGER PK CHECK (`id` = 1) | |
| `bundle_state` | TEXT NOT NULL CHECK IN ('none', 'ok', 'invalid') | `none` = no bundle path in the config. |
| `bundle_path` | TEXT NULL | After redact. |
| `bundle_id` | TEXT NULL | The `id` of `bundle.yaml` when `bundle_state` = `ok`; NULL otherwise (an invalid bundle has no trusted id). |
| `message` | TEXT NULL | First problem, `file:line:column: text`, after redact. |
| `problems_json` | TEXT NOT NULL DEFAULT '[]' | All problems (file, line, column, message), after redact. |
| `last_ok_read_at` | TEXT NULL | Last time the allowlist was read without a whole-file problem. |
| `checked_at` | TEXT NULL | Last recompute. |

Seed row: `bundle_state = 'none'`.

## Recompute (one writer transaction)

Input: the bundle `Snapshot` (R5) and, for each `scope_repos` row, the origin read now.

1. For each repository compute the target scope and reason:
   - snapshot `none` → `personal`, `no bundle`;
   - snapshot `invalid` → `personal`, `allowlist invalid`;
   - root folder missing → `personal`, `root missing`;
   - root equals the bundle repository root → `team`, `bundle repository`;
   - origin NULL → `personal`, `no origin`;
   - a pattern matches → `team`, `pattern <p>`; else `personal`, `no match`.
2. Update `scope_repos` (`origin`, `scope`, `reason`, `checked_at`). Insert a `scope_changes` row for
   each changed scope.
3. Items of the Claude Code source: `team` if `repo_id` is a `team` repository, `touched_outside = 0`,
   and no `item_repos` row points to a `personal` repository; otherwise `personal`. All other items:
   `personal`.
4. Segments and cards: copy the scope of their item (`UPDATE ... WHERE scope <> target`).
5. Entities: `team` if at least one card and every card in `card_entities` is `team`.
6. Links: `team` if both cards are `team`.
7. Write `scope_state`.

Steps 3–6 compute the target from facts, so a second run gives the same result (FR-021).

## Rules at insert time (between recomputes)

- New items, segments, cards, entities and links start `personal` (column default).
- A new card from the carder takes the current scope of its item.
- A new `card_entities` row from a `personal` card sets the entity to `personal`.
- A new link is `team` only if both cards are `team` now.

## Validation rules

- Allowlist patterns: at least `host/owner/name` (3 segments); `*` only in the last segment.
- `bundle.yaml` and `sources.yaml` must have `version: 1`; unknown keys are errors.
- `[bundle] path` relative → resolved against the config folder.
- `[bundle.folders]` keys: names from `sources.yaml`; values: absolute paths.
