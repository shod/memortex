# Data Model: Settings Bundles, Layers, Card Prompt Profiles and Custom Card Types

Feature: `032-bundles-and-profiles` · Spec: [spec.md](spec.md) · Research: [research.md](research.md)

## In-memory entities (`internal/bundle`)

### Layer

| Value | Meaning | Order |
|-------|---------|-------|
| `builtin` | Shipped with memortex: the built-in card types and the profile `default` | 1 (lowest) |
| `pack:<id>` | A folder `packs/<id>/` that `bundle.yaml` enables | 2…; a later pack in the list is higher |
| `bundle` | The bundle folder itself | after all packs |
| `local` | `config.toml`: paths and keys only; it declares no profile, type or rule | highest, but empty for this feature |

### CardType

| Field | Type | Rules |
|-------|------|-------|
| `ID` | string | Built-in ids as in `card.schema.json`; a custom id matches `^[a-z][a-z0-9-]{1,39}$` |
| `Description` | string | Required for a custom type, 1…300 characters, redacted |
| `Layer` | Layer | The layer that gave the winning declaration |
| `File`, `Line` | string, int | Position of the declaration, for problems |

### Profile

| Field | Type | Rules |
|-------|------|-------|
| `ID` | string | `^[a-z0-9][a-z0-9-]{0,62}$` (the bundle id rule); `default` is reserved for `builtin` |
| `Version` | int | ≥ 1; the file key is `profile_version` (the key `version` is the file format version) |
| `Title` | string | Optional, ≤ 90 characters |
| `Instructions` | string | Required, 1…4000 characters, redacted |
| `CardTypes` | []string | ≥ 1 entry; each entry is a type that some layer declares |
| `ContentHash` | string | sha256 of the canonical content (instructions + sorted types + title) |
| `Layer` | Layer | The layer that gave the winning profile |
| `State` | `active` \| `disabled` | `disabled` when the file or a check failed |

### Rule

| Field | Type | Rules |
|-------|------|-------|
| `Source` | string | Source kind; optional in the file, default `markdown`; the only valid value now |
| `Glob` | string | Slash path glob with `*`, `?`, `**`; relative; case-insensitive match |
| `Profile` | string | A profile id |
| `Layer`, `File`, `Line` | | For the order and for problems |

### Catalog (the resolved result)

- `Types map[string]CardType` — built-in types plus the winning custom declarations.
- `Profiles map[string]Profile` — the winning profiles, active and disabled.
- `Rules []Rule` — ordered: highest layer first, file order inside a layer.
- `Problems []Problem` — `{File, Line, Column, Message}`; `File` is the path relative to the
  bundle root (for example `packs/base/profiles/notes.yaml`).
- `Packs []string` — the enabled packs in layer order.

Function: `(*Catalog).Resolve(path string) (Profile, bool)` returns the profile of the first rule
match with an active profile and `true`, or the built-in `default` and `false`.

### Resolution steps

1. Start with the `builtin` layer.
2. Add each enabled pack in the order of `bundle.yaml`, then the bundle itself.
3. For each id, the item of the highest layer replaces the lower item as a whole.
4. Check each winning profile: all its `CardTypes` are declared, the list is not empty, the id is
   not `default`. A failed check sets `State = disabled` and adds a problem.
5. Keep the rules of all layers; skip a rule whose profile is missing or disabled, with a problem.

## Carder view (`internal/carder`)

`carder.Profile` — what the carder needs for one batch:

| Field | Type | Notes |
|-------|------|-------|
| `ID`, `Version` | string, int | Written to the cards and the `llm_calls` rows |
| `Block` | string | The extra system prompt block; empty for `default` |
| `Types` | []string | Allowed card types; `run` is added for run mode |

`carder.ProfileFunc func(store.BatchContext) Profile` — set by `app`. When it is not set, the
carder uses `default` (tests and an instance without a bundle).

## Database (`internal/store`, migration `0010_card_profiles.sql`)

> The number is the next free one at implementation time (see research R7).

### `cards` (new columns)

| Column | Type | Default | Notes |
|--------|------|---------|-------|
| `profile_id` | TEXT NOT NULL | `'default'` | Next to `prompt_version` (FR-024) |
| `profile_version` | INTEGER NOT NULL | `1` | |

### `llm_calls` (new columns)

| Column | Type | Default | Notes |
|--------|------|---------|-------|
| `profile_id` | TEXT NOT NULL | `'default'` | Used by `FindReuse` |
| `profile_version` | INTEGER NOT NULL | `1` | |

### `prompt_profiles` (new table)

| Column | Type | Notes |
|--------|------|-------|
| `id` | TEXT PRIMARY KEY | Profile id |
| `version` | INTEGER NOT NULL | Last seen version |
| `content_hash` | TEXT NOT NULL | Last seen content hash |
| `layer` | TEXT NOT NULL | `builtin`, `pack:<id>`, `bundle` |
| `state` | TEXT NOT NULL | `active` \| `disabled` |
| `drift` | INTEGER NOT NULL DEFAULT 0 | 1 when the content changed without a higher version |
| `updated_at` | TEXT NOT NULL | RFC 3339 |

### Profile state row

The problem list and the time of the last load are kept in one state row, with the same pattern as
the scope state (`store.ScopeStatus`): `problems_json`, `checked_at`, `bundle_state`, and
`requeued_total INTEGER NOT NULL DEFAULT 0` (the number of segments that the drift pass re-queued;
shown in `status`).

### Indexes

- `cards(profile_id, profile_version)` for the drift pass.

## State changes

### Segment (existing states)

`carded` → `pending` when the drift pass re-queues it (research R8). Then the normal flow:
`pending` → `processing` → `carded` | `skipped` | `failed`. The old cards stay until the new result
is saved; the save deletes them in the same transaction.

### Profile row (`prompt_profiles`)

| Event | Change |
|-------|--------|
| New id in the catalog | insert, `drift = 0` |
| Higher version | update version and hash, `drift = 0`, re-queue its segments |
| Same version, other hash | update hash, `drift = 1`, no re-queue |
| Lower version | keep the row, add a problem, no re-queue |
| Id gone from the catalog | delete the row; its cards keep their profile id; the drift pass re-queues them to the profile the rules now give, but only on a reload with no bundle problems (research R8 guard) |
| Check failed | `state = disabled`; new segments that match it get the next rule or `default`; old cards are not moved while the problem exists |

## Validation summary

| Check | Where | Result |
|-------|-------|--------|
| Broken YAML, unknown key, bad id, missing field | `bundle` load | problem with file, line, column; item disabled |
| Missing pack in `bundle.yaml` | `bundle` load | problem; other layers load |
| Rule `source` other than `markdown` | `bundle` load | problem; rule skipped |
| Profile lists an undeclared type | `bundle` resolve | profile disabled; problem names the type |
| Reserved id `default` outside `builtin` | `bundle` resolve | profile disabled |
| Model returns a type outside the allowed list | `carder.Validate` | invalid answer; retry rules of FR-42 |
| Custom type value in a card write or a filter | `store.ValidCardType`, API, MCP | accepted when well formed |
| Profile or type keys in `config.toml` | `config` decode | error with line and column |
