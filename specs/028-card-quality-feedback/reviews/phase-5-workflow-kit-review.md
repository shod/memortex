# Code Review: Phase 5

**Date**: 2026-11-18
**Feature**: specs/028-card-quality-feedback
**Scope**: git diff 028-card-quality-feedback...HEAD (tasks T033–T038, US3 "search trusts good cards more and wrong cards less")
**Files reviewed**: 19
**Rules loaded**: none (`.claude-project.json` has no `review.rules`); project rules from AGENTS.md and CLAUDE.md
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] GET /cards and the related cards of GET /cards/{id} have no feedback object

- **Category**: Spec compliance
- **File**: `internal/api/handlers_read.go:179`
- **Problem**: contracts/http-api.md ("Read answers (delta)") says that `SearchHit`, `CardSummary` and
  `FullCard` get the optional `feedback` object, and T007 puts it on "card summaries" too. `handleCards`
  builds the page with `shortCard(row)` and never calls `FeedbackMarksFor`, so `GET /cards` never shows
  marks. The related cards of `GET /cards/{id}` (line 240) also have no feedback, but the MCP `get_card`
  fills it for related cards (`internal/mcpserver/memory.go:228`). The TUI feed reads `GET /cards`
  (`internal/tui/backend.go:141`), and T048/T050 (Phase 7) need `feedback.marked_wrong` on feed rows.
- **Recommendation**: Call `FeedbackMarksFor` once per page in `handleCards` and once for the card plus its
  related ids in `handleCard`; fill `Feedback` with `apiFeedback`. Add a case to
  `TestReadAnswersCarryFeedback` for `GET /cards` and for a related card.

### [INFO] Wrong @spec tags on the new tests

- **Category**: Spec compliance
- **File**: `internal/mcpserver/feedback_marks_test.go:30`
- **Problem**: The answer tests carry `@spec FR-012` and `FR-013` (in this spec: status line and report
  API). The ranking tests carry `@spec FR-009` (duplicate groups): `internal/search/search_test.go:342`,
  `internal/store/candidates_test.go:215`. The same tags are in `internal/api/feedback_marks_test.go:17`
  and `internal/app/search_test.go:586`, `:641`. The US3 requirements are FR-022 (rank), FR-023 (flag
  and counts) and FR-024 (time limit).
- **Recommendation**: Use FR-022 for the ranking tests and FR-023 for the answer tests.

### [INFO] A second counter query per search answer

- **Category**: Performance
- **File**: `internal/mcpserver/tools.go:92`
- **Problem**: `search.Result` now carries `Useful` and `Wrong` from the candidate query, but `addMarks`,
  `handleSearch` (`internal/api/handlers_read.go:131`) and the CLI (`internal/app/search.go:163`) read
  the same counters again with `FeedbackMarksFor`. The query is small and indexed (primary key on
  `card_uid`), and the benchmark passes, so the cost is low. The two reads can differ if a mark arrives
  between them.
- **Recommendation**: Optional: build the feedback object from `Result.Useful`/`Result.Wrong` in the search
  paths, and keep `FeedbackMarksFor` for the non-search tools.

### [INFO] The feedback conversion and the text line exist three times

- **Category**: Maintainability
- **File**: `internal/app/search.go:249`
- **Problem**: `searchFeedback` / `searchFeedbackLine` (`internal/app/search.go:249`, `:260`), `apiFeedback`
  (`internal/api/handlers_read.go:517`) and `feedbackOf` / `feedbackText`
  (`internal/mcpserver/format.go:55`, `:65`) have the same logic. The text line
  `Marked wrong by feedback (useful N, wrong M).` is written twice. contracts/cli.md requires the CLI and
  MCP text to be the same, so a later change in one place can break the contract.
- **Recommendation**: Optional: keep the line format in one place (for example a method on
  `store.FeedbackMarks` or a shared helper in `apiproto`) and call it from the three packages.

### [INFO] Phase 5 tasks are not ticked in tasks.md

- **Category**: Maintainability
- **File**: `specs/028-card-quality-feedback/tasks.md:120`
- **Problem**: T033–T038 are still `- [ ]`, but the commits for all six tasks are on the branch.
  Phases 1–4 are ticked.
- **Recommendation**: Tick T033–T038 when the phase merges.

## Positives

- The rank follows research R5 exactly: `feedbackFactor` gives `wrong_pct/100`, `useful_pct/100` or 1;
  pinned cards get the factor too; the settings use the registry ranges (0…100, 100…300) with defaults
  30 and 120. Search makes no LLM call (FR-022).
- The counters come from one `LEFT JOIN card_feedback_counts` on `card_uid` (primary key) in the
  candidate query, so the rank costs no extra round trip; marks survive re-processing because the key
  is the card uid.
- Unmarked cards give byte-equal answers: the object is `omitempty` and nil when both counts are 0, the
  text line is only for `marked_wrong`, and the existing golden files
  (`internal/mcpserver/testdata/*.golden`) did not change.
- All seven MCP card tools, `GET /search`, `GET /cards/{id}` and the CLI `search`, `recent`,
  `decisions`, `card` show the object and the line; one `FeedbackMarksFor` call per answer.
- The settings drift test now checks `search.feedback_*` through the real reader
  (`search.ReadSettings`), not a copy.
- T038 adds a p95 test and a benchmark with 10 000 cards, 5 000 counter rows and full usage rows, with
  the same `-short` and CI guards as the existing perf test (SC-005, FR-024).

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/028-card-quality-feedback/reviews/phase-5-workflow-kit-review.md

## Resolution (phase-runner)

- WARNING `GET /cards` and related cards without `feedback`: fixed. `handleCards` and the related
  cards of `GET /cards/{id}` now get the object from one `FeedbackMarksFor` call;
  `TestReadAnswersCarryFeedback` checks `GET /cards`.
- INFO tasks.md checkboxes: marked after this review.
- Other INFO findings: left as they are (tags, a second read of the counters, and shared text
  helpers); no behavior change is needed.

REVIEW_RESULT: WARN
