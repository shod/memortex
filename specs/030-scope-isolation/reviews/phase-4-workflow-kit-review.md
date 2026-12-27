# Code Review: Phase 4 (User Story 2, T026–T028)

**Date**: 2026-11-27
**Feature**: specs/030-scope-isolation
**Scope**: git diff 030-scope-isolation...HEAD (commits 2efe08a, 3cfa11c, dfc8c63)
**Files reviewed**: 6 (`internal/apiproto/types.go`, `internal/app/api.go`, `internal/app/status.go`,
`internal/app/scope_nobundle_test.go`, `internal/app/status_scope_test.go`, `internal/app/status_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md (FR-025, FR-027, SC-002), tasks.md (Phase 4 and Phase 5), data-model.md
(`scope_state`), contracts/cli-status-search.md, constitution (II, IV, VI), AGENTS.md.
Project checks (format, lint, arch, full tests) passed before this review.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `bundle_id` is in the contract, but no layer stores or returns it

- **Category**: Spec compliance
- **File**: `internal/apiproto/types.go:913`, `internal/app/status.go:522`
- **Problem**: The contract (`contracts/cli-status-search.md:18-32`) shows `bundle acme-team ok` in the
  text and `"bundle_id": "acme-team"` in the JSON block. `apiproto.ScopeStatus` has no `BundleID`
  field, and `scopeText` writes `bundle ok`. The gap is deeper than this phase: `scope_state`
  (data-model.md, `internal/store/migrations/0008_scope.sql:43`) has no `bundle_id` column,
  `store.ScopeInput` / `store.ScopeStatus` have no field, and `computeScope`
  (`internal/app/scope.go:191`) does not pass `bundle.yaml` `id` (`internal/bundle/bundle.go:60`).
  No task in tasks.md owns this, but T031 asserts `bundle test-team ok, 3 warnings`, so Phase 5
  cannot pass without it. Phase 4 alone is acceptable for the no-bundle story (US2).
- **Recommendation**: Phase 5 must close the gap before T031/T032. Either (a) add `bundle_id` to the
  data model and the store (a new column, `ScopeInput.BundleID`, `ScopeStatus.BundleID`, redacted),
  then `apiproto.ScopeStatus.BundleID` (`json:"bundle_id,omitempty"`) and the text `bundle <id> ok`;
  or (b) remove `bundle_id` from the contract and T031. Decide which migration gets the column:
  editing `0008_scope.sql` is only safe if no local database already runs at version 8 (the live
  daemon may already have migrated); otherwise add `0009`. Record the decision in data-model.md and
  tasks.md, because the spec docs disagree today.

### [WARNING] The regression test does not compare search results across the migration

- **Category**: Test quality
- **File**: `internal/app/scope_nobundle_test.go:133`
- **Problem**: SC-002 and T026 ask for the same results "before and after the upgrade". The test takes
  `before` after `store.Open` has already migrated to version 8, and compares it with the results
  after one scope cycle. So it proves "the no-bundle scope cycle does not change search", but not
  "the v7 → v8 migration does not change search". A migration that changes ranking or FTS content
  (for example, a rebuilt FTS table or a changed column default) passes the test. The card-id check
  (`v7Cards`, line 117) only proves that no card was lost. The test comment explains the limit, which
  is good, but the spec criterion is only partly covered.
- **Recommendation**: Pin the expected card ids per query as a golden list in the test (for example
  `"invoice": {3, 1}`), derived once from the version 7 fixture content, and compare both `before`
  and `after` with it. Then a migration that changes the results fails the test.

### [WARNING] The `ok` and `invalid` branches and the field mapping have no test in this change

- **Category**: Test quality
- **File**: `internal/app/status.go:519`, `internal/app/status.go:481`
- **Problem**: T028 adds code for three text states, but the T027 tests cover only `none`. The `ok`
  and `invalid` branches of `scopeText` (date format, `last good read never`, the team count) and the
  `scopeStatus` mapping of `Problems`, `LastOKReadAt` and `CheckedAt` (UTC conversion, redaction of
  `File` and `Message`) run in no test. AGENTS.md says "write tests in the same change", and
  constitution VI asks for test-first. T031 later covers `invalid` and the warning variant, but no
  task covers the plain valid state (`bundle acme-team ok · team 120 · personal 4860 · read …`).
- **Recommendation**: Add the plain `ok` state to T031 (or add a small table test for `scopeText` and
  `scopeStatus` now): a seeded `scope_state` row with `ok`, a fixed `last_ok_read_at`, one problem
  with a token in its message, and checks for the text line and the JSON block.

### [INFO] Contract text shows a fixed gap, the code aligns the key column

- **Category**: Spec compliance
- **File**: `specs/030-scope-isolation/contracts/cli-status-search.md:18`
- **Problem**: The contract shows `Scope:     …` with a fixed 5-space gap. `WriteText` aligns every
  key to the longest key (`TestStatusReportWriteTextAligned`), so the real gap depends on the other
  lines. T028 changed the T027 test to compare the line with spaces collapsed. This is the correct
  choice: it keeps one layout for all status lines. Only the contract wording is now misleading.
- **Recommendation**: Add one sentence to the contract: "The key column is aligned with the other
  status lines; the gap in the examples is illustrative." Keep the collapsed-space comparison.

### [INFO] Possible: status uses a stricter redactor for `bundle_path` than the writer

- **Category**: Correctness
- **File**: `internal/app/status.go:493`
- **Problem**: `computeScope` stores the path with `redact.Secrets()` (`internal/app/scope.go:193`),
  which skips the `high_entropy` rule so that paths stay usable. `scopeStatus` masks it again with
  `redact.Redact` (the default set, with `high_entropy`). A path segment of 32+ characters with
  letters and digits (for example a hashed temp or sync folder name) can show as masked in
  `status`, while the stored value is not. Secrets are masked in both cases, so there is no leak;
  the effect is only a less useful path. Masking `Message` with the default set is correct.
- **Recommendation**: Use `redact.Secrets()` for `BundlePath` and `File`, and keep `redact.Redact`
  for `Message`; or add a comment that the stricter mask is intentional.

### [INFO] The missing-row fallback is untested and hides an unexpected state

- **Category**: Correctness
- **File**: `internal/app/status.go:484`
- **Problem**: Migration 0008 seeds the single `scope_state` row and the table has
  `CHECK (id = 1)`, so `sql.ErrNoRows` can only come from a damaged database. In that case `status`
  shows the calm `no bundle` line. Search stays safe, because it filters on the card `scope`
  columns, so fail-closed is not broken. But the fallback has no test, and a missing row is a sign
  of a broken store that the user does not see.
- **Recommendation**: Either remove the fallback and return the error (the sibling reads in
  `fillStoreStatus` do the same), or keep it and add a test plus a comment that explains why a
  missing row means `none`.

## Positives

- All strings of the scope block pass `internal/redact` before the text, `status --json` and
  `GET /status` (constitution II, FR-027). `problems` is always an empty array, never `null`, and a
  test checks it.
- `status` keeps the read-only store (constitution IV), and a version 7 file cannot reach
  `ScopeState`, because a read-only open needs the exact schema version.
- One `ScopeStatus` value feeds the text, `status --json` and `GET /status` (`apiStatusFromReport`),
  so the three outputs cannot drift.
- The regression fixture is built from the real migration files 0001–0007 with plain SQL that does
  not name any scope column, has a guard against a weak fixture (`nonEmpty < 3`), and checks every
  scoped table, `scope_repos` and `scope_changes` with plain SQL on the file.
- The block is additive (`omitempty` pointer), and the JSON key tests in `status_test.go` were
  updated, not weakened.

REVIEW_RESULT: critical=0 warning=3 info=3 report=specs/030-scope-isolation/reviews/phase-4-workflow-kit-review.md
