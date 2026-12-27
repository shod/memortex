# Code Review: Phase 3

**Date**: 2026-11-29
**Feature**: specs/033-due-items
**Scope**: git diff 033-due-items...HEAD (T008–T017, User Story 1: MCP tool `list_due`)
**Files reviewed**: 14
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Days late is wrong for dates far in the past (possible)

- **Category**: Correctness
- **File**: `internal/mcpserver/due_select.go:178`
- **Problem**: `dateMark` computes `int(date.Sub(today).Hours() / 24)`. `time.Duration` saturates at
  about 292 years. A valid but very old date (for example `0001-01-01`, a typo for `2026-01-01`)
  gets `days_late` = 106751 instead of the real number of days. The mark (`overdue`) is still correct,
  and far-future dates still fall outside the window, so the effect is only a wrong number.
- **Recommendation**: Compute the day difference from calendar values without `Duration`, for
  example with `date.Unix()/86400 - today.Unix()/86400` (both values are midnight UTC from
  `civilDate`/`time.Parse`), and add a test row with a very old date.

### [INFO] Empty-list text uses "days" for a window of one day

- **Category**: Spec compliance
- **File**: `internal/mcpserver/due.go:202`
- **Problem**: With `days` = 1 the text is `Nothing is due in the next 1 days.` The contract
  (`contracts/mcp-list-due.md`) shows only the 7-day and 0-day forms, but the counts line already
  handles singular and plural (`1 bad date`), so the two lines are not consistent.
- **Recommendation**: Print `Nothing is due in the next day.` (or `1 day`) when `ans.Days == 1`, and
  add a row to `TestFormatDueTextEmpty`.

### [INFO] The query is checked twice on each tool call

- **Category**: Maintainability
- **File**: `internal/mcpserver/due.go:108`
- **Problem**: `Server.Due` calls `resolveDueQuery` to get the scope for `Store.DueNotes`, then
  `SelectDue` (`internal/mcpserver/due_select.go:85`) calls `resolveDueQuery` again on the same
  input. The result is correct, but the second error branch in `Server.Due` (line 117) can only
  repeat the first one.
- **Recommendation**: Optional. Keep it as is if `SelectDue` must stay a safe public entry point
  for the CLI and `status` (Phase 4); otherwise add an internal `selectDue(notes, set, p, today)`
  that takes the resolved `dueParams`, and call it from both places.

## Positives

- Red tests (T008–T012) came first in separate commits, then the implementation (T013–T017); this
  follows constitution VI and the project test-first stub pattern.
- Error texts, the tool description and the text line format match `contracts/mcp-list-due.md`
  exactly, and the tests pin the exact strings.
- Day counts use `civilDate` (midnight UTC of the calendar date in the zone of `today`), so a
  daylight saving change cannot shift a day; tests use a fixed non-UTC zone with a time of day.
- The scope is filtered in SQL (`Store.DueNotes`) and again in `SelectDue`, which is a cheap
  defense for FR-015.
- `TestDueDefaultsMatchConfig` stops the two copies of the `[due]` defaults (config and
  `mcpserver`) from drifting, and `mcpserver` still does not import `config`.
- `Items` is never nil, empty fields and `card_id` 0 are left out of the JSON, and the closed-status
  rule runs before the bad-date count, as data-model Rules 1–7 say.
- No LLM call, no file read and no write in the new code (FR-009, FR-012, FR-020).

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/033-due-items/reviews/phase-3-workflow-kit-review.md
