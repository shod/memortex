# Code Review: Phase 5

**Date**: 2026-11-29
**Feature**: specs/033-due-items
**Scope**: git diff 033-due-items...HEAD (commits e826fe0, 866ef73, 979e685; tasks T022, T023, T024)
**Files reviewed**: 3
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Files reviewed:

- `internal/mcpserver/due_select.go`
- `internal/mcpserver/due_stall_test.go`
- `internal/store/due_changed_test.go`

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The stalled rule code and tests reference FR-007 instead of FR-006

- **Category**: Spec compliance
- **File**: `internal/mcpserver/due_select.go:209`, `internal/mcpserver/due_stall_test.go:41`,
  `internal/mcpserver/due_stall_test.go:80`, `internal/mcpserver/due_stall_test.go:140`
  (and the other `@spec FR-007` tags in `due_stall_test.go`)
- **Problem**: In `spec.md`, FR-006 defines the stalled rule (tracked note, stall limit, default 14,
  0 turns the rule off). FR-007 is the closed-status rule. `daysUnchanged` and all six stall tests
  carry `@spec FR-007`, so the traceability (constitution principle VII) points to the wrong
  requirement. A search for FR-006 does not find the stalled code. The older code has the opposite
  mix-up: `isClosedStatus` (`due_select.go:322`) and `TestSelectDueClosedStatus`
  (`due_select_test.go:190`) carry `@spec FR-006`.
- **Recommendation**: Change the `@spec` tag of `daysUnchanged` and of the tests in
  `due_stall_test.go` to `FR-006`. Also add `@spec FR-006` to `evalDueNote`, where rule 6 lives.
  Optionally fix the closed-status tags to `FR-007` in the same change.

### [INFO] Possible gap: equal change dates in group 2 are not ordered by path

- **Category**: Spec compliance
- **File**: `internal/mcpserver/due_select.go:95`
- **Problem**: FR-010 says group 2 is ordered "by the date of their last change" and "equal dates
  MUST be ordered by file path". `lessDueEntry` compares the full `ChangedAt` time, not the local
  calendar date. Two stalled notes changed on the same day at different times are ordered by time,
  not by path. The item shows only the date (`changed`), so the user sees two lines with the same
  date that are not in path order. Research R8 says "ordered by `occurred_at`, then by path", so the
  code follows research, but research and FR-010 differ here.
- **Recommendation**: Decide which source wins. If FR-010 wins, compare
  `civilDate(changed.In(today.Location()))` in group 2 and add a test with two notes on the same day
  at different times. If research R8 wins, note it in `research.md`.

### [INFO] Wrong test comment about the order

- **Category**: Test quality
- **File**: `internal/mcpserver/due_stall_test.go:53`
- **Problem**: The comment says "Same change date, so the order is by path." The two notes have
  different change dates (40 and 20 days ago). The expected order `old40.md`, `old20.md` comes from
  the change time (oldest first). By path the order would be `old20.md`, `old40.md`.
- **Recommendation**: Change the comment to "Group 2 is ordered by change time, oldest first."

### [INFO] Stale doc comment of dueEntry

- **Category**: Maintainability
- **File**: `internal/mcpserver/due_select.go:30`
- **Problem**: The comment says "dueEntry is a note that has a due date mark". After T024, a
  group 2 entry has only the `stalled` mark and no date mark. The same applies to "with its sort
  key": the type now has two sort keys and a group flag.
- **Recommendation**: Change it to "dueEntry is a listed note with its group and sort keys."

## Positives

- Rule 6 follows data-model.md exactly: `stall_days > 0` and the day count `> stall_days`; exactly
  `stall_days` is not stalled; marks keep the documented order (date mark first, then `stalled`).
- `daysUnchanged` uses `civilDate` in the zone of today (research R4), so UTC evening times and
  daylight saving changes cannot shift the count. `TestSelectDueStalledLocalDate` covers this edge.
- One item per note with both marks in group 1 (FR-008); group 2 holds no date, a bad date and a date
  after the window, and the bad date still increments `counts.bad_dates`.
- `counts.stalled` and `total` are counted before the limit, with a test for the cut-off case.
- `TestDueChangedAtKeepsOnMoveAndTouch` checks research R2 at the store level: `MoveDoc` and the
  `touchFile` path (`UpsertSourceFile` with a new size and mtime) keep `ChangedAt`, and new text
  sets it.
- The text part of T024 (`STALLED <days>d`, `no date`) already existed from T015, and
  `due_text_test.go` covers it, so no duplicate code was added.
- The sort logic moved into the named function `lessDueEntry`, which keeps `SelectDue` short.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/033-due-items/reviews/phase-5-workflow-kit-review.md
