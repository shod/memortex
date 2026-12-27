# Code Review: Phase 3 (User Story 1, quality report: T009–T021)

**Date**: 2026-11-18
**Feature**: specs/028-card-quality-feedback
**Scope**: `git diff 028-card-quality-feedback...HEAD` (branch `phase/3-028-card-quality-feedback`, 13 commits)
**Files reviewed**: 26
**Rules loaded**: none (`.claude-project.json` has no `review.rules`); project rules from `AGENTS.md`, `CLAUDE.md`
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 4 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 3 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A card deleted during a build makes the whole build fail

- **Category**: Correctness
- **File**: `internal/store/quality.go:275` (called from `internal/app/quality.go:205`)
- **Problem**: The runner reads cards with `QualityInput` (paged, outside a transaction), computes, and then
  `SaveQuality` inserts one `card_quality` row per input id. `card_quality.card_id` has a foreign key to
  `cards(id)` and `foreign_keys(1)` is on (`internal/store/store.go:178`). A batch re-process
  (`ApplyCardResult` deletes cards and inserts new ids) or a tombstone import between the read and the save
  makes one insert fail, so the whole transaction rolls back and the build is recorded as `failed`
  (`store_write`). `TestSaveQualityIsOneTransaction` (`internal/store/quality_test.go:346`) confirms this
  path. The carder runs all the time, so the next try comes only after 60 minutes, and on a busy brain the
  report can stay stale or "failed" for hours.
- **Recommendation**: Skip rows of cards that no longer exist, for example
  `INSERT INTO card_quality(...) SELECT ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM cards WHERE id = ?)`,
  or check `cards` inside the transaction. Add a store test: a row for a missing card id is skipped and
  the build succeeds. Keep the existing one-transaction test with another kind of failure.

### [INFO] Possible: "unused" uses `occurred_at`, so freshly made cards from old sessions are unused at once

- **Category**: Spec compliance
- **File**: `internal/store/quality.go:157`
- **Problem**: Possible issue. The unused rule compares `c.occurred_at` (the time of the source event) with
  the cutoff, as research R8 says. A backfill of old Claude Code sessions creates cards today with an
  `occurred_at` older than 30 days, so they count as unused before any agent had a chance to use them.
  Spec US4 asks for cards that are "old enough". Usage counting (Phase 6) is not built yet, so today every
  card older than 30 days counts as unused.
- **Recommendation**: Consider the card creation time (`created_at`, if it exists) for the age, or note the
  choice in research R8. Re-check when Phase 6 lands.

### [INFO] `useful` and `wrong` report counts are net counts, not "cards with marks"

- **Category**: Spec compliance
- **File**: `internal/store/quality.go:158`
- **Problem**: FR-006 asks for "the number of cards with `useful` marks and with `wrong` marks". The code
  counts cards with `wrong > useful` and `useful > wrong`. A card with 1 useful and 1 wrong mark is in
  neither count. This matches the `marked_wrong` rule of FR-023, but it is a reading of FR-006, not the text.
- **Recommendation**: Keep it if intended, and state "net" in `contracts/http-api.md` and the panel labels
  (Phase 7), so users read the numbers the same way.

### [INFO] Worst-list `date` is a full timestamp; the contract shows a date

- **Category**: Spec compliance
- **File**: `internal/api/handlers_quality.go:82`
- **Problem**: Possible mismatch. `contracts/http-api.md` shows `"date": "2026-10-01"`, but
  `apiproto.Time` serializes a full RFC 3339 time. The same applies to group cards (line 91).
- **Recommendation**: Align the contract example with the code (or the code with the contract) before
  the panel page (T045) builds goldens on it.

### [INFO] tasks.md checkboxes of Phase 3 are still open

- **Category**: Spec compliance
- **File**: `specs/028-card-quality-feedback/tasks.md:62`
- **Problem**: T009–T021 are all `[ ]` although all 13 task commits are on the branch (T001–T008 are `[x]`).
- **Recommendation**: Tick T009–T021 when the phase is merged (phase-runner step), if it does not do so already.

### [INFO] Stale comment and decision on `StatusReport.Quality` JSON

- **Category**: Maintainability
- **File**: `internal/app/status.go:196`
- **Problem**: The comment says "It is not in the JSON of `status --json` yet; T020 decides that". T020 is
  done and the field is still `json:"-"`. So `GET /status` has `quality`, but `memortex status --json`
  does not. The comment no longer says what is true or planned.
- **Recommendation**: Either add `json:"quality,omitempty"` (and a test), or update the comment to say why
  `status --json` leaves it out.

### [INFO] Stale comment in `qualityText`

- **Category**: Maintainability
- **File**: `internal/app/status.go:440`
- **Problem**: The comment says "The status has no error class, so a failure shows no class", but the code
  below prints `ErrorClass` (added to `apiproto.QualityStatus` in this phase).
- **Recommendation**: Remove that sentence.

### [INFO] `@spec` tags point at the wrong requirement

- **Category**: Maintainability
- **File**: `internal/api/handlers_quality.go:15`
- **Problem**: `handleQuality` and `handleQualityRebuild` carry `@spec FR-001` (thin rule); the endpoints
  implement FR-011/FR-013. `QualitySummary` (`internal/store/quality.go:529`) and the status line
  (`internal/app/status.go:423`, `:443`) carry `@spec FR-008` (worst list) instead of FR-012.
- **Recommendation**: Fix the tags so the traceability search finds the right code.

## Positives

- The `quality` package is pure, with no store or LLM dependency; the rules match research R2 exactly
  (Jaccard on word sets, inverted index with the 50-card key limit, union-find, group id = smallest id,
  group score = minimum edge).
- Test-first order is visible in history: red commits T009–T014 with stubs, then green T015–T021.
- The labeled fixture test covers SC-001; the 3 000-card and 10 000-card perf tests cover R2 and SC-006
  and skip in `-short` mode.
- SQL in the report is built only from constants; filter values go in as arguments.
- Logs and `quality_state` hold only the error class, never card text (AGENTS.md redaction rule kept).
- The runner follows the `exchangeRunner` pattern: one build at a time, merged wakes, fake clock tests,
  clean stop on cancel.
- The API never returns `null` lists or maps; `POST /quality/rebuild` answers 503 when no runner exists.

REVIEW_RESULT: critical=0 warning=1 info=7 report=specs/028-card-quality-feedback/reviews/phase-3-workflow-kit-review.md

## Resolution (phase-runner)

- WARNING `SaveQuality` vanished card: fixed. The insert now skips a card that no longer exists
  (`TestSaveQualitySkipsVanishedCard`). `TestSaveQualityIsOneTransaction` forces the failure
  with a repeated card id instead.
- INFO stale comments on `StatusReport.Quality` and `qualityText`: fixed.
- INFO tasks.md checkboxes: marked after this review.
- Other INFO findings: left as they are; they match the current contract or are tag details.

REVIEW_RESULT: WARN
