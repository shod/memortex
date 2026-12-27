# Code Review: Phase 7

**Date**: 2026-11-07
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (T027–T029: profile sync hash check, size/UTF-8 checks, profile_missing/profile_invalid warnings, empty-heading fallback, status output)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Out of scope: TestIdleDaemonResources (known flaky). Task checkboxes are not checked (phase-runner marks them after the review).
Targeted tests run: `internal/collector/profile`, `internal/store`, `internal/app -run 'Profile|BuildStatus'` — all pass.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Missing/invalid warning clears the other kind before a good read

- **Category**: Spec compliance
- **File**: `internal/collector/profile/collector.go:95`
- **Problem**: Possible deviation. `warnAndKeep` raises one kind and clears the other kind (for example a missing file clears `profile_invalid`). `data-model.md` §Source warnings says both kinds are cleared on "the next good read". The behavior is sensible (only one state can be true at a time), but the contract does not describe it.
- **Recommendation**: Keep the behavior and add one line to `contracts/profile-file.md` §Sync (or `data-model.md`), or clear warnings only after a good read.

### [INFO] Hash short cut ignores a changed profile path

- **Category**: Correctness
- **File**: `internal/collector/profile/collector.go:125`
- **Problem**: Possible stale data. The cursor holds only `sha256:<hex>` of the bytes. When the user changes `profile.path` to another file with the same bytes, the sync stops at the hash check and the cards keep the old `location` passed to `ReplaceProfileCards` (line 134).
- **Recommendation**: Include the resolved path in the cursor or compare the stored card location; or accept and document it (rare case).

### [INFO] Hash check before redaction keeps old redaction output

- **Category**: Correctness
- **File**: `internal/collector/profile/collector.go:118`
- **Problem**: Possible issue. The hash is over the raw bytes, so after an update of the redaction rules an unchanged profile file is not redacted again; cards written by older rules stay. This follows the contract order (§Sync step 4 before step 5).
- **Recommendation**: Optional: add a redaction-rules version to the cursor value so a rules change forces one rewrite.

### [INFO] Weak order check in the status test

- **Category**: Test quality
- **File**: `internal/app/status_test.go:684`
- **Problem**: `strings.Index(out, "profile")` finds the first "profile" anywhere in the output. It does not prove that the warning line is under the `profile` source line (for example it would match text of another source or a header).
- **Recommendation**: Find the exact source line (for example a line that starts with the source name) and check that the next warning line follows it.

## Positives

- The contract order in `Sync` is exact: missing → invalid (size, then UTF-8) → hash → redact/split/replace → save cursor → clear warnings.
- Size is checked twice (stat and after read), so a file that grows between the calls is still caught; `fs.ErrNotExist` is handled for both stat and read.
- Warning messages contain only the path, never file text; the test checks this with a private marker.
- The empty-heading fallback to `Profile` prevents the store error for an empty title (`internal/store/profile_test.go:211`) and is tested at the parse and sync level.
- Tests compare file bytes and mtime to prove the daemon never writes the profile file; big and invalid files are built at run time, not stored in `testdata/`.
- The old `TestProfileJobMissingFileIsSafeError` was changed to match the new contract (missing file = warning, not job error), not weakened.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/006-mcp-server/reviews/phase-7-workflow-kit-review.md
