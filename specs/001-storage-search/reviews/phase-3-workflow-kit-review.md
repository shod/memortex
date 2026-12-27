# Code Review: Phase 3

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (T014–T019, 6 commits)
**Files reviewed**: 7 (`internal/search/rank.go`, `internal/search/rank_test.go`, `internal/search/search.go`, `internal/search/search_test.go`, `internal/search/testdata/cards.json`, `internal/search/testdata/queries.json`, `internal/store/candidates.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context used: `spec.md` (US1, FR-009…FR-017, SC-002), `tasks.md` (Phase 3), `contracts/search.md`,
`data-model.md` (Ranking, Settings), `docs/design/search.sql`, `.specify/memory/constitution.md`,
`AGENTS.md`, `CLAUDE.md`. `go test ./internal/search/ ./internal/store/` passes.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Project, type and period filters apply after the BM25 candidate cap

- **Category**: Spec compliance
- **File**: `internal/search/search.go:134`
- **Problem**: `Search` filters `Project`, `Type`, `From`, `To` in Go after `SearchCandidates` returns at most 50 candidates. A filtered query can return fewer cards than exist, or an empty list, when matching cards are outside the top 50 global BM25 hits. FR-015 expects filters combined with AND over the whole store. The code comment says this is intentional and interim; T027/T028 (US3) move the filters into the `hits` CTE before `LIMIT`. The filters were not in T019 scope and have no tests yet.
- **Recommendation**: Keep as is for Phase 3. In T027/T028, move all filters into SQL and remove the Go post-filter loop, so there is one filter path. Make sure T026 covers a case where the filtered card is outside the unfiltered top-N candidates.

### [INFO] Temporary `BuildMatch` uses a 3-rune prefix threshold; contract says 4

- **Category**: Spec compliance
- **File**: `internal/search/search.go:202`
- **Problem**: The stub adds `*` to words of 3+ runes. FR-013, US2 scenario 3 and `contracts/search.md` require a prefix only for words of 4+ runes (`"go" OR "db"`; 3-letter words are whole words). The doc comment marks the stub as temporary until T022, so this is a known gap, not a Phase 3 defect.
- **Recommendation**: T022 must use `>= 4`, add the 32-token cap, and replace this function. After T022, re-run `TestFixtureHitRate`; the hit rate can change because 3-letter words lose prefix matching.

### [INFO] Possible: debug log writes the raw MATCH expression built from the query

- **Category**: Security
- **File**: `internal/search/search.go:176`
- **Problem**: Possible issue. `s.log.DebugContext(ctx, "search", "match", match, ...)` logs words derived from the agent query text without `internal/redact`. Query text is not "collected text" in the strict sense of constitution principle II, but an agent can paste a token or a path with a secret into a query, and the log then holds it.
- **Recommendation**: Decide whether query text counts as collected text. If yes, pass it through `internal/redact` before logging, or log only the token count, not the expression.

### [INFO] Score is computed twice for every returned card

- **Category**: Performance
- **File**: `internal/search/search.go:173`
- **Problem**: `sortCandidates` computes `Score` for every candidate (`internal/search/rank.go:56`), then `Search` computes it again for every result, and computes age a third way at `search.go:160`. The cost is small (≤ 50 candidates), but the same formula runs in three places.
- **Recommendation**: Optional. Let `sortCandidates` return the scores (or a slice of scored candidates) and reuse them in `Result`; derive `AgeDays` from one helper shared with `freshness`.

### [INFO] Candidate cap test accepts 1..3 results instead of exactly 3

- **Category**: Test quality
- **File**: `internal/search/search_test.go:250`
- **Problem**: With `withCandidates(3)`, `Limit: 50` and no filters, `Search` must return exactly 3 cards (10 cards match "nginx"). The test accepts any count from 1 to 3, so a regression that drops candidates would still pass.
- **Recommendation**: Assert `len(res) == 3`, and optionally assert that the result IDs equal the 3 candidate IDs.

### [INFO] No tests yet for empty text and `From > To` paths that `Search` already implements

- **Category**: Test quality
- **File**: `internal/search/search.go:109`
- **Problem**: `Search` returns `[]Result{}` for text with no words (line 109) and for `From > To` (line 112), and caps `Limit` at 50 (line 119). Phase 3 tests do not cover these branches. T020/T021/T023 (US2) and T026 (US3) plan these tests, so this is a timing note.
- **Recommendation**: Make sure T023 and T026 cover these branches, including that the result is a non-nil empty slice.

### [INFO] Phase 3 tasks are not marked done in tasks.md

- **Category**: Maintainability
- **File**: `specs/001-storage-search/tasks.md:69`
- **Problem**: T014–T019 still have `- [ ]` although all six commits exist and tests pass. If phase-runner marks tasks after the review, ignore this note.
- **Recommendation**: Mark T014–T019 as `[x]` when the phase merges.

## Positives

- `Score` matches FR-010 and data-model "Ranking" exactly: importance ×1.0/×1.25/×1.5, `0.5^(age/half_life)`, pinned → freshness 1, future date → age 0. The `halfLifeDays <= 0` guard prevents NaN/Inf from a bad setting.
- The tie-break sort (score, then newer `occurred_at`, then lower id) is stable and table-tested.
- `candidatesSQL` follows the `hits` CTE of `docs/design/search.sql` with the correct column weights 5/4/3/2/1 and negated `bm25()`; parameters are bound, not concatenated.
- `SearchCandidates` validates input, wraps errors with context, closes rows and checks `rows.Err()`.
- FR-011 is respected: the candidate count is the SQL `LIMIT`, and the test hook `withCandidates` stays unexported.
- Search makes no LLM or network calls (FR-017). The temporary `BuildMatch` quotes every token after splitting on non-letter/digit runes, so FTS5 operators in the query cannot break the expression.
- Fixtures meet T014 (≥ 40 RU/EN cards, ≥ 20 queries); the acceptance tests cover US1 scenarios 2–7 and the SC-002 hit-rate check with a fixed clock. The test seeds through the exported store API and respects `.go-arch-lint.yml`.
- Commits are test-first (T014–T016 red, T017–T019 green) with Conventional Commit messages.

REVIEW_RESULT: critical=0 warning=0 info=7 report=specs/001-storage-search/reviews/phase-3-workflow-kit-review.md
