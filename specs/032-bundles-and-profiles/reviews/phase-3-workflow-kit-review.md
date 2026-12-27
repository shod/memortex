# Code Review: Phase 3

**Date**: 2026-11-29
**Feature**: specs/032-bundles-and-profiles
**Scope**: git diff 032-bundles-and-profiles...HEAD (T016–T023, User Story 1)
**Files reviewed**: 17
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

User decisions, not findings:

- The arch rule `bundle: mayDependOn: [redact]` in `.go-arch-lint.yml` is approved (research R10).
- Packs, custom types count, drift and `requeued_total` are empty or 0 in phase 3 by design.
  Later phases (US2–US5) fill them.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A card type file cannot use the built-in id `error_fix`

- **Category**: Spec compliance
- **File**: `internal/bundle/catalog_load.go:286` (check), `internal/bundle/catalog_load.go:34` (pattern)
- **Problem**: `loadCardType` accepts only ids that match `^[a-z][a-z0-9-]{1,39}$`.
  FR-018 and contracts/bundle-files.md also allow a built-in type id, which then replaces only the
  description in the profile block. The built-in id `error_fix` has an underscore. A bundle that
  declares `card-types/error_fix.yaml` gets the problem `id must match [a-z][a-z0-9-]{1,39}`, and
  the file is disabled. The other built-in ids pass only because they have no underscore.
- **Recommendation**: Accept the id when it matches `typeIDPattern` or is one of `builtinTypes`.
  Add a test with an `error_fix` override.

### [WARNING] A failed store write is not retried until a bundle file changes

- **Category**: Correctness
- **File**: `internal/app/profiles.go:176` and `internal/app/profiles.go:180-183`
- **Problem**: `reload` calls `persist`, which only logs an `ApplyProfiles` error. After that,
  `reload` still saves `lastPrint`. The next cycles see the same fingerprint and return at line 167,
  so `persist` does not run again. One transient write error (for example, a busy database)
  leaves `prompt_profiles` and `profile_state` stale until somebody edits a bundle file. `status`
  then shows old or no profiles. The later re-queue and drift work (US5) reads the same rows.
- **Recommendation**: Make `persist` return an error. Keep `lastPrint = nil` when the write fails,
  so the next cycle tries again. Add a test with a store that fails once.

### [INFO] `@spec FR-017` tags on the status code point to the wrong requirement

- **Category**: Spec compliance
- **File**: `internal/apiproto/types.go:68`, `internal/apiproto/types.go:1004`,
  `internal/app/status.go:614`, `internal/store/profiles_state.go:14`, `internal/app/profiles.go:191`
- **Problem**: In spec.md, FR-017 is "a card of a custom type is stored, searched and shown like a
  built-in type". The status block is FR-023 (and FR-022 for redaction). The traceability tags
  are wrong for this code.
- **Recommendation**: Change the tags to `@spec FR-023` (and `FR-022` where the code redacts).

### [INFO] Possible duplicate ids in a profile `card_types` list

- **Category**: Correctness
- **File**: `internal/bundle/catalog_load.go:233` and `internal/bundle/catalog.go:189`
- **Problem**: Possible problem: a list such as `[note, note]` loads without a problem. The block
  then lists the type twice, and `ComposeSchema` writes a JSON schema `enum` with a repeated value.
  JSON Schema says enum values should be unique; a strict provider may reject the schema.
- **Recommendation**: Report `card type "note" is listed twice` and disable the profile, or remove
  the repeated ids at load.

### [INFO] `listYAML` hides read errors other than a missing folder

- **Category**: Correctness
- **File**: `internal/bundle/catalog_load.go:167-169`
- **Problem**: Possible problem: any `fs.ReadDir` error (for example, access denied on
  `profiles/`) gives no names and no problem. The profiles then silently stop working, and
  `status` shows no error. The contract says only a missing folder is not a problem.
- **Recommendation**: Return a problem `folder is not readable` when the error is not
  `fs.ErrNotExist`.

### [INFO] The descriptions in `builtinTypes` are not used and differ from the base prompt

- **Category**: Maintainability
- **File**: `internal/bundle/catalog.go:97-106`
- **Problem**: `profileBlock` takes built-in descriptions from `carder.SystemPrompt`
  (`internal/app/profiles.go:325-327`). The `Description` values in `builtinTypes` are never read,
  and their text differs from the base prompt. A later reader can take them as the real text.
- **Recommendation**: Remove the descriptions from `builtinTypes`, or add a comment that says the
  block uses the base prompt text.

### [INFO] Two different `.yaml` extension checks

- **Category**: Maintainability
- **File**: `internal/app/profiles.go:244` and `internal/bundle/catalog_load.go:181`
- **Problem**: The fingerprint matches the extension without case (`strings.EqualFold`). The loader
  matches `.yaml` exactly. A file `X.YAML` changes the fingerprint and causes a parse, but the
  loader ignores it. The effect is only an extra parse.
- **Recommendation**: Use the same check in both places.

## Positives

- `Match` and `ValidGlob` are small, clear and well tested: `*`, `?`, `**`, case and bad globs.
- The catalog loader reuses `readNode`, `checkKeys`, `decodeDoc` and `os.Root` from feature 030.
  Every problem carries file, line and column, and one broken file does not stop the rest.
- Instructions and type descriptions pass `internal/redact` at load, again in the block, in the
  log and in `status` (FR-022).
- The profile runner uses an atomic pointer for lock-free reads and a fingerprint check after the
  parse. This avoids a stale fingerprint when a file changes during the parse.
- With no bundle path, the daemon does not create the runner and `status` has no new lines
  (intent SC-9). Tests cover this case.
- `TestProfileKeepsSegmentScope` checks FR-014 end to end with a team and a personal folder.
- `ApplyProfiles` writes all rows and the state row in one transaction and keeps `drift` and
  `updated_at` when nothing changed.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/032-bundles-and-profiles/reviews/phase-3-workflow-kit-review.md
