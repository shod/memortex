# Code Review: Phase 4

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (commits bd61b5e, 87359fe, c70b0be, 2b4e58f; tasks T020–T023)
**Files reviewed**: 5 (`internal/search/match.go`, `internal/search/search.go`, `internal/search/match_test.go`, `internal/search/fuzz_test.go`, `internal/search/limit_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Possible: combining marks split one word into several tokens

- **Category**: Correctness
- **File**: `internal/search/match.go:35`
- **Problem**: The split function keeps only `unicode.IsLetter` and `unicode.IsDigit` runes. Combining marks (category `Mn`/`Mc`) are separators. Text in NFD form (for example `é` as `e` + U+0301, often from macOS input) and scripts with vowel signs (Devanagari, Thai) become word fragments. For `tournée` in NFD the builder emits `"tourne"`, which can match a different word. The search does not fail (FR-014 holds), but recall and precision for such input are possible lower. Research R3 defines this split rule, so the code follows the plan.
- **Recommendation**: Consider to keep `unicode.Mn`/`unicode.Mc` runes inside a token, or to normalize the text to NFC before the split (`golang.org/x/text/unicode/norm`). Add a test case with NFD `é` if the behavior changes.

### [INFO] Full input is lower-cased and split although only 32 tokens are kept

- **Category**: Performance
- **File**: `internal/search/match.go:27`
- **Problem**: `strings.Map` and `strings.FieldsFunc` process and allocate the whole text before the 32-token cap at line 51. A very large query text (MCP input has no size limit in this diff) costs time and memory in proportion to its length.
- **Recommendation**: Optional. Cap the input length (for example the first few KB of runes) before the fold, or scan tokens with a loop that stops after 32 unique tokens.

### [INFO] `Search` traceability tags were not updated for Phase 4

- **Category**: Spec compliance
- **File**: `internal/search/search.go:101`
- **Problem**: T023 asks to update `search.go` for FR-014 and FR-016. The behavior already exists from T019 (lines 105–118), and the commit message of 2b4e58f says so. But the doc comment still has `@modified-by T019` and `@spec FR-009, FR-010, FR-011` only. The code that implements FR-014 (empty result for `ok=false`) and FR-016 (limit bounds) has no `@spec` link to these requirements.
- **Recommendation**: Add `FR-014, FR-016` to the `@spec` tag of `Search` (and a `@modified-by T023` or a note that T023 verified the existing code).

### [INFO] Subtest names cut UTF-8 strings in the middle of a rune

- **Category**: Test quality
- **File**: `internal/search/fuzz_test.go:137`
- **Problem**: `name[:30]` cuts bytes, not runes. For Cyrillic, CJK and emoji inputs the subtest name can end with a broken rune. `t.Run` still works, but the names in the test output and in `-run` filters are hard to read and hard to target.
- **Recommendation**: Cut by runes (for example `string([]rune(name)[:30])` when the rune count is above 30), or use an index-based name such as `fmt.Sprintf("%02d", i)`.

## Positives

- `BuildMatch` follows research R3 and the contract exactly: lower-case, `ё`→`е`, split on non-letter/non-digit runes, dedupe with first occurrence kept, cap 32 unique tokens, quote each token, prefix star from 4 runes, join with ` OR `.
- Quoting is safe by construction: the split removes `"`, so no token can break the quoted FTS5 string. Invalid UTF-8 becomes U+FFFD in `strings.Map` and acts as a separator.
- All contract examples from `contracts/search.md` are in the table test (`match_test.go`), plus the rune threshold, operators as plain text, case and `ё` folding, emoji-only input and the 32-token cap (also with duplicates).
- `fuzz_test.go` has a table of more than 50 unusual inputs (SC-003) run through `Search` on a real store, and `FuzzBuildMatch` checks every accepted expression against a real FTS5 `MATCH`. The seed corpus runs in every normal `go test`.
- `TestSearchNoMatchSkipsStore` uses a closed store plus a control query to prove that `ok=false` does not call the store. This is a strong behavioral test without a mock.
- `TestSearchLimitBounds` sets the candidate cap to 100, so the test really checks the `Limit` cap of 50 and not the default candidate cap.
- The test seed uses the exported store API and respects `.go-arch-lint.yml` (the comment in `fuzz_test.go` explains why `storetest` is not used).
- The T019 stub is removed fully; there is one `BuildMatch` in the package.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/001-storage-search/reviews/phase-4-workflow-kit-review.md
