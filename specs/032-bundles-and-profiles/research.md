# Research: Settings Bundles, Layers, Card Prompt Profiles and Custom Card Types

Feature: `032-bundles-and-profiles` · Date: 2026-11-28 · Spec: [spec.md](spec.md)

The Technical Context of [plan.md](plan.md) has no open `NEEDS CLARIFICATION` items. This file
records the design decisions, with the facts from the code that they rely on.

## R1. Where bundle parsing and layer resolution live

- **Decision**: Extend the leaf package `internal/bundle` with the parsing of `profiles/`,
  `card-types/`, `packs/<id>/` and the `packs` key of `bundle.yaml`, and with a pure function that
  resolves the four layers into one `Catalog`. `internal/app` loads the catalog and gives it to the
  carder through a small resolver function. `internal/carder` gets its own small `Profile` type and
  does not import `bundle`.
- **Rationale**: `bundle` already owns bundle files, `Problem{File, Line, Column, Message}` and the
  YAML helpers (`readNode`, `checkKeys`, `yamlProblem` in `internal/bundle/bundle.go`). In
  `.go-arch-lint.yml`, `carder` may depend only on `store`, `queue`, `redact`, `carder`; `app` may
  depend on all. The resolver keeps the carder testable without bundle fixtures and needs no new
  architecture edge.
- **Alternatives considered**: (a) a new package `internal/profiles` — rejected: it repeats the
  YAML and problem helpers of `bundle`; (b) let `carder` import `bundle` — possible, but it adds an
  architecture edge for one struct.

## R2. Bundle file layout

- **Decision**:
  - `bundle.yaml` gets an optional key `packs: [<id>, ...]`. The order of the list is the layer
    order among packs (a later pack is higher).
  - `profiles/rules.yaml` holds `version` and `rules: [{glob, profile}]`.
  - `profiles/<file>.yaml` holds one profile: `version`, `id`, `title`, `instructions`,
    `card_types`.
  - `card-types/<file>.yaml` holds one card type: `version` (schema version of the file), `id`,
    `description`.
  - A pack `packs/<id>/` has the same `profiles/` and `card-types/` folders. A pack has no
    `bundle.yaml` and no `sources.yaml`.
- **Rationale**: one item per file keeps the error isolation simple (FR-020): a broken file
  disables one item only. The layout matches FR-88 of the PRD.
- **Alternatives considered**: one file with all profiles — rejected: one YAML error would disable
  all profiles.
- Details: [contracts/bundle-files.md](contracts/bundle-files.md).

## R3. Glob matching for rules

- **Decision**: Write a small matcher in `internal/bundle` with `*` (inside one path segment), `?`
  and `**` (zero or more segments). Paths use `/`, and the match ignores case (Windows-first,
  constitution X). Table tests cover the matcher.
- **Rationale**: no glob library is in `go.mod` (`bmatcuk/doublestar` is not there), and
  `path.Match` has no `**`. The matcher is about 60 lines; constitution VIII prefers the standard
  library and few dependencies.
- **Alternatives considered**: `github.com/bmatcuk/doublestar/v4` (MIT, maintained) — rejected for
  one small use; `path.Match` only — rejected: rules like `notes/**/*.md` need `**`.

## R4. Which path a rule matches (clarification Q1)

- **Decision**: Rules apply only to segments of the markdown source (`sources.kind = 'markdown'`,
  feature 031). The path is the relative slash path of the file (`items.url`, the same value as
  `source_files.path`). `store.BatchContext` gets one new field, `ItemPath`; it already has
  `SourceKind`. For other kinds the resolver returns the built-in default.
- **Forward compatibility**: each rule has an optional key `source` (default `markdown`; the only
  valid value now). A rule with another value is skipped with a problem. A later source without a
  file path (email, feature 012) adds its own value and match keys (for example `from`,
  `subject`, `label`) without a change to the file format.
- **Rationale**: the relative path is the same on every machine, so one bundle gives the same
  result for each team member. A batch holds segments of one item (`store/queue.go`
  `startBatchTx`, `newBatchTx` set `ItemID: segs[0].ItemID`), so one profile per batch is enough.
- **Alternatives considered**: absolute paths, or session working folders — rejected in clarify.
  Match keys for all source kinds now — rejected: no such source exists yet.

## R5. Prompt and schema composition

- **Decision**:
  - The built-in default profile (id `default`, version 1) sends `SystemPrompt` and `CardSchema`
    byte for byte as today (SC-001, intent SC-9).
  - A bundle profile sends `SystemPrompt` + a separate block at the end. The block has a fixed
    header with the profile id and version, the redacted instructions, and the list of allowed
    card types with their descriptions.
  - The schema for a bundle profile is a copy of `CardSchema` with the `card_type` enum replaced by
    the allowed types (plus `run` when the batch mode is `run`, FR-013).
  - `PromptVersion` stays 1. The profile id and version describe the added block.
- **Rationale**: both providers already take `Request.System` and `Request.Schema`
  (`internal/carder/provider.go`); nothing in the providers changes. The drift tests
  (`prompt_test.go`: `TestSystemPromptMatchesDesign`, the schema check) keep guarding the base.
- **Alternatives considered**: a template with a slot inside the base prompt — rejected: it changes
  the base prompt and its drift test; a new `PromptVersion` — rejected: it would make every old
  card look stale.
- Details: [contracts/prompt-and-validation.md](contracts/prompt-and-validation.md).

## R6. Validation of card types

- **Decision**:
  - `carder.Validate` gets the allowed type list of the batch. Today the list is the fixed
    `cardTypes` in `internal/carder/validate.go:47`. A type that is not allowed fails validation
    and follows the existing retry rules (FR-42 of the PRD).
  - `internal/store/cards.go` `ValidCardType` accepts the built-in types (and `outcome`) as now,
    and also any id that matches the custom type id rule `^[a-z][a-z0-9-]{1,39}$`. The carder
    checks that the type is declared; the store only checks that the value is well formed.
  - The type filters of `internal/api/params.go` and `internal/mcpserver/input.go` accept a
    well-formed custom id too. The panel and TUI already show an unknown type with a default glyph
    (`panel/cardtype.go`, `tui/theme.go`); their filter lists stay built-in.
- **Rationale**: the store and the clients must not know the bundle. Imported cards
  (`brainsync/note.go` calls `ValidCardType`) from a team member with custom types must not fail.
- **Alternatives considered**: a table of declared types in the store, checked on each write —
  rejected: an old card would become invalid after a type is removed (spec edge case).

## R7. Card records, reuse and replace

- **Decision**:
  - Migration `0010_card_profiles.sql` adds `profile_id TEXT NOT NULL DEFAULT 'default'` and
    `profile_version INTEGER NOT NULL DEFAULT 1` to `cards` and to `llm_calls`. Old rows read as the
    built-in default (FR-024).
  - `FindReuse` (`store/queue.go:379`) matches the profile id and version too. With the default
    profile on both sides the result is the same as today.
  - Re-queue sets the segments back to `pending` and keeps the old cards. When the new result is
    saved (`store/cardresult.go:83` deletes by `batch_id`), the save also deletes the old cards of
    the same segments in the same transaction. So an old card stays searchable until its new card
    exists (FR-027).
- **Rationale**: one transaction keeps search consistent and does not double cards.
- **Alternatives considered**: delete old cards at re-queue time — rejected: search loses the
  cards for hours when the budget is used up.
- **Risk**: feature 031 is not finished. If 031 adds a migration after `0009_markdown.sql`, this
  migration takes the next free number at implementation time.

## R8. Change detection and re-queue (clarification Q2)

- **Decision**:
  - The store keeps one row per active profile in a new table `prompt_profiles` (id, version,
    content hash, layer, state). The name avoids a clash with `internal/store/profile.go` (the
    about-me profile).
  - On each catalog reload, `app` compares the new catalog with the rows:
    - a higher `version` → re-queue;
    - the same version with another content hash → no re-queue, `status` warning (FR-026);
    - a lower version → a bundle problem, the profile stays active with its text, no re-queue.
  - A drift pass lists the carded markdown segments with their item path and the profile id and
    version of their cards. For each one it resolves the wanted profile by the rules. It re-queues
    a segment when the wanted id differs (FR-028) or the wanted version is higher (FR-025).
    Segments of other sources always want `default` v1, so they never move (FR-029).
  - Guard: when the catalog has any problem in a profile, rule, type or pack file, the pass does
    not move segments to another profile id. It applies only version bumps of healthy profiles.
    A broken file can hide a profile id, and a mass re-queue to `default` would spend the budget
    for a typo. The move check runs again on the first reload without such problems.
  - Re-queued segments go through the normal queue, so the daily limits of FR-43 apply.
- **Rationale**: one pass covers both a version bump and a rule change. No LLM call happens during
  the pass (constitution III).
- **Alternatives considered**: re-queue by content hash — rejected in clarify.

## R9. Reload and status

- **Decision**:
  - A new loop in `app` (`profiles.go`) uses the same cadence as the scope loop
    (`scopeFirstDelay = 10s`, `scopeInterval = 2m` in `internal/app/scope.go`) and the same `Wake()`.
    A fingerprint (size, mtime, sha256) of all bundle YAML files outside `sources.yaml` skips the
    parse when nothing changed.
  - The resolved catalog lives in memory (an atomic pointer) for the carder. The daemon also
    writes a summary through the store (`prompt_profiles` rows and a problem list), so `status`
    reads it like `ScopeStatus`.
  - `apiproto` gets a `ProfilesStatus` block. The text `status` prints one line per active profile
    and one line per problem in the format `file:line:col: msg` (feature 030).
- **Rationale**: 2 minutes is well under the 5-minute target (SC-006). The scope loop and its
  fail-closed rules stay as they are.
- **Alternatives considered**: fsnotify on the bundle — rejected: the poll exists, and the bundle
  may live on a network share.

## R10. Redaction and the local config layer

- **Decision**:
  - Profile instructions and type descriptions pass `internal/redact` once at load time. The
    redacted text goes to the LLM, the log and `status` (FR-022, constitution II).
  - The local config keeps only `[bundle] path` and `[bundle.folders]`. go-toml already runs with
    `DisallowUnknownFields()` (`internal/config/config.go:367`), so a profile or a type in
    `config.toml` is an error with its position (FR-005). A test fixes this behavior.
- **Rationale**: no new code path for the local config layer; the existing strict decoder gives the
  error with a line and a column.

## R11. Reserved ids and conflicts

- **Decision**:
  - The profile id `default` is reserved. A bundle or pack profile with this id is a problem and is
    disabled, because the default profile also serves sessions and notes (FR-010).
  - A custom type with a built-in id is allowed. It replaces the description in the profile block;
    the base prompt keeps its text.
  - Two packs with the same id of an item: the pack listed later in `bundle.yaml` wins.
  - A profile that lists an undeclared type is disabled with a problem that names the type
    (FR-021). A profile with no allowed types is disabled.
  - Rules are checked from the highest layer to the lowest; inside one file, in file order. The
    first match wins. A rule with a missing or disabled profile is skipped with a warning; the
    search continues with the next rule. If no rule matches, the segment gets `default`.
- **Rationale**: explicit, testable rules with no hidden merge of fields.

## R12. Documentation and fixtures

- **Decision**: Add one short example (one pack, one profile, one custom type, one rule) to a new
  page `docs/design/settings-bundle.md`, and a section in `docs/design/card-prompt.md` about the
  profile block. Tests use fixtures in `internal/bundle/testdata/` (a valid bundle with a pack, and
  one fixture per error type) and carder fixtures for answers with allowed and not allowed types.
- **Rationale**: FR-007 (no industry packs in the core) and the spec input.
