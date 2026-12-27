# Code Review: Phase 1

**Date**: 2026-11-05
**Feature**: specs/004-claude-code-collector
**Scope**: git diff 004-claude-code-collector...HEAD (branch `phase/1-004-claude-code-collector`, commits 8c2d2a4, a847ccf, 172a79f)
**Files reviewed**: 13 (go.mod, go.sum, doc.go, fixtures_test.go, testdata/.gitattributes, 8 JSONL fixtures)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` key)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] fsnotify requirement is unused, so `go mod tidy` removes it

- **Category**: Maintainability
- **File**: `go.mod:13`
- **Problem**: No package imports `github.com/fsnotify/fsnotify` yet. `go mod tidy -diff` shows that tidy removes the line from `go.mod` and two lines from `go.sum`. The line also sits in the `// indirect` require block without a marker. This is intentional (T030 adds the import), and `mise run check` has no tidy gate. But a developer or agent who runs `go mod tidy` in Phase 2 loses the dependency silently.
- **Recommendation**: Accept as is until T030. Optionally move the line to the direct require block, and make sure no Phase 2 task runs `go mod tidy` before T030.

### [INFO] No test checks that committed fixtures match the builder

- **Category**: Test quality
- **File**: `internal/collector/claudecode/fixtures_test.go:479`
- **Problem**: `TestGenerateFixtures` only writes files with `-update` and skips otherwise. If somebody changes the builder and forgets `-update`, the committed fixtures and the builder drift apart without a failure.
- **Recommendation**: Optionally, without `-update`, build the bytes in memory and compare them with `testdata/*.jsonl` (golden check). Not required by T002.

### [INFO] Phase 1 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/004-claude-code-collector/tasks.md:49`
- **Problem**: T001 and T002 are still `- [ ]`, but the commits implement both. Possible: phase-runner marks them at merge time.
- **Recommendation**: Mark T001 and T002 as `[x]` when the phase merges, if the runner does not do it.

## Positives

- T001: fsnotify v1.10.1 matches the plan (v1.10.x); `doc.go` holds the purpose, the "never logs collected text" rule, the redact rule and both required links; both linked files exist.
- T002: the builder has every method of research R14 and the required envelope fields; ids and timestamps are deterministic (no `time.Now`, no randomness); `encodeLine` disables HTML escaping, and map keys sort, so output is stable.
- Fixture content matches tasks.md: `dialog_bugfix` has 4 user messages, 1 failed tool result and 1 fix; `run_night` has exactly 300 tool calls, TodoWrite at start and end, 3 commits, 5 errors with retries, long notes and a final message over 3h40m; `garbage_5pct` (2/40) and `garbage_25pct` (10/40) have exact ratios; `partial_line` ends inside a line without a newline; `resume_appended` starts with the exact bytes of `resume`.
- CRLF is real in the index: `git ls-files --eol` shows `i/crlf` for `dialog_bugfix.jsonl`, and `testdata/.gitattributes` (`*.jsonl -text`) protects it against the root `* text=auto eol=lf` rule.
- No secrets fixture file, as T002 requires; fixture paths and texts hold no real secrets or personal data.
- File permissions in `writeFile` are tight (0o750 / 0o600); the package test run passes (`TestGenerateFixtures` skips without `-update`).

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/004-claude-code-collector/reviews/phase-1-workflow-kit-review.md
