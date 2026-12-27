# Code Review: Phase 3

**Date**: 2026-11-05
**Feature**: specs/004-claude-code-collector
**Scope**: git diff 004-claude-code-collector...HEAD (branch `phase/3-004-claude-code-collector`, tasks T011–T021)
**Files reviewed**: 20
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Out of scope for Phase 3 and not reported: idle close (`cc.idle_minutes`), truncate rebuild, `norm_version`
rebuild, `gone` files, skip-unchanged (FR-009, T027), watcher, run digest, warnings.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] User turns are counted from the text prefix, not from real user messages

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/build.go:144` (also `build.go:129`)
- **Problem**: `buildSegment` and `priorTotals` count a user turn only when the segment text starts with
  `USER: `. Segment 1 can start with other lines (pre-user lines join segment 1: `SUMMARY:`, `ASSISTANT:`,
  `TOOL ERROR:`), so its real user message is not counted. FR-019 `too_short` uses "user messages" of the
  session, so a session with exactly `cc.min_user_turns` messages and under `cc.min_chars` characters can be
  skipped as `too_short` by mistake.
- **Recommendation**: Count real user messages with `isRealUserMessage` over `seg.Events` (and store or
  recompute the count for stored segments) instead of checking the text prefix.

### [WARNING] No test covers the second pass and the open-segment rebuild

- **Category**: Test quality
- **File**: `internal/collector/claudecode/collector_test.go:263`
- **Problem**: The test checks only `0 < open_offset <= byte_offset`. No test checks that `open_offset`
  equals the start of the first line of the open segment, or that a second sync after appended lines
  replaces the old open segment (`ReplaceFromSeq`) without duplicate or lost segments and keeps `seq`
  continuous. This is the most fragile logic of the phase (`build.go:67-70`, `build.go:105-117`).
- **Recommendation**: Assert the exact `open_offset`, then append lines (a new real user message) and sync
  again; assert segment count, statuses (old open → `pending`/`skipped`, new last → `open`) and seq numbers.

### [INFO] Characters of stored segments and new segments use different measures

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/build.go:128`
- **Problem**: `priorTotals` adds `TextChars` of the redacted text, but `buildSegment` (`build.go:143`)
  returns the rune count of the text before redaction. The session total for `cc.min_chars` depends on
  whether a segment was counted in this pass or in an earlier one.
- **Recommendation**: Use the same measure in both places (for example the redacted `TextChars`).

### [INFO] Lines of an empty open segment are not re-read

- **Category**: Correctness
- **File**: `internal/collector/claudecode/build.go:50`
- **Problem**: When the last segment normalizes to empty text, it is not stored, `openStored` stays false and
  `open_offset` moves to `read.next` (`build.go:67`). Possible loss: its lines (only pre-user lines can be
  empty, for example assistant thinking before the first user message) never join the later segment.
- **Recommendation**: Set `open_offset` to the first line of the open segment also when its text is empty.

### [INFO] ParseErrors and LinesTotal count re-read lines again on every sync

- **Category**: Correctness
- **File**: `internal/collector/claudecode/process.go:33`
- **Problem**: Each pass reads from `open_offset`, so the lines of the open segment (and their parse errors)
  are counted in every sync run. This inflates `lines_total`/`parse_errors` and can affect the 20% format
  warning (FR-023) in a later phase.
- **Recommendation**: Count only lines whose start is at or after the stored `byte_offset`.

### [INFO] ItemsUpdated counts every processed file

- **Category**: Correctness
- **File**: `internal/collector/claudecode/process.go:83`
- **Problem**: `ItemUpdated = !out.ItemCreated` is true even when no new line was read. With `SyncFull`
  every known file reports as updated.
- **Recommendation**: Set `ItemUpdated` only when the pass read new lines (or fix together with T027).

### [INFO] Title of a session that starts with a slash command keeps the raw markup

- **Category**: Maintainability
- **File**: `internal/collector/claudecode/build.go:183`
- **Problem**: Possible issue: `isRealUserMessage` counts a slash command as a real user message, so the
  title becomes the raw `<command-name>…</command-name>` text instead of a readable title.
- **Recommendation**: Skip slash-command events for the title, or render them as `/<name>`.

### [INFO] Sync error path (Partial) has no test

- **Category**: Test quality
- **File**: `internal/collector/claudecode/collector.go:185`
- **Problem**: No test checks that a failing file sets `Partial`, keeps its stored position and that the
  other files still run.
- **Recommendation**: Add a test with one unreadable or removed file among good files.

## Positives

- All collected text (segment text, title, `meta_json` values) goes through `redact.Default()` before the
  store; `content_hash` and `text_chars` use the redacted text (FR-021).
- Errors and logs carry only paths and wrapped store/reader errors, no collected text.
- `open_offset` uses the start offset of the first event of the open segment; the builder keeps every event,
  so the `starts`/`events` indices stay aligned. `byte_offset` stops before an incomplete last line (FR-006).
- One `ApplyFileUpdate` transaction writes the item, segments and file row (FR-007); the delete is limited to
  `open`/`pending` segments.
- The collector depends only on `store` and `redact`; settings are read once per sync (FR-019).
- The app wiring keeps an existing source row and maps config errors to a safe `JobError`.

REVIEW_RESULT: critical=0 warning=2 info=6 report=specs/004-claude-code-collector/reviews/phase-3-workflow-kit-review.md
