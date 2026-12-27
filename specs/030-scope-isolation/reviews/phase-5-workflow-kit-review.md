# Code Review: Phase 5 (User Story 3 - A broken allowlist fails closed)

**Date**: 2026-11-27
**Feature**: specs/030-scope-isolation
**Scope**: git diff 030-scope-isolation...HEAD (T029-T032, commits 4faf988..e317b76)
**Files reviewed**: 11
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Out of scope: the uncommitted change in `docs/prd.md` and the untracked `docs/*.md` files. They are
not part of this phase.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A missing bundle folder does not name the missing path in `status`

- **Category**: Spec compliance
- **File**: `internal/bundle/bundle.go:93` (shown by `internal/app/status.go:543` and `internal/app/status.go:565`)
- **Problem**: US3 acceptance scenario 2 says: "When the folder or `sources.yaml` is missing, then
  `status` shows a warning that names the missing path". For a missing `sources.yaml` the line
  `! bundle error: sources.yaml:1:1: file is missing` names the file, so it is fine. For a missing
  folder the only text is `! bundle error: bundle.yaml:1:1: bundle folder is not readable`. It names
  `bundle.yaml` (a file that is not the cause) and not the folder path. The text status never prints
  `bundle_path`; only `status --json` has it. The T029 subtest `missing-folder`
  (`internal/app/scope_failclosed_test.go:268`) checks only the `file:line:column: text` form, so it
  does not catch this. Note: the contract `contracts/cli-status-search.md` has no row for this case,
  so the spec and the contract do not fully agree.
- **Recommendation**: Name the folder in the problem or in the status text. For example, put the
  (redacted, masked) bundle path into the message of the folder problem, or add the path to the
  `bundle INVALID` line. Add an assertion for it to the `missing-folder` subtest. If the current
  text is intended, update spec US3 scenario 2 instead (ask first: the spec wins over the code).

### [WARNING] No test checks that a secret in a bundle file is redacted before the store and the log

- **Category**: Test quality
- **File**: `internal/app/scope.go:229` (redaction) and `internal/app/scope.go:207` (log line)
- **Problem**: AGENTS.md requires that collected text goes through `internal/redact` before the
  database and a log, and FR-027 requires the same for bundle text. `computeScope` redacts `File` and
  `Message`, and T030 asks for "redacted" problems in the log. But the token tests
  (`internal/app/status_scope_test.go:298`, `:314`) seed the token straight into the store with
  `ApplyScope`. They test only the mask in `scopeStatus`, not the `computeScope` path and not the
  `bundle error` log line. A bundle file can carry a token in a problem message, for example an
  unknown key (`unknown key "<key>"`) or a rejected pattern. A later change that drops the redact call
  in `computeScope` would pass all tests.
- **Recommendation**: Add a test that writes a bundle with a token inside a rejected item or an
  unknown key, runs one `scopeRunner` cycle, and checks that neither `scope_state` (message and
  `problems_json`) nor the log buffer holds the token.

### [INFO] Bundle problems are not logged while the store write fails

- **Category**: Correctness
- **File**: `internal/app/scope.go:173`
- **Problem**: `logBundleProblems` runs only after `ApplyScope` succeeds. If the store write fails
  in every cycle, the log shows only `scope.failed error_class=store_write` and never the
  `bundle error` lines that FR-017 asks for. The fail-closed state is not at risk (no team mark is
  written), so this is a possible diagnostics gap only.
- **Recommendation**: Consider calling `logBundleProblems(in.Problems)` before `ApplyScope`, or in
  both paths. Keep the current order if the team wants the log to match the stored state.

### [INFO] Editing migration 0008 breaks a database that already applied the earlier 0008

- **Category**: Correctness
- **File**: `internal/store/migrations/0008_scope.sql:47`
- **Problem**: The migration now adds `bundle_id`. 0008 is not on `main` and the live database is at
  version 7, so production data is safe. But a developer database that a build of the feature branch
  already moved to version 8 has no `bundle_id` column. On it, `ScopeState` fails with
  "no such column" and `status` breaks. Possible problem only for local test databases.
- **Recommendation**: No code change needed. Delete or rebuild any local database at version 8 from
  an earlier build of this branch before testing. Do not edit 0008 again after it reaches `main`.

### [INFO] Fail-closed test sleeps 5.5 seconds of real time

- **Category**: Test quality
- **File**: `internal/app/scope_failclosed_test.go:267`
- **Problem**: Each of the five subtests calls `time.Sleep(1100 * time.Millisecond)`, so that a
  wrongly refreshed `last_ok_read_at` differs from the last good one. This makes the test slow and
  ties it to the wall clock. The store already has `store.WithClock` (`internal/store/store.go:146`),
  and `scopeStamp` reads `s.now()`.
- **Recommendation**: Open the store with `store.WithClock` and a fake clock that the test moves
  forward one minute per subtest. Remove the sleep.

### [INFO] Wrong line formula in a helper doc comment

- **Category**: Maintainability
- **File**: `internal/app/status_scope_test.go:170`
- **Problem**: The comment says `sources.yaml:<i+2>:5` and message `"<msg> <i>"`, but the code uses
  `Line: i + 3` and `i+1` in the message.
- **Recommendation**: Change the comment to `sources.yaml:<i+3>:5` and `"<msg> <i+1>"`.

## Positives

- Fail closed in two layers: `bundle.invalid` clears the id, and `ApplyScope` stores `bundle_id`
  only for state `ok` (`internal/store/scope.go:335`). A test checks that an invalid bundle stores
  NULL, not an empty string.
- T029 covers every failure fixture from the task (bad-yaml, unknown-key, bad-version, no-sources,
  missing folder) on the real path (collector, store, scope runner, CLI search). Each case checks
  team search = 0, reason `allowlist invalid`, the problem form and the kept `last_ok_read_at`, and
  then restores `valid` (US3 scenario 4).
- FR-018 has its own test: new sessions are still collected and found by personal search while the
  bundle is invalid, and only the team repository cards come back as team after the restore.
- The log deduplication is simple and correct: one key per problem set, a clean cycle resets it, and
  `recompute` runs only inside `Run`, so the field needs no lock. Tests cover both invalid and
  ok-with-warnings states.
- The status text matches `contracts/cli-status-search.md` for the invalid, warning (singular and
  plural) and clean states. The `!` lines use the same format as `bundle.Problem.String`, so the log,
  `scope_state.message` and `status` agree.
- `bundle_id` is documented in `data-model.md` and `docs/design/schema.sql` in the same change, and
  the schema test lists the new column.

REVIEW_RESULT: critical=0 warning=2 info=4 report=specs/030-scope-isolation/reviews/phase-5-workflow-kit-review.md
