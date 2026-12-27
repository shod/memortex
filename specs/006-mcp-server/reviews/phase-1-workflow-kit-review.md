# Code Review: Phase 1

**Date**: 2026-11-06
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (tasks T001–T003)
**Files reviewed**: 15 (go.sum checked for version changes only)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` list)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] go-sdk is listed as `// indirect` and other modules moved up with it

- **Category**: Maintainability
- **File**: `go.mod:23`
- **Problem**: `github.com/modelcontextprotocol/go-sdk v1.8.0` is marked `// indirect`, because no package imports it yet. A `go mod tidy` before T007/T008 add the import can drop the pin or move it back to the version that the other dependency needs. The `go get` also moved `go-cmp` 0.6.0→0.7.0, `jsonschema-go` 0.4.2→0.4.3, `x/oauth2` 0.30.0→0.35.0 and `x/time` 0.5.0→0.15.0 (`go.sum:60-63,78-79,134-135,142-143`). These bumps are expected, but the task text does not mention them.
- **Recommendation**: Expect the `// indirect` marker to disappear when T007 imports the SDK. Run `go mod tidy` after T007 and confirm that v1.8.0 stays in `go.mod`.

### [INFO] Possible: Windows rooted paths without a drive are joined to the config folder

- **Category**: Correctness
- **File**: `internal/config/paths.go:117`
- **Problem**: Possible edge case. On Windows `filepath.IsAbs` returns false for `\notes\me.md` and `D:me.md`. `ResolveProfilePath` then joins them to the config folder, which gives a path that the user probably did not mean. The spec (FR-061, `contracts/profile-file.md`) defines only "relative" and "absolute", so the behavior is not wrong by the contract.
- **Recommendation**: Optional. Document the rule in the function comment, or add a test case that pins the current behavior for a rooted path without a drive.

### [INFO] Tests do not use a literal backslash setting

- **Category**: Test quality
- **File**: `internal/config/paths_test.go:258`
- **Problem**: T002 asks for "paths with spaces and backslashes on Windows". All cases build paths with `filepath.Join`, so a user setting typed with `\` (for example `notes\me.md`) is not tested as a literal string. On Windows `filepath.Join` produces backslashes, so the coverage is indirect only.
- **Recommendation**: Optional. Add a Windows-only case with a literal `` `my notes\me.md` `` setting (skip on other OS with `runtime.GOOS`).

### [INFO] Phase 1 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/006-mcp-server/tasks.md:51`
- **Problem**: T001–T003 are implemented in commits 9717b29, cca4de4 and f5feb89, but `tasks.md:51-53` still shows `- [ ]`.
- **Recommendation**: Mark T001–T003 as `[X]` when the phase merges (if phase-runner does not do it).

## Positives

- `ResolveProfilePath` and `DefaultProfilePath` match FR-061 and `contracts/profile-file.md` exactly: empty → `<config folder>/profile.md`, relative → config folder, absolute kept.
- Table tests cover empty, relative, subfolder with spaces, parent folder and absolute settings, and use `t.TempDir()` for real absolute paths.
- All nine fixtures from T003 exist with the requested content: Cyrillic `long_section.md` is well over 1 500 runes; `fenced.md` covers both ```` ``` ```` and `~~~`; `empty.md` is truly empty.
- The `.rumdl.toml` exclusion is narrow (one path), carries a reason, and protects fixture content, as AGENTS.md asks.
- Package comments follow the T001 wording and link to the contracts; no `.go-arch-lint.yml` change is needed (`internal/collector/**` and `internal/mcpserver/**` already exist).
- Commits follow Conventional Commits with lower-case task scopes.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/006-mcp-server/reviews/phase-1-workflow-kit-review.md
