# Code Review: Phase 5

**Date**: 2026-11-05
**Feature**: specs/004-claude-code-collector
**Scope**: git diff 004-claude-code-collector...HEAD (T033–T036, User Story 3: run digest; commits 4707130, 9e2a54f, b8fce62, 17981d0)
**Files reviewed**: 9
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 1 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **1** | **3** |

## Must fix (CRITICAL)

1. Digest flattens and cuts raw text before redaction, so line-anchored secret rules stop matching — `internal/collector/claudecode/digest.go:183`, `internal/collector/claudecode/build.go:194`

## Findings

### [CRITICAL] Digest text is flattened and cut before redaction; secrets can reach the DB

- **Category**: Security (constitution II, NON-NEGOTIABLE; research R17)
- **File**: `internal/collector/claudecode/digest.go:183` (also `:177`, `:268`, `:318`, `:329`); redaction point `internal/collector/claudecode/build.go:194`
- **Problem**: `buildDigest` builds the digest from raw events. It joins lines with `oneLine` and
  `" | "` (error tails, notes, commits, plan items) and cuts strings with `cutRunes` (200/400/120/3000
  runes and a final hard cut to `MaxChars`). Only then does `buildSegment` call
  `redact.Default().Redact`. The `env_secret` forms 1 and 2 in `internal/redact/envsecret.go:28` and
  `:35` are anchored with `(?m)^` (and form 2 with `$`). A tool error output with the line
  `DB_PASSWORD=hunter2` becomes `... | DB_PASSWORD=hunter2` in the error tail, and a multi-line agent
  note becomes one line, so the rule no longer matches. A short, low-entropy value also escapes the
  entropy rule (min 32 bytes). A cut in the middle of a token can also leave a prefix that no longer
  matches a fixed-format rule. The dialog path keeps lines, so this is a regression of the new run path.
  Redaction exists on paper, but it runs on text that was already changed in a way that defeats it.
- **Recommendation**: Redact each raw source string (task, final message, note, error result text,
  commit command, plan item) before `oneLine`/`cutRunes`, for example in `collectDigest`, and keep the
  final `Redact` in `buildSegment` as a second pass. Add a digest test with an `export X_TOKEN=...` /
  `DB_PASSWORD=...` line inside a failed tool result and inside a multi-line note, and assert the marker
  `[REDACTED:env_secret]` is in the stored text.

### [WARNING] No test for the pass close of a run segment and for the idle fallback

- **Category**: Test quality
- **File**: `internal/collector/claudecode/collector_test.go:1654`; code paths `internal/collector/claudecode/build.go:59` and `internal/collector/claudecode/idle.go:161-172`
- **Problem**: The only collector test for User Story 3 closes the run segment by idle time
  (`closeIdleRun`). No test covers: (a) a run segment that closes in a pass because the next real
  user message arrives (`buildSegment(seg, run.digest, !isOpen)`); (b) the fallback to a dialog close
  when `rereadSegment` fails (file cut, rewritten, or first line UUID changed) or when `primaryFile`
  finds no file; (c) that the open segment keeps the dialog text and kind `dialog` before close.
  Constitution requires test-first collector logic.
- **Recommendation**: Add collector tests: run fixture followed by a second user message (expect
  segment 1 `run` + `pending`, segment 2 `open` dialog); idle close after the file was truncated or
  rewritten (expect one `dialog` segment, `pending`, no duplicate, open_offset at byte_offset); and a
  first-pass check that the open run-sized segment has kind `dialog`.

### [INFO] Stored text can exceed llm.max_card_chars after redaction

- **Category**: Correctness
- **File**: `internal/collector/claudecode/build.go:194`, `internal/collector/claudecode/digest.go:253`
- **Problem**: `fitDigest` limits the raw digest to `MaxChars`, but redaction runs after it.
  A marker `[REDACTED:<name>]` can be longer than the value it replaces, so `text_chars` can be
  slightly above `llm.max_card_chars`. The `run_night` test passes because it has no short secrets.
- **Recommendation**: After the fix of the CRITICAL finding, fit the digest after redaction (or re-check
  the length after `Redact` and cut again).

### [INFO] Possible: multi-line TASK or FINAL MESSAGE breaks the one-line block format

- **Category**: Correctness
- **File**: `internal/collector/claudecode/digest.go:283`, `internal/collector/claudecode/digest.go:299`
- **Problem**: `TASK:` and `FINAL MESSAGE:` keep their newlines. The contract says "full", so this is
  allowed, but a final message line that starts with `STATS:` or `ERRORS (` can look like a block
  header to a later parser of the digest.
- **Recommendation**: Keep as is if no parser reads the digest; otherwise indent continuation lines.

### [INFO] Settings keys of the kind rule are not covered by a collector test

- **Category**: Test quality
- **File**: `internal/collector/claudecode/collector.go:157-159`
- **Problem**: `cc.run_min_tool_calls`, `cc.run_min_minutes` and `llm.max_card_chars` are read with
  `SettingInt` and match the seeds in `docs/design/schema.sql:243-245`. `TestSegmentKindUsesConfig`
  tests only the function. No sync test changes a setting and checks the result, as
  `TestSyncIdleMinutesSettingIsUsed` does for `cc.idle_minutes`.
- **Recommendation**: Add one sync test that sets `cc.run_min_tool_calls` low and checks that a small
  closed segment becomes `run`.

## Checked and found correct

- `closeIdleRun` / `rereadSegment` (`idle.go:153-245`): the re-read runs from `open_offset` and stops at
  the first line that starts at or after `byte_offset`; the result is accepted only when it is exactly
  one open segment with the stored `from_uuid`. A truncated, rewritten or missing file gives `ok=false`
  and the caller closes the segment as a dialog (old behavior). The log line carries only the path (R17).
- Atomicity: `ApplyFileUpdate` deletes `open`/`pending` segments with `seq >= g.Seq` and inserts the run
  segment with the same seq, and upserts the file with `open_offset = byte_offset`, in one transaction
  (`internal/store/collector.go:86-150`). The open segment is the last one of the item, so no duplicate
  and no lost segment. The run segment is not added to `closes`, so `CloseSegments` does not touch it.
- Mirrors: `primaryFile` picks the lowest row ID, as `isMirror` does; mirror files already have
  offsets at the end, so not advancing them in the DB on the run path is harmless.
- `user_turns`: `normalizeDialog` now counts real user messages, and `buildSegment` overwrites
  `stats.UserTurns` with its own count (same predicate `isRealUserMessage`, side chain excluded in both).
  The digest stats come from the same `normalizeDialog`, so there is no double count. Idle totals use
  `priorTotals` + this segment once.
- `segmentKind` (`digest.go:69`) matches FR-016: `tool_calls >= cc.run_min_tool_calls` or
  (`duration >= cc.run_min_minutes` and `tool_calls >= 10`); boundary cases 39/40 and 9/10 are tested.
  Only closed segments get the digest; an open segment keeps the dialog text.
- `fitDigest` always ends at `<= MaxChars` runes (hard cut as last resort); config bounds keep
  `MaxChars >= 1000`. Golden test is deterministic: folders are sorted by count then name, other lists
  keep event order, duration comes from fixture timestamps, no `time.Now`.
- Errors returned from the new code carry no collected text.

## Positives

- Clear split: `collectDigest` gathers data once, `renderDigest` renders, `fitDigest` shrinks in the
  documented R16 order.
- `editedPath` and `todoItems` remove duplication between the dialog normalizer and the digest.
- Idle run close reuses `buildSegment` and `skipReason`, so filters and stats stay the same as in a pass.
- Good unit coverage of digest limits, note selection and "attempts until fix".

REVIEW_RESULT: critical=1 warning=1 info=3 report=specs/004-claude-code-collector/reviews/phase-5-workflow-kit-review.md
