# Code Review: Phase 1

**Date**: 2026-12-13
**Feature**: specs/tiny/261213-release-config-tests
**Scope**: git diff test/release-config-tests...HEAD
**Files reviewed**: 2
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Mutation cases can pass on a problem that the real config already has

- **Category**: Test quality
- **File**: `internal/version/release_config_test.go:601`
- **Problem**: Each case in `TestReleaseConfigChecksCatchBreakage` passes when any problem
  contains the wanted substring. Several substrings are broad (`changelog.filters.exclude`,
  `builds(memortex-tray)`). Possible: if the real config breaks later, a case can pass because
  of the old problem, not because of its own mutation. `TestReleaseConfigIsValid` then fails,
  so the impact is low.
- **Recommendation**: Run `allProblems` on the unchanged copy first. Require that the mutated
  copy gives a new problem that contains `tc.want`, or require an empty baseline in each case.

### [INFO] No check for a build that is not in the expected binary list

- **Category**: Spec compliance
- **File**: `internal/version/release_config_test.go:227`
- **Problem**: `checkBuilds` compares only the four binaries in `wantTargets`. A new build entry
  with another `main` (for example a private binary) gives no problem. `docs/releasing.md`
  says that the Enterprise binary is not part of the release archives, but no test enforces it.
- **Recommendation**: Report a problem for each build whose `main` folder name is not a key of
  `wantTargets`, and add one mutation case for it.

### [INFO] `-H=windowsgui` on a console binary is not detected

- **Category**: Correctness
- **File**: `internal/version/release_config_test.go:223`
- **Problem**: The check requires `-H=windowsgui` on the Windows tray build. Possible gap: it
  does not reject the flag on the `memortex`, `memortex-tui` or `memortex-panel` builds. On
  Windows that flag removes the console, so the CLI loses its output. The spec does not ask for
  this check.
- **Recommendation**: Optionally add a problem when a build other than the tray build has
  `-H=windowsgui`.

## Positives

- Each spec requirement (1 to 8) has its own check function that returns problem messages,
  and the messages name the config field (requirement 10).
- The mutation table covers every check: platforms, tray flag, main folders, ldflags path,
  stamped variables, env, archive formats and files, checksum, changelog filters, prerelease,
  tag trigger, checkout depth, permissions, step order and `--clean`.
- Each case loads a fresh copy of the real files, so YAML anchors decode into separate values
  and one case cannot change another.
- Compile-time references to `version.Version`, `version.Commit` and `version.BuildDate` make a
  rename break the test build, and the module path comes from `go.mod`.
- The test reads files only and starts no external program; it passes
  (`go test ./internal/version/`).
- The `docs/releasing.md` paragraph is outside the marker lines, so the public export keeps it.
- memortex-review rules: no config key, migration, collector parser, redact path, port or time
  zone in scope; no finding.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/tiny/261213-release-config-tests/reviews/phase-1-workflow-kit-review.md
