# Code Review: Phase 5

**Date**: 2026-11-29
**Feature**: specs/032-bundles-and-profiles
**Scope**: git diff 032-bundles-and-profiles...HEAD (T032–T039, 7 commits)
**Files reviewed**: 11
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A malformed `packs` value makes the whole 030 bundle invalid

- **Category**: Spec compliance
- **File**: `internal/bundle/bundle.go:150` (with `internal/bundle/bundle.go:65` and `internal/bundle/bundle.go:177`)
- **Problem**: `loadBundle` decodes `bundle.yaml` into `bundleDoc`, which now has `Packs []string`.
  A wrong shape of the new key (for example `packs: base`, `packs: {base: 1}` or a nested list
  `packs: [[base]]`) is a decode error. `Load` then returns `StateInvalid`, and `invalid()` clears
  the bundle id, the allowlist patterns and the folders. T032 says that the 030 snapshot state and
  allowlist must not change "because of the new key or a pack problem". The contract
  (`contracts/bundle-files.md:37-38`) treats pack problems as entry problems; the other packs (and
  the 030 data) still load. A one-word typo in `packs` turns off the whole shared bundle. Also,
  `readPacks` returns `nil, nil` on the same decode error (line 177-178), so the catalog reports no
  pack problem of its own.
- **Recommendation**: Do not decode `packs` in `loadBundle`. For example, give the field the tag
  `yaml:"-"` (or decode into a struct without `Packs`) and read the pack entries from the YAML node
  in `readPacks` only. In `readPacks`, report a problem at the value position when `packs` is not a
  sequence of scalars (for example `packs must be a list of pack ids`). Add a test next to
  `TestLoadIgnoresPackProblems` with `packs: base` and `packs: [[base]]`: `Load` stays `ok` and the
  catalog has one `bundle.yaml` problem.

### [INFO] Migration 0010 edited in place: acceptable, but local databases at version 10 break `status`

- **Category**: Correctness
- **File**: `internal/store/migrations/0010_card_profiles.sql:29-30`
- **Problem**: T039 added `packs_json` and `custom_types` to `profile_state` inside the existing
  migration 0010. The migration runner (`internal/store/migrate.go:77-137`) tracks only
  `PRAGMA user_version`, so a database that already applied the old 0010 never gets the new
  columns. On such a database `ProfileState` and `ApplyProfiles` fail with "no such column", and
  `profilesStatus` returns the error, so the whole `status` call fails when a bundle is set
  (`internal/app/status.go:799-802`). 0010 is not on `main` and is in no tag, so no released
  database has it. The in-place edit is acceptable and keeps one clean migration for the feature.
  The risk is only for development databases and installed binaries built from this branch in
  phases 2–4.
- **Recommendation**: Keep the in-place edit. Before you run a daemon from this branch on a real
  data folder that already ran a phase 2–4 build, recreate the database or set it back to
  `user_version = 9`. Do not edit 0010 again after the feature merges to `main`.

### [INFO] `bundle.yaml` is read and parsed twice per catalog load

- **Category**: Maintainability
- **File**: `internal/bundle/catalog.go:143` (`internal/bundle/bundle.go:171`)
- **Problem**: `readPacks` reads and decodes `bundle.yaml` again, separately from `Load`. The two
  reads can see different file content if the file changes between them (possible), so the
  snapshot and the catalog can disagree for one reload cycle. The next reload fixes it.
- **Recommendation**: Optional. Keep as is, or return the parsed node from one read when the
  loaders are merged later.

### [INFO] Drift comment in the schema and in `ProfileRow` disagree

- **Category**: Maintainability
- **File**: `internal/store/profiles_state.go:21`
- **Problem**: The migration and `docs/design/schema.sql` now say `drift` is "1 when the content
  changed without a higher version". The `ProfileRow.Drift` comment still says "Drift counts the
  cards that use an older version of the profile". One of the two is wrong.
- **Recommendation**: Make the Go comment match the schema comment (or the reverse), based on what
  the drift check (Phase 7) writes.

### [INFO] No test for a wrongly shaped `packs` value

- **Category**: Test quality
- **File**: `internal/bundle/bundle_test.go:229`
- **Problem**: `TestLoadIgnoresPackProblems` covers a repeated id, a bad id and a missing folder,
  but not a `packs` value that is not a list of strings. That case is the one in the WARNING above.
- **Recommendation**: Add the test case from the WARNING recommendation.

### [INFO] Phase 5 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/032-bundles-and-profiles/tasks.md:137-147`
- **Problem**: T032–T039 still show `- [ ]` although all have commits on the phase branch. T038
  needed no code change (the strict TOML decoder already rejects the keys; T034 covers it), which
  matches the task text.
- **Recommendation**: Tick the tasks when the phase merges (phase-runner step), and note for T038
  that it is the test only.

## Positives

- The layer order matches data-model.md "Resolution steps": builtin, packs in `bundle.yaml` order,
  then the bundle; a later item replaces the earlier one as a whole.
- Rule order (bundle first, then packs from the last to the first) is explicit and has its own test.
- Pack folder checks use `os.OpenRoot`, so a pack path cannot leave the bundle root; the id pattern
  blocks `..` and separators.
- Pack problems are entry problems with line and column; the other packs and the bundle layer
  still load.
- Pack ids pass the redactor in `status`; `Packs` is cloned before the store write; `packs_json`
  never stores `null`.
- `custom_types` counts every non-built-in type, and `loadCardType` already rejects built-in ids,
  so the count cannot include an overridden built-in type.
- The status tests go through the real runner and store, the same path as production.
- T034 covers all three forbidden config keys, also after `[bundle]` and `[bundle.folders]`, with
  the line position.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/032-bundles-and-profiles/reviews/phase-5-workflow-kit-review.md
