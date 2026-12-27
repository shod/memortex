# Code Review: Phase 5

**Date**: 2026-11-07
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (T023 `60ccdf2`, T024 `3eb2a3d` — the `get_card` MCP tool)
**Files reviewed**: 6
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` list)
**Rules not loaded**: none

Files: `internal/mcpserver/format.go`, `internal/mcpserver/getcard_test.go`,
`internal/mcpserver/helpers_test.go`, `internal/mcpserver/server.go`,
`internal/mcpserver/testdata/get_card.golden`, `internal/mcpserver/tools.go`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `get_card` does not limit the card and its related cards to the `personal` namespace

- **Category**: Spec compliance
- **File**: `internal/mcpserver/tools.go:172`
- **Problem**: FR-008 says every tool works only on the `personal` namespace. `getCardTool` calls `CardDetail` and maps the result without a check of `d.Card.Namespace`. The related-cards query in `internal/store/mcpread.go:198-208` also has no namespace filter. A card of another namespace (by id) or a related card of another namespace comes back in full. The phase 2 review (INFO "`get_card` store queries do not filter by namespace") recommended this check in T024; T024 did not add it. Today only `personal` exists (OOS-3), so there is no effect on current data.
- **Recommendation**: In `getCardTool`, return `card not found: <id>` when `d.Card.Namespace != defaultNamespace`, and drop related cards of other namespaces (or add an `ns` argument to `CardDetail`). Add a test with a card in a second namespace.

### [INFO] The `Related` section prints the summary line of each related card; the contract example shows only the header line

- **Category**: Spec compliance
- **File**: `internal/mcpserver/format.go:120`
- **Problem**: `formatCardText` uses `formatShortCard`, which writes a header line and an indented summary line. The `get_card` text example in `contracts/mcp-tools.md` shows one line per related card (`#17 note · memortex · 2026-10-30 · FTS5 tokenizer for Russian`). The golden file `internal/mcpserver/testdata/get_card.golden:11` pins the two-line form. Possible deviation; the summary line can also be read as "short card" per FR-021.
- **Recommendation**: Confirm the intended form. If the two-line form stays, update the contract example so contract and golden file agree.

### [INFO] The source line prints empty fields when the record has no title or location

- **Category**: Correctness
- **File**: `internal/mcpserver/format.go:123`
- **Problem**: FR-022 asks for the file path or URL "when the database has one". With an empty `items.url` the line ends in `·` and with an empty title it shows `""`. Possible cosmetic issue for sources without a URL or title.
- **Recommendation**: Leave out the title and location parts when they are empty, as `formatShortCard` does for an empty project.

### [INFO] `@spec` tags name FR-002/FR-005 instead of the `get_card` requirements FR-020–FR-023

- **Category**: Spec compliance
- **File**: `internal/mcpserver/tools.go:166`
- **Problem**: `getCardTool`, `parseAtoms`, `decodeAtoms`, `formatCardText` and the T023 tests tag `@spec FR-002` / `FR-005`. The behavior they implement is FR-020 (id input), FR-021 (full card), FR-022 (source reference) and FR-023 (not found). This weakens the traceability that constitution principle VII asks for. Sibling code (T014) uses the same broad tags, so this is a pattern, not a one-off.
- **Recommendation**: Tag the handler and the tests with FR-020–FR-023 (and FR-006 for tool errors).

### [INFO] No test covers the entity `display_name` fallback

- **Category**: Test quality
- **File**: `internal/mcpserver/tools.go:196`
- **Problem**: FR-021 asks for the entity display name. The handler uses `DisplayName` and falls back to `Name`, but `linkEntities` in `internal/mcpserver/getcard_test.go:44` creates entities without a display name, so only the fallback path runs. A swap of the two fields would not fail any test.
- **Recommendation**: Add one entity with a `DisplayName` different from `Name` and assert the display name in the answer.

### [INFO] `parseAtoms` is a method only to reach the logger

- **Category**: Maintainability
- **File**: `internal/mcpserver/tools.go:215`
- **Problem**: `decodeAtoms` (in `format.go`) and `parseAtoms` (in `tools.go`) split one small step across two files and two functions. It is fine as is; it only adds a second name for the same operation.
- **Recommendation**: Optional: keep as is, or inline `decodeAtoms` + the log call into `getCardTool`.

## Positives

- The handler follows the shared `bind` flow: input errors and `card not found: <id>` are `userError`s, other store errors map to the generic "brain database error" text, so internal details do not leak (FR-006).
- `CardDetail(ctx, id, 5)` is used exactly as tasks.md T024 says; the summary in `FullCard` is not cut, while related cards go through `toShortCard` and are cut.
- Malformed `atoms_json` gives an empty list and a warning log with the card id and an error kind only, never card text (constitution II, IX).
- Empty `Atoms`, `Entities` and `Related` sections are left out of the text, as the contract says; JSON lists are `[]`, not `null`.
- Tests cover every acceptance scenario of US3: full card with 4 atoms in order, 7 links → 5 related in weight order from both link directions, unknown id, id 0 and -1, golden text, empty sections, malformed atoms. Assertions check real values.
- `seedCardFrom` uses only the store API, no raw SQL, and reads the card back so tests compare stored values.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/006-mcp-server/reviews/phase-5-workflow-kit-review.md
