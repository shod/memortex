# Code Review: Phase 4

**Date**: 2026-11-29
**Feature**: specs/032-bundles-and-profiles
**Scope**: git diff 032-bundles-and-profiles...HEAD (T024–T031, User Story 2)
**Files reviewed**: 17
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

User decisions, not findings:

- Older tests used type ids like `bogus`, `nope` and `type-from-a-newer-version` as invalid
  values. With the custom id rule (FR-017, FR-018) these ids are valid. The tests now use ids that
  stay invalid (upper case, `_`, spaces or `!`). This is intended.
- Packs, drift and `requeued_total` are filled by later phases (US3–US5).

Targeted tests pass: `go test ./internal/bundle/ ./internal/store/ ./internal/api/
./internal/mcpserver/ ./internal/panel/ ./internal/tui/ ./internal/brainsync/`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Store and brainsync import accept a type that no layer declares

- **Category**: Spec compliance
- **File**: `internal/store/cards.go:104`, `internal/brainsync/note.go:142`
- **Problem**: possible gap with FR-016 ("a card with a type that no layer declares MUST fail
  validation"). `ValidCardType` accepts every id that matches the pattern. The carder enforces the
  declared list through the profile enum, but a brainsync import or a direct `CreateCard` call
  saves a card of any well-formed type, for example `outage`. T025 and T029 ask for this
  permissive rule, so this is a planned design choice, not a bug.
- **Recommendation**: keep it, but write in `data-model.md` or `research.md` that FR-016 is
  enforced at card generation only, and that the store accepts any well-formed id (imports from
  other instances can have types this instance does not declare).

### [INFO] A card-types file can declare the special type `outcome`

- **Category**: Spec compliance
- **File**: `internal/bundle/catalog_load.go:310`
- **Problem**: possible issue. `outcome` is not in `builtinTypes`, but it matches the custom id
  pattern. A bundle can declare `card-types/outcome.yaml` and a profile can allow it. The LLM can
  then produce `outcome` cards, which are meant only for agent outcomes (`internal/outcome`).
- **Recommendation**: decide if `outcome` is a reserved id. If yes, reject it in `loadCardType`
  with a problem at the `id` key, and add a test case.

### [INFO] The custom type id pattern exists in two packages

- **Category**: Maintainability
- **File**: `internal/store/cards.go:94`, `internal/bundle/catalog_load.go:34`
- **Problem**: `customTypeID` and `typeIDPattern` are the same regexp. If one changes, the bundle
  can declare a type that the store rejects (or the opposite). The arch rules (`bundle` may not
  depend on `store`) explain the copy.
- **Recommendation**: add a comment on each that points to the other, or add a test that checks
  that both patterns agree on a list of sample ids.

### [INFO] Panel and TUI show a custom type in different ways

- **Category**: Maintainability
- **File**: `internal/panel/cardtype.go:45`, `internal/tui/theme_test.go:252`
- **Problem**: the panel shows a custom type with the note glyph. The TUI shows no glyph and the
  default color. T031 asks for "the default glyph" in both clients. Both behaviors are tested, so
  the difference is visible but not a defect.
- **Recommendation**: optional. Pick one rule for custom types and use it in both clients.

## Positives

- Problems for an undeclared type now point at the list entry (line and column), with a test for
  block lists (FR-019, FR-021).
- A card-types file with a built-in id (also `error_fix`) is accepted and replaces only the
  description; this fixes the phase 3 warning, with a test for every built-in id.
- One function (`store.ValidCardType`) now drives the store, the REST filter, the MCP filter and
  brainsync import, so the rule cannot drift between them.
- The MCP error text and the jsonschema tag explain the custom id rule to agents.
- Tests cover the bounds (2 and 40 characters, 41, digit or dash first, `_`, upper case) and the
  redaction of descriptions (FR-022).
- The app tests check the whole flow: the profile block lists the custom type with its
  description, a valid answer saves an `incident` card, and an undeclared type follows the retry
  rule.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/032-bundles-and-profiles/reviews/phase-4-workflow-kit-review.md
