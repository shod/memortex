# Code Review: Phase 7

**Date**: 2026-11-08
**Feature**: specs/014-tui
**Scope**: git diff 014-tui...HEAD (T032, T033, T034; T035 and T036 are manual and out of scope)
**Files reviewed**: 5
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 2 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Failure paths of the secret test do not prove that they ran

- **Category**: Test quality
- **File**: `internal/tui/secrets_test.go:110` (same pattern at lines 139, 174, 228)
- **Problem**: Only the good path checks that calls happened (`CallsOf("Search")`, `CallsOf("Card")`,
  `CallsOf("Cards")`). The loops over `leakyErrors` never check that the failing backend method was
  called or that the view shows an error state. If a key sequence stops reaching the failing call
  (for example `end` + `pgdown` no longer loads the next page), the test still passes with 0 token
  matches, so SC-005 coverage can become vacuous without notice.
- **Recommendation**: In each failure branch, assert that the fake recorded the failing call
  (`fb.CallsOf("Search")`, `fb.CallsOf("Card")`, `fb.CallsOf("Cards")` with a cursor, `fb.CallsOf("Status")`),
  or assert that the last view holds the expected error or "connecting" text.

### [INFO] The test checks views only, not other error text

- **Category**: Spec compliance
- **File**: `internal/tui/secrets_test.go:32`
- **Problem**: T032 asks to collect "every `View()` output and every error string". The comment says the
  cleanup checks "no view or error text", but the cleanup checks `r.views` only. Today the model shows
  error text only through the view, so this is possible drift between the comment and the code.
- **Recommendation**: Change the comment to "no view", or also collect user-facing error strings
  (for example the text from `classify`) into `r.views`.

### [INFO] The no-file check covers the working folder only

- **Category**: Test quality
- **File**: `internal/tui/secrets_test.go:39`
- **Problem**: The test runs in `t.TempDir()` as the working folder. A write to an absolute path
  (for example the config folder or `os.TempDir()`) is not detected. This matches the task text,
  but the guarantee "internal/tui creates no file" is weaker than it reads.
- **Recommendation**: Optional: point `HOME`/`APPDATA`/`TMP` to temporary folders with `t.Setenv`
  and check them too, or note the limit in the comment.

### [INFO] The dependency test checks the host GOOS only

- **Category**: Test quality
- **File**: `internal/tui/arch_test.go:86`
- **Problem**: `go list -deps` resolves imports for the current `GOOS`. A forbidden import in a
  file with a build constraint for another OS (Windows vs Linux, NFR-04) is possible but not caught.
- **Recommendation**: Optional: run `go list -deps` also with `GOOS=windows` and `GOOS=linux`
  through `cmd.Env`.

### [INFO] Comment says "the same model", but the code builds a new one

- **Category**: Maintainability
- **File**: `internal/tui/secrets_test.go:149`
- **Problem**: The comment says "the same model recovers", but the next lines call `newTestModel`
  and build a fresh model. Only the fake backend is the same.
- **Recommendation**: Change the comment to "the same backend recovers" or keep the model from the loop.

### [INFO] Step 4 of the TUI decision is still open, but feature 007 is done

- **Category**: Maintainability
- **File**: `docs/design/tui-decision.md:38`
- **Problem**: Step 3 is now struck through. Step 4 "Make feature 007" stays open, but
  `docs/design/architecture.md` lists 007 as done. A reader can think 007 is still missing.
- **Recommendation**: Strike step 4 through with "Done" in the same style as steps 1 to 3.

## Positives

- `forbiddenIn` matches whole package paths and has table tests for the tricky cases
  (`internal/apiclient` vs `internal/app`, `storefront`, `sqlite3`).
- The dependency list in `arch_test.go` matches T033 exactly; the test also checks that the
  `go list` output holds memortex-tui itself, so an empty output cannot pass.
- The secret test covers all four user stories and five error kinds (raw, `ErrUnauthorized`,
  `ErrNotRunning`, `os.ErrNotExist`, `APIError`), and the token is built at run time.
- The docs changes match T034: research R1 versions, the redact clarification note, the
  `internal/tui` row, feature 014 in §State and "next 008" (PRD §5 order 007 → 014 → 008).
- All phase tests pass: `go test ./internal/tui/ -run 'Secrets|Forbidden|BrainTUI'`.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/014-tui/reviews/phase-7-workflow-kit-review.md

## Resolution

- The Warning is fixed in commit `93fcf3c` (`fix(phase-7): check the failing calls in the secret tests`).
  Each failure branch now checks that the failing backend call ran and that the model left the connected state.
  The fix showed that the feed failure flows never reached the failing call before; they now do.
- Info items at `secrets_test.go:32`, `secrets_test.go:149` and `tui-decision.md:38` are fixed in the same commit.
- Info items about writes to absolute paths and imports in files for other OSes stay open as known limits.
