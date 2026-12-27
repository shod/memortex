# Code Review: Phase 2

**Date**: 2026-11-05
**Feature**: specs/004-claude-code-collector
**Scope**: git diff 004-claude-code-collector...HEAD (tasks T003–T010)
**Files reviewed**: 21
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Checks (`mise run check`) were not run by this review; the skill allows read-only commands only.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Strict field types turn valid JSON lines into parse errors

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/parse.go:96`
- **Problem**: `rawLine` decodes `uuid`, `sessionId`, `timestamp`, `cwd`, `gitBranch`, `version` and the `is*` flags with fixed Go types in the first `json.Unmarshal`. A valid JSON line where one of these fields has another type (for example `"isMeta":"true"` or a numeric `timestamp`) returns `lineParseError`, also for a known ignored type such as `system`. Research R14 says only invalid JSON or an undecodable `message` of a `user`/`assistant` line is a parse error, and ignored types never count toward the format warning (constitution IX: tolerant to input drift). The same applies to `rawBlock.Text`/`Name`/`ID` inside `message.content` (`parse.go:158`): one block with an unexpected type drops the whole line.
- **Recommendation**: Decode `type` first (a small struct with only `Type json.RawMessage`), return `lineIgnored`/`lineUnrecognized` before the full decode, and decode the optional scalar fields tolerantly (for example via `json.RawMessage` and a best-effort conversion). Add a test with a `system` line that has a wrongly typed field and a `user` line with a non-string `uuid`.

### [INFO] Line-too-long signal differs from the task text

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/reader.go:21`
- **Problem**: T010 names `errLineTooLong`; the code passes a nil line to `fn` instead (commit d7f3687 removed the error). The behavior is documented and tested (`reader_test.go:128`, `reader_test.go:173`), but the task text and the code now disagree.
- **Recommendation**: Update the T010 text (or research R13) to "the callback gets a nil line" so Phase 3 (T020) uses the right contract.

### [INFO] Design schema is not updated for schema version 2

- **Category**: Spec compliance
- **File**: `internal/store/schema_test.go:67`
- **Problem**: `TestMigrationMatchesDesignSchema` compares only `0001_init.sql` with `docs/design/schema.sql`. Possible drift: the design schema does not show `source_warnings`, `open_offset` and the four `sync_runs` counters, and no test checks the combined v2 schema objects. T004 asked to update `schema_test.go` expectations for version 2; the version check went to `collector_test.go:82` instead.
- **Recommendation**: Add the v2 objects to `docs/design/schema.sql` (or a note) and compare the full migrated schema, or record that the design file stays at v1.

### [INFO] ApplyFileUpdate accepts any segment status and skipped without a reason

- **Category**: Correctness
- **File**: `internal/store/collector.go:100`
- **Problem**: `validateSegment` accepts `processing`, `carded` and `failed`, and `skipped` without `skip_reason`. The data model says this feature writes only `open`, `pending` and `skipped` (with a reason), and `CloseSegments` (`collector.go:365`) enforces that, so the two write paths have different rules. `CloseSegments` also accepts any `SkipReason` text, not only `too_short`, `excluded`, `commands_only`.
- **Recommendation**: In `ApplyFileUpdate`, reject statuses other than `open`/`pending`/`skipped` and a `skipped` segment without a known reason; use one allowed-reasons map in both functions.

### [INFO] Source ID of the file and the item is not checked

- **Category**: Correctness
- **File**: `internal/store/collector.go:83`
- **Problem**: `ApplyFileUpdate` does not check that `u.File.SourceID == u.Item.SourceID`. A caller bug would link a file of one source to an item of another source.
- **Recommendation**: Return `ErrInvalidSource` when the two IDs differ (one line, plus a test case).

### [INFO] expandEnv treats a single '%' in a POSIX path as a variable

- **Category**: Test quality
- **File**: `internal/collector/claudecode/config.go:75`
- **Problem**: Possible edge case: a Linux path such as `/data/50%off/x%y` reads `off/x` as a variable name; `getenv` returns "" and the root is reported unresolved. The `TestExpandEnv` table has no case with two `%` that are not a variable. `isUnder` (`config.go:154`) also returns false for the root directory `/`, because `normPath("/")` is empty.
- **Recommendation**: Accept `%NAME%` only when NAME matches `isNameByte`, and add table cases for literal `%` and for dir `/`.

### [INFO] Package-level mutable limit for tests

- **Category**: Maintainability
- **File**: `internal/collector/claudecode/reader.go:14`
- **Problem**: `maxLineBytes` is a package variable that tests change (`reader_test.go:130`, `reader_test.go:164`). It is safe now (no `t.Parallel`), but a future parallel test in the package would race on it.
- **Recommendation**: Keep a comment that tests touching it must not run in parallel, or pass the limit as an internal parameter.

## Positives

- `ApplyFileUpdate` and `CloseSegments` use one transaction each; rollback is tested with an injected duplicate `seq`, including "a failed rebuild keeps the old segments".
- The rebuild deletes only `open`/`pending` rows; the test covers all six statuses.
- `ParseConfig` returns one fixed safe error; the test checks that the JSON text never leaks.
- The reader handles CRLF, a partial last line, a 33 MB line, a path with spaces and Cyrillic letters, and callback errors, and keeps the offset right after the last accepted `\n`.
- `FuzzParseLine` seeds from the fixtures; `ignoredTypes` is one variable, as R14 asks.
- Scheduler change is minimal: `Trigger` delegates to `TriggerWith`; busy-merge and counter round-trip are tested.
- The collector package imports only the standard library in this phase; no collected text in error texts.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/004-claude-code-collector/reviews/phase-2-workflow-kit-review.md
