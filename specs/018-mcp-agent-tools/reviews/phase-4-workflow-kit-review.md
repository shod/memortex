# Code Review: Phase 4

**Date**: 2026-11-11
**Feature**: specs/018-mcp-agent-tools
**Scope**: git diff 018-mcp-agent-tools...HEAD (tasks T022–T027)
**Files reviewed**: 11
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 2 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A non-object atom in atoms_json breaks the whole get_decisions call

- **Category**: Correctness
- **File**: `internal/store/agentread.go:216` (also line 221)
- **Problem**: The guard checks only that `atoms_json` is a valid JSON array. It does not check
  the type of each element. For an element that is a JSON string, `json_each` gives `je.value`
  as plain text (no quotes). Then `json_extract(je.value, '$.type')` fails with
  `malformed JSON`. I checked this with SQLite 3.50.4:
  `select json_extract(je.value,'$.type') from json_each('["x"]') je` gives `malformed JSON`.
  One such card makes `DecisionRows` fail for the whole project, so `get_decisions` returns an
  error. The task T022 says a broken card must be skipped without an error. The carder writes
  objects today, so the risk is low, but old, imported or hand-edited data can have this shape.
- **Recommendation**: Read atom fields only for objects, for example
  `CASE WHEN je.type = 'object' THEN json_extract(je.value, '$.type') END = 'decision'` and the
  same `CASE` for `$.text`. Add a store test with `atoms_json = '["x", {"type":"decision","text":"y"}]'`.

### [WARNING] A module at the end of a sentence does not match

- **Category**: Spec compliance
- **File**: `internal/mcpserver/module.go:35`
- **Problem**: `.` is a word character (R12, T026). So in the atom text `We moved login to auth.`
  the word is `auth.`, and module `auth` does not match. Atom texts and summaries are often full
  sentences, so FR-022 ("contain the module name, whole word") misses real decisions. The code
  follows R12 exactly; the problem is in the rule.
- **Recommendation**: Decide in research R12 first. One option: trim `.` and `-` from the start
  and the end of each word before `strings.EqualFold` (keeps `auth.v2` and `auth-service` as one
  word, but `auth.` matches). Add a `matchesModule` table case for `fix auth.`.

### [INFO] Possible over-match: all atom texts of a card go to every decision row of that card

- **Category**: Spec compliance
- **File**: `internal/mcpserver/agenttools.go:269`
- **Problem**: `decisionMatchesModule` adds `r.AtomTexts` (all atoms of the card) to the fields.
  A note with two decision atoms, one about `auth` and one about `payments`, gives both rows for
  `module: "payments"` when only one atom names it. FR-022 says "atom text"; this can mean the
  row's own atom. For a decision card the card-wide atoms are needed (test
  `internal/mcpserver/decisions_test.go:120`).
- **Recommendation**: For atom rows (`AtomIndex >= 0`), possibly use only the row's own atom text
  plus the non-decision atoms. Record the choice in R12.

### [INFO] Decisions older than the 2 000 newest rows are lost for a module filter

- **Category**: Performance
- **File**: `internal/mcpserver/agenttools.go:230`
- **Problem**: The store returns at most 2 000 rows, then Go filters by module. In a large
  project a module with only old decisions gives "no recorded decisions …" with no hint. This is
  the accepted R12 design, so this is only a note.
- **Recommendation**: Keep it, or add a line to R12 / the tool description that the filter looks at
  the newest 2 000 decision rows.

### [INFO] Without a module, the tool still reads 2 000 rows and their entities

- **Category**: Performance
- **File**: `internal/mcpserver/agenttools.go:230`
- **Problem**: When `module` is empty, only `limit` rows (≤ 50) are needed. The code still reads
  up to 2 000 rows, decodes `atoms_json` per card and loads entities for all of them
  (`internal/store/agentread.go:273`). It is one query each (no N+1), and it is probably under
  200 ms, but SC-002 is not measured yet (T059, Phase 7).
- **Recommendation**: Pass `limit` as `max` to `DecisionRows` when `module == ""`.

### [INFO] Keyword-only module match has no own test

- **Category**: Test quality
- **File**: `internal/mcpserver/decisions_test.go:118`
- **Problem**: The case "title and keywords" matches on the title already, so a bug that drops
  `r.Keywords` from the fields would not fail any test. Entities and atom text have own cases.
- **Recommendation**: Add a case where only `keywords` names the module.

## Positives

- One SQL with `UNION ALL` gives exactly one row per decision card (`card_type = 'decision'` in the
  first part, `<> 'decision'` in the second), so a decision card with decision atoms never
  gives extra rows and does not eat the `LIMIT`.
- Order `occurred_at DESC, id DESC, idx` is correct: times use a fixed-width layout
  (`timeLayout`, milliseconds), so text order equals time order.
- Namespace and project filters are in both parts of the union; slugs are globally unique, so
  `ProjectBySlugFold` is safe.
- No N+1: `atoms_json` is decoded once per card (map by card id), entities load in one query.
- The module filter runs before the `limit` cut, so `limit` counts only matching items.
- Errors for `limit`, `module` and unknown project match the contract and `get_project_summary`;
  the "no recorded decisions" texts match the contract exactly and are not errors.
- Whole-word match works for Cyrillic (no ASCII-only `\b`).

## Fix round

- Both WARNING findings are fixed in commit `cf35bf0`:
  - `DecisionRows` reads `$.type` and `$.text` only for object elements; Go skips non-object atoms.
    New test `TestDecisionRowsNonObjectAtoms`.
  - `matchesModule` trims `.` and `-` at both ends of each word and of the module (research R12).
- INFO fixed: without a module, the tool reads only `limit` rows; new test
  `TestGetDecisionsModuleKeywordsOnly`.
- INFO accepted: whole-card atom texts in each row (possible over-match), the 2 000-row window (R12),
  and the speed measurement (T059).

REVIEW_RESULT: critical=0 warning=2 info=4 report=specs/018-mcp-agent-tools/reviews/phase-4-workflow-kit-review.md
