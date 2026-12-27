# Code Review: Phase 6

**Date**: 2026-11-13
**Feature**: specs/019-complete-project-list
**Scope**: git diff 019-complete-project-list...HEAD (tasks T020–T022, Polish)
**Files reviewed**: 2
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Accepted design points, not reported: the T021 search comparison uses the hit cards (`ShortCard`: id, title, summary, type, project, date) in answer order, not the raw body, because `score` and `age_days` depend on the wall clock. T022 made no code change (`mise run check` passed, `graphify update .` left no tracked changes).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The MCP scope guard scans only the top level of `internal/mcpserver` and only the literal name

- **Category**: Test quality
- **File**: `internal/api/projects_test.go:146-170`
- **Problem**: Possible gap. `TestMCPServerDoesNotReferenceProjectsWithCards` reads `os.ReadDir("../mcpserver")` and skips directories, so a future subpackage (for example `internal/mcpserver/tools/`) is not scanned. The `.go-arch-lint.yml` component `mcpserver` covers `internal/mcpserver/**` and may depend on `store`, so arch-lint does not block such a use. The scan also finds only the literal `ProjectsWithCards`; a call through a method value or a wrapper in another allowed package (`search`) is not found. Today the package has no subdirectories and the only production caller is `internal/api/handlers_read.go:369`, so the guard is correct now.
- **Recommendation**: Optional. Walk the tree with `filepath.WalkDir` instead of `os.ReadDir`, so new subpackages stay covered.

### [INFO] The perf test drops the body read error

- **Category**: Test quality
- **File**: `internal/api/perf_test.go:198`
- **Problem**: `body, _ := io.ReadAll(resp.Body)` ignores a read error. A cut connection then fails later as `decode GET /projects: unexpected end of JSON input`, which hides the real cause. The search perf test uses `io.Copy(io.Discard, ...)` and does not decode, so it has no such step.
- **Recommendation**: Optional. Check the `io.ReadAll` error and call `t.Fatalf("read GET /projects: %v", err)`.

## Positives

- `TestPerfProjectsEndpointP95` follows the search perf test exactly: `skipPerfInCI`, `seedPerfStore` with `perfCards` (10 000) cards, a read-only store, `startPerfServer`, one warm-up call, 200 timed calls and `perfP95` (T020, SC-003).
- The timed window covers the full round trip, including the body read, and the 200 ms budget is a named constant next to the other budgets.
- The perf test decodes `apiproto.ProjectList` and fails on an empty list, so a broken endpoint cannot pass the budget with a fast empty answer. The seed has `storetest.PerfProjects` projects, so the list is not trivial.
- `TestProjectsCallDoesNotChangeCardsOrSearch` uses the T001 fixture (`SeedProjectSpread`, 116 cards), compares the full `/cards?limit=100` body byte for byte, and compares the search hit cards in order, so a change of the result order still fails (FR-011).
- The search check fails when the fixture matches no cards, and the MCP scan fails when it finds no Go files, so neither guard can pass silently.
- `slices.Equal` on `[]apiproto.ShortCard` is valid: the struct has only comparable fields.
- No production code changed in this phase.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/019-complete-project-list/reviews/phase-6-workflow-kit-review.md
