# Code Review: Phase 7

**Date**: 2026-11-09
**Feature**: specs/008-tray-app
**Scope**: git diff 008-tray-app...HEAD (tasks T048–T050; T051 and T052 are manual and out of scope)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Known and accepted (not reported): `TestSchedulerIdleWithoutSources` in `cmd/memortex` fails only
because a real daemon holds port 47821 on the review host; `-race` cannot run (cgo off).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 3 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Secret test for US1, US2, US4 and the TUI path has no secret in the input

- **Category**: Test quality
- **File**: `internal/tray/secrets_test.go:104`
- **Problem**: T048 asks for `fakeDaemon` errors "built around a test token". In `TestSecretsUS1ReadErrors` (line 104), `TestSecretsUS2ActionFailures` (line 124), `TestSecretsUS3TUIFailure` (line 184) and `TestSecretsUS4Exit` (line 200) no error, status or event holds the token or `cardText`. The fake errors are plain strings such as `"read status: connection refused"` (line 106) and `"sync failed for source claude-code"` (line 126). The "0 matches" assertion is therefore always true for these flows: it cannot fail even if the controller writes every error text into a tooltip, a message or the log. Only `TestSecretsUS3PanelStderr` feeds a real secret. `cardText` appears only in the US3 panel case, on the second stderr line, which the code never reads.
- **Recommendation**: Feed the secret into the inputs that the tray really reads: for example a card title or a source name that contains `cardText` in the status/sources answers and SSE events, and a launcher or open-folder error that contains the token. If the tray is expected to pass such errors through unchanged (apiclient guarantees no token in its errors, see `helpers_test.go:555`), state that boundary in a test comment and limit the token check to the inputs that the tray itself must filter.

### [INFO] `looksSecret` can hide harmless panel errors

- **Category**: Correctness
- **File**: `internal/tray/launcher.go:181`
- **Problem**: Possible over-match. The branch `token[=:\s]+\S` matches ordinary text such as `"read api.token: access denied"` or `"token file not found"`, and `[A-Za-z0-9_-]{24,}` matches a long identifier or file name segment. The user then sees the generic `"the panel did not start; see its own log"` instead of a useful, safe reason. This fails safe, so it is not a leak.
- **Recommendation**: Accept it as a safe default, or narrow the rule (for example require a value of 16+ token characters after `token[=:\s]+`). Either way, add a negative case (see the next finding).

### [INFO] No direct unit test for `looksSecret`

- **Category**: Test quality
- **File**: `internal/tray/launcher.go:187`
- **Problem**: The regex has five branches. Only three positive shapes are covered, indirectly, by `TestSecretsUS3PanelStderr` (`secrets_test.go:159`). No test fixes the negative side (a harmless line that must pass through), and no test covers the `&token=` and the 24-character-run branches alone.
- **Recommendation**: Add a small table test for `looksSecret` with positive and negative lines.

### [INFO] Fixed sleep in `assertClean`

- **Category**: Test quality
- **File**: `internal/tray/secrets_test.go:80`
- **Problem**: `time.Sleep(50 * time.Millisecond)` waits for "a late log line". On a slow CI runner a late line can arrive after the read and escape the check; on a fast one it adds 50 ms to each of about 10 calls. The `slog` text handler writes synchronously, so the sleep mostly guards goroutines that are still running.
- **Recommendation**: Read the log after `r.c.Stop()` (all goroutines done) instead of after a fixed sleep, or poll with the existing `eventually` helper.

### [INFO] Dependency test checks only the host OS build

- **Category**: Test quality
- **File**: `internal/tray/arch_test.go:100`
- **Problem**: `go list -deps ./cmd/memortex-tray` resolves build tags for the current `GOOS`. A forbidden import in a file with a build constraint for another OS (for example `_linux.go` while CI runs on Windows, or the reverse) is not seen. `go-arch-lint` covers package rules, but not third-party modules like `modernc.org/sqlite` for every OS.
- **Recommendation**: Run the `go list` for both `GOOS=windows` and `GOOS=linux` (set `cmd.Env`), as NFR-04 targets both.

### [INFO] Architecture state marks feature 008 done before T051 and T052

- **Category**: Spec compliance
- **File**: `docs/design/architecture.md:169`
- **Problem**: The doc now says nine features are done and the next one is 009 (line 187). T051 (SC-007 measurement) and T052 (quickstart walk-through on Windows 11) are still open. T050 asks for this text, so this is in scope; it is only true after the manual tasks pass.
- **Recommendation**: No change if T051 and T052 finish before the merge to `main`; otherwise revert the state lines.

## Positives

- The `looksSecret` fix closes a real leak path: the panel prints its login URL with `?t=<token>` on stderr, and the first stderr line went straight into a tray message and the `Warn` log (`controller.go:322`). It fails safe with a generic text.
- `TestSecretsUS3PanelStderr` runs the real `platformLauncher.OpenPanel` code (`panelOverFake`), not a fake, and reads back the real log file.
- `forbiddenTrayIn` matches whole package paths and has a table test for the tricky cases (`apiclient` vs `app`, `storefront`, `sqlite3`).
- `TestSystrayImportedOnlyByShellAdapter` fails when the adapter stops importing `fyne.io/systray`, so the check cannot pass vacuously.
- Docs changes match T050 exactly: `POST /shutdown` row and `log_dir` note with links to the 008 contracts, the tray row moved under its real packages, the PRD §7 question closed with a Changelog line; `go.mod` confirms `fyne.io/systray v1.12.2`.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/008-tray-app/reviews/phase-7-workflow-kit-review.md
