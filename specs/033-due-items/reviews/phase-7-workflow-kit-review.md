# Code Review: Phase 7

**Date**: 2026-11-29
**Feature**: specs/033-due-items
**Scope**: git diff 033-due-items...HEAD (T027 speed test, T028 user guide, T029 PRD / features / architecture docs, T030 empty check commit; T031 is a manual task and was not run)
**Files reviewed**: 6
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 1 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The MCP setup guide still lists eleven tools and has no `list_due`

- **Category**: Spec compliance
- **File**: `docs/mcp-setup.md:40`
- **Problem**: The phase changed the tool count to twelve in `docs/prd.md` (FR-50), `docs/design/architecture.md` and `docs/features.md`. `docs/mcp-setup.md` still says "The server has eleven tools". Its tool table (lines 43-55) has no `list_due` row. Line 57 says "Eight tools only read data"; now nine tools only read data. This file is the main user guide for MCP, so a user or an agent does not find the new tool there.
- **Recommendation**: Change "eleven" to "twelve" on line 40. Add a `list_due` row with its work stage and a link to `due-items.md`. Change "Eight tools" to "Nine tools" on line 57.

### [WARNING] The PRD header version is not raised to 0.1.19

- **Category**: Spec compliance
- **File**: `docs/prd.md:3`
- **Problem**: The changelog gets the line `2026-11-29 0.1.19 — feature 033` (line 290). The header still says `Version: 0.1.18 · Updated: 2026-11-28`. Earlier features raised the header together with the changelog line (the header 0.1.18 matches the 0.1.18 changelog line of feature 031).
- **Recommendation**: Change the header to `Version: 0.1.19 · Updated: 2026-11-29`.

### [WARNING] The user guide names the wrong restart for a `[due]` change

- **Category**: Correctness
- **File**: `docs/due-items.md:42`
- **Problem**: The guide says "A change of `config.toml` needs a daemon restart." The `list_due` tool does not run in the daemon. `newMCPServer` (`internal/app/mcp.go`) reads `cfg.Due` once when `memortex mcp` starts, and the agent client starts that process. A daemon restart does not change the settings of `list_due`. The `memortex due` command reads the config on each run and needs no restart. Only the `due:` line of `GET /status` depends on the daemon config. A user who follows the guide after a change of `date_field` restarts the daemon and still gets the old field from `list_due`. The spec assumption ("need a daemon restart") has the same gap.
- **Recommendation**: Write that `memortex due` uses the new settings at once, that `list_due` uses them after a restart of the agent (its MCP server), and that the `status` line of the daemon uses them after a daemon restart.

### [INFO] The `status` row in the features command table does not name the due line

- **Category**: Spec compliance
- **File**: `docs/features.md:150`
- **Problem**: The row says `status` shows "one quality line and one scope line". The phase adds the `due: N overdue` line (FR-10, FR-023), but this row does not name it. Other rows of the same table were updated in this phase.
- **Recommendation**: Add "and, with an enabled markdown source, one `due:` line" to the row.

### [INFO] The speed test checks only that the total is not zero

- **Category**: Test quality
- **File**: `internal/mcpserver/due_bench_test.go:102`
- **Problem**: The seed is deterministic. With `days` = 30, the dates cover today−30 … today+29, and every tenth note is closed, so the expected `ans.Total` is exactly 9,000. The test only checks `ans.Total == 0`. A wrong selection (for example a lost window or a broken closed rule) passes the test with a good time. Possible weak assertion; the main goal of the test is speed, and other tests cover the rules.
- **Recommendation**: Assert `ans.Total == 9000` (or compute the expected count from the seed constants), so the test also proves that the timed call did the full work.

### [INFO] The speed test times one call, the sibling tests use p95 of many samples

- **Category**: Test quality
- **File**: `internal/mcpserver/due_bench_test.go:94`
- **Problem**: The test times one `srv.Due` call after one warm-up. The sibling speed tests in `internal/mcpserver/bench_test.go` (line 238 onwards) take many samples and check the p95. One sample is more sensitive to a short load peak on the machine (project memory: perf tests are flaky in parallel runs). Possible flakiness; `perfslack` reduces the risk on developer machines.
- **Recommendation**: Take a few samples (for example 5-10) and check the p95 or the median, the same way as `bench_test.go`.

## Positives

- The speed test follows the sibling pattern: `testing.Short()` skip, `perfslack.Scale` for the budget, a warm-up call, a log line with the total and the budget, and traceability tags (`@created-by T027`, `@spec SC-003`).
- The seed uses only the public store API (`UpsertSource`, `ApplyDocUpdate`) and the same local clock as the server (`WithClock`), so the timed path is the real `Server.Due` path with a worst-case window.
- `docs/due-items.md` matches the code: the line format, the marks, `no date`, the singular "1 bad date", `Showing N of M.`, the empty texts, the exit codes 0/1/2, the flag ranges and the position of the `due:` line after the `Markdown sources:` block all match `formatDueText`, `dueCommand` and the status code.
- The guide follows the STE style (one action per step, short sentences) and links the template, the markdown source guide and the scope guide.
- FR-10, FR-50 and FR-87 in the PRD and the MCP and assembly rows in the architecture now name `due`, `list_due` and the `limit` parameter consistently, and the architecture row keeps `list_due` out of the write list.

REVIEW_RESULT: critical=0 warning=3 info=3 report=specs/033-due-items/reviews/phase-7-workflow-kit-review.md
