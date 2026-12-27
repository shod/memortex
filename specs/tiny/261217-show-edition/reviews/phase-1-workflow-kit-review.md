# Code Review: Phase 1

**Date**: 2026-12-17
**Feature**: specs/tiny/261217-show-edition
**Scope**: git diff feat/show-edition...HEAD (commits db4a33d..cac939b, tasks T001-T006)
**Files reviewed**: 25
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] End-to-end test sets the module names by hand, not through the CLI path

- **Category**: Test quality
- **File**: `internal/app/modules_start_test.go:355`
- **Problem**: `TestStatusEditionFromModules` builds `runHooks{moduleNames: tc.names}` and calls
  `runDaemonWith` directly. The host modules (`tc.mods`) and the names (`tc.names`) are two
  separate inputs, so they can disagree. The link `cmdEnv.ModuleNames` → `runHooks.moduleNames`
  in `runCommand` (`internal/app/run.go:208`) is not part of this test. The link existed before
  this phase and other code uses it (`logModuleProblems`), so the risk is low. Possible gap only.
- **Recommendation**: Optionally start the daemon through `MainWith(..., mods)` with the `run`
  command, or derive `tc.names` from `tc.mods` with `moduleNamesOf`, so one input drives both.

### [INFO] Trace annotation inside a function body

- **Category**: Maintainability
- **File**: `internal/tui/status.go:168`
- **Problem**: `// @modified-by T003` is an inline comment inside `statusBody`. All other
  `@modified-by` tags of this function sit in the doc comment above it (lines 133-139). A tool
  that reads doc comments for trace tags does not see this one.
- **Recommendation**: Move `@modified-by T003` to the doc comment of `statusBody`, next to the
  other `@modified-by` tags.

### [INFO] Old "open-source build" wording next to the new edition text

- **Category**: Maintainability
- **File**: `docs/dashboard-api.md:116`
- **Problem**: The new note on line 114 calls the build without modules "Community Edition, CE".
  The next note still says the `modules` block "is absent in the open-source build". The bold
  label `**Open-source build.**` in `docs/design/architecture.md:442` has the same mix. The spec
  asks for one term for one thing; this is a possible reader confusion, not a wrong statement.
- **Recommendation**: Say "the community build (CE)" in these two places, or leave them as they
  are if "open-source build" stays the accepted name for the repository build.

## Positives

- All six tasks match the spec requirements 1-8: `edition` is `omitempty`, the display texts live
  in one place (`apiproto.EditionShort` / `EditionLabel`) with a whitelist, so an unknown value
  gives an empty text and no client guesses.
- The edition is wired through the real path: `cmdEnv.ModuleNames` → `runHooks.moduleNames` →
  `editionOf` → `apiControl.edition` → `statusSource.Status`. The embedded daemon also sets
  `moduleNames` (`internal/app/embedded.go:250`), so both start paths report the edition.
- `editionLine` reuses `editionOf`, so `memortex version` and GET /status cannot disagree.
- An end-to-end test starts the daemon on a free loopback port with a short temp dir, no real
  external program, and reads `community` / `enterprise` from GET /status.
- UI text from the status is safe: the tray uses `oneLine` and a 60-rune limit with a test for
  the cut; the TUI uses `oneLine`; the panel uses `plainText` and html/template escaping, with an
  escape test.
- The tray clears an old edition when a new status has none (`TestReduceStatusReadVersionEdition`),
  and shows `Daemon: not available` without a connection.
- Tests cover the edge cases: empty edition, unknown edition, edition without version, nothing
  known, new lines in the version.
- Docs and the API contract (`docs/openapi.yaml` enum, `docs/dashboard-api.md` example) are
  updated in the same change; no "edition: open-source" output text is left outside old specs.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/tiny/261217-show-edition/reviews/phase-1-workflow-kit-review.md
