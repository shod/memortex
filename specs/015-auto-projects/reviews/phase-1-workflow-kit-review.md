# Code Review: Phase 1

**Date**: 2026-11-09
**Feature**: specs/015-auto-projects
**Scope**: git diff 015-auto-projects...HEAD (task T001)
**Files reviewed**: 1 (`internal/store/testdata/project_cwds.json`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **1** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] UNC root case expects `ok=false`, but the R1/T003 algorithm gives `ok=true`

- **Category**: Spec compliance
- **File**: `internal/store/testdata/project_cwds.json:12` (see also `specs/015-auto-projects/research.md:8-12`, `specs/015-auto-projects/tasks.md:58`)
- **Problem**: The fixture expects `\\server\share` to give `slug=""`, `ok=false` (as T001 asks). The algorithm in research R1 and T003 has no rule for a UNC root. If the T003 implementer follows those steps literally, the path splits at the last separator, the last part is `share`, and none of the `ok=false` conditions (empty, `.`, `..`, drive, home, mask marker) match. The result is `slug="share"`, `ok=true`, and the T002 test for this case stays red. The fixture is correct per T001 and the spec intent, but the plan artifacts disagree with it.
- **Recommendation**: In T003 (or research R1), add an explicit rule: a UNC path with only `\\server\share` (fewer than three parts after the `\\` prefix) gives `ok=false`. Keep the fixture as it is.

### [INFO] Fixture has no POSIX edge cases for `ok=false`

- **Category**: Test quality
- **File**: `internal/store/testdata/project_cwds.json:7`
- **Problem**: Possible gap. The only POSIX case is `/home/alex/Scribe` (`ok=true`). All `ok=false` cases use Windows-style paths, so the POSIX branch is not tested for the root `/`, for the home folder (`/home/alex` with `home=/home/alex`), or for a trailing slash (`/home/alex/Scribe/`). FR-001 asks for both path styles. T001 does not require these cases, so this is optional.
- **Recommendation**: Consider adding `/` (`ok=false`), `/home/alex` with `home=/home/alex` (`ok=false`) and `/home/alex/Scribe/` (`scribe`, `ok=true`) when T002 is written.

## Positives

- The fixture covers every case listed in T001: case, trailing and mixed separators, other place with the same slug, sub-folder, POSIX, space and dot, non-Latin name, drive roots, UNC root, home folder in two spellings, empty, spaces, `.`, `..`, and the mask marker.
- The mask marker case uses `[REDACTED:token]`, which matches the real marker format in `internal/redact/redact.go:29`. No real token is in the file.
- `slug` and `name` are empty for every `ok=false` case, so the fixture also checks the "never empty when `ok=true`" contract from T003.
- The file is valid JSON with one case per line, so it is easy to read and to extend.

REVIEW_RESULT: critical=0 warning=1 info=1 report=specs/015-auto-projects/reviews/phase-1-workflow-kit-review.md
