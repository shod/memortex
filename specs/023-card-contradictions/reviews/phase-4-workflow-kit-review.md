# Code Review: Phase 4

**Date**: 2026-11-15
**Feature**: specs/023-card-contradictions
**Scope**: git diff 023-card-contradictions...HEAD (commits ea96018, 4a9706d, 7502193; tasks T020-T024)
**Files reviewed**: 14
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Verified (no finding)

- **Marks fill (FR-009)**: `search`/`search_context` (`tools.go` `addMarks`), `recent` (`memory.go` `Recent`),
  `get_card` (`memory.go` `Card`), `get_decisions` (`memory.go` `Decisions`), `get_project_summary`
  (`agenttools.go` `addSummaryMarks`, includes `LastKnown` through its pointer) and `find_similar_features`
  (`agenttools.go` `setMarksOf`). Each answer makes exactly one `store.LinkMarks` call (SC-005).
- **LinkMarks semantics**: `supersedes` links are stored newer -> older (`contradiction.go:379`), and
  `LinkMarks` reads `dst_card_id IN (...)`, so `superseded_by` holds the newer card. `conflicts` links are
  stored in both directions (`contradiction.go:381`), so reading by `src_card_id` gives both cards their mark.
  Ids are sorted ascending.
- **Related filter (R9)**: `Card` reads 25 candidates (`getCardRelatedFetch`), drops a card that is in
  `own.SupersededBy`, `own.ConflictsWith`, or whose own `SupersededBy` contains this card (this card is the
  newer one), and stops at 5. The SQL order (`weight DESC, occurred_at DESC, id DESC`) is the same as before,
  so cards without marks keep the same related list.
- **FR-010**: all new fields are `omitempty`; `markLines` and `searchMarkLines` return "" without marks; the
  `LinkMarks` map gives nil slices for unmarked cards. The text and JSON of unmarked cards do not change.
- **FR-014**: marks are added after the ranked search in MCP, API and CLI; no code reorders or filters hits.
- **Text lines vs contracts**: short card and decision item get `\n   Superseded by #N` /
  `\n   Conflicts with #A, #B` after their own lines; the full card gets them right after the title line
  (before `Importance`), as `contracts/mcp-tools.md` and `contracts/cli.md` say. CLI `search` text uses the
  same wording and indent.
- **CLI `card`, `decisions`, `recent`**: `internal/app/memory_cli.go:144,172,205` call `srv.Decisions`,
  `srv.Recent` and `srv.Card` of `mcpserver` and print their text/JSON through `printMemoryAnswer`, so they show
  the marks (quickstart sections 1-2) and stay equal to the MCP answers (022 SC-002).
- **API**: `GET /search` and `GET /cards/{id}` fill `superseded_by`/`conflicts_with` with one `LinkMarks` call.
- **Tool descriptions**: all seven card-returning tools carry the contract sentence.

## Findings

### [INFO] API /cards/{id} still lists marked cards in Related

- **Category**: Spec compliance
- **File**: `internal/api/handlers_read.go:227`
- **Problem**: Possible inconsistency. `mcpserver.Card` drops marked cards from `Related` (research R9), but the
  API handler copies `d.Related` unchanged. A panel (Phase 6) can show the same card in `superseded_by` and in
  `related`. `contracts/http-api.md` does not require the filter, so this is not a contract break.
- **Recommendation**: Decide if the API follows R9; if yes, reuse the same filter (fetch more candidates, drop
  marked ones, cap at `fullCardRelated`).

### [INFO] FR-010 test checks the absence of keys, not byte equality with golden output

- **Category**: Test quality
- **File**: `internal/mcpserver/marks_test.go:262`
- **Problem**: T020 asks for byte-equal answers against pre-feature golden output. The test only checks that
  `superseded_by`, `conflicts_with` and the mark lines do not appear. The code is correct; the test is weaker
  than the task text.
- **Recommendation**: Optional: compare text and JSON with a golden file in `testdata/`.

### [INFO] No test for the 25-candidate fetch and for summary/similar marks

- **Category**: Test quality
- **File**: `internal/mcpserver/memory.go:162`
- **Problem**: No test proves that `get_card` still shows 5 related cards when marked cards are hidden (the
  reason for `getCardRelatedFetch`). `get_project_summary` and `find_similar_features` marks
  (`agenttools.go:92`, `agenttools.go:225`) have no test either.
- **Recommendation**: Add a fixture with more than 5 related links, some of them marked; add one mark
  assertion for each of the two Spec Kit tools.

### [INFO] Mark line rendering duplicated in the CLI

- **Category**: Maintainability
- **File**: `internal/app/search.go:214`
- **Problem**: `searchMarkLines`/`searchMarkIDs` copy `mcpserver.markLines`/`formatMarkIDs`. `internal/app`
  already imports `mcpserver`, so the wording can drift between CLI `search` and the MCP answers.
- **Recommendation**: Export one helper from `mcpserver` (for example `MarkLines`) and call it from
  `writeSearchText`.

## Positives

- One `LinkMarks` query per answer on every path, with a benchmark for SC-005 (`marks_bench_test.go`).
- Pointer-based `setMarksOf` covers nested cards (groups, `LastKnown`) without extra queries.
- The search order test compares the same fixture with and without links (FR-014).
- `get_card` test checks the exact line position after the title and the R9 related filter in both directions.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/023-card-contradictions/reviews/phase-4-workflow-kit-review.md
