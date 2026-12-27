# Code Review: Phase 4

**Date**: 2026-11-07
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (T015–T022: profile parser, profile store methods, profile collector, daemon wiring, about_me tool)
**Files reviewed**: 16
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Out of scope by agreement (planned for Phase 7, T027/T028): missing, oversized or invalid profile
file handling, the sha256 cursor check, and the `profile_missing` / `profile_invalid` warnings.
Task check boxes are marked by phase-runner after the review.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] An empty `##` heading blocks every profile sync

- **Category**: Correctness
- **File**: `internal/collector/profile/parse.go:58`
- **Problem**: A line `##` (or `##` followed by only spaces) gives a section with an empty title.
  `ReplaceProfileCards` pre-validates every section (`internal/store/profile.go:91`) and
  `validateCard` rejects an empty title, so the whole write fails. Each 15-minute run then fails
  with `profile sync failed` until the user finds the line, and no new profile text is stored.
  This conflicts with constitution IX (Tolerant to Input Drift): a reader skips what it does not
  understand instead of failing. The contract does not define an empty heading.
- **Recommendation**: In `Parse`, give an empty heading a fallback title (for example `Profile` or
  `Section <n>`) or merge it into the previous section. Add a table case in `parse_test.go` and a
  collector test that a file with an empty heading still syncs.

### [WARNING] Redaction count is only logged, not stored in the sync run counters

- **Category**: Spec compliance
- **File**: `internal/collector/profile/collector.go:108`
- **Problem**: research R6 says "The redaction count goes to the sync run counters", and T020 says
  "count redactions". `red.Total` goes only to the log line; `store.SyncRun` has no redaction
  counter and `profileJob.Run` (`internal/app/profile.go:100`) copies no such value.
- **Recommendation**: Either add the count to the run counters (needs a `SyncRun` field and the
  scheduler mapping), or record in research.md / plan that the log line is the agreed place. Add a
  test assertion on the count.

### [WARNING] No tests for the update, unchanged and delete paths of `ReplaceProfileCards`

- **Category**: Test quality
- **File**: `internal/store/profile_test.go:34`
- **Problem**: T019 defines behavior that no test checks: update a card only when title, summary or
  keywords differ (same id), keep `occurred_at` on unchanged cards, insert new positions, delete
  cards with `seq >= len(sections)`, and the `Updated` / `Deleted` / `Unchanged` counters. All
  tests do a first write only (or a rejected write). These paths carry the id stability that
  `get_card` and agents rely on. The collector `ItemsNew` / `ItemsUpdated` mapping
  (`internal/collector/profile/collector.go:99-104`) is also untested for a second sync.
- **Recommendation**: Add a store test with two writes: same sections (all unchanged, same ids,
  same `occurred_at`), one changed section (same id, new `occurred_at`), more sections (insert),
  fewer sections (delete), with exact counter values.

### [INFO] Atomicity test does not reach the transaction

- **Category**: Test quality
- **File**: `internal/store/profile_test.go:193`
- **Problem**: The bad input has an empty title, which the pre-validation loop
  (`internal/store/profile.go:89-94`) rejects before `BeginTx`. The test passes without any
  rollback, so it does not prove that "a failing insert leaves the old cards" (T016).
- **Recommendation**: Make a failure happen inside the transaction (for example a cancelled context
  after the item upsert, or a trigger/constraint failure) and check the old cards and item remain.

### [INFO] Possible: a `#` title after leading blank lines becomes preamble text

- **Category**: Correctness
- **File**: `internal/collector/profile/parse.go:62`
- **Problem**: The `#` title is skipped only when `len(body) == 0`. A file that starts with an
  empty line and then `# Title` keeps the title line in the `Profile` preamble section.
- **Recommendation**: Check for "no non-blank line seen yet" instead of `len(body) == 0`.

### [INFO] Possible: fence closing is matched by the first three characters only

- **Category**: Correctness
- **File**: `internal/collector/profile/parse.go:53`
- **Problem**: A block opened with ```` ```` ```` (four backticks) closes at the first ```` ``` ````
  line, and a line like ```` ```go ```` inside a block closes it. A `##` line that follows inside
  the real block then splits a section. Rare in a profile file.
- **Recommendation**: Keep the full opening marker length and close only on a line with at least
  that many marker characters and no info string.

### [INFO] No blank line between "Profile: none." and the projects block

- **Category**: Spec compliance
- **File**: `internal/mcpserver/tools.go:132`
- **Problem**: With profile cards the text has a blank line before `Active projects`; with no
  profile cards it has only a line break. The output format differs between the two cases.
- **Recommendation**: Write the same separator in both branches, if the contract intends one.

## Positives

- Redaction runs over the whole file text once before `Parse`, as research R6 and constitution II
  require; the logger gets counts only, never profile text.
- `ReplaceProfileCards` validates all sections before the transaction, uses one transaction, keeps
  card ids stable by `seq`, and returns `ErrReadOnly` on a read-only store.
- The profile path is resolved on every sync and on every `about_me` call, so a changed
  `profile.path` setting applies without a restart; a test covers this.
- `about_me` uses an injected clock, and tests cover the 30-day window, empty profile, empty
  projects and the structured content.
- Parser table tests cover fences, BOM/CRLF, preamble, `###` text and rune limits.

REVIEW_RESULT: critical=0 warning=3 info=4 report=specs/006-mcp-server/reviews/phase-4-workflow-kit-review.md
