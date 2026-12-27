# Code Review: Phase 4

**Date**: 2026-11-14
**Feature**: specs/022-manual-notes-cli
**Scope**: git diff 022-manual-notes-cli...HEAD (tasks T018-T023, branch phase/4-022-manual-notes-cli)
**Files reviewed**: 10
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Constitution: `.specify/memory/constitution.md` not checked as a rules source beyond AGENTS.md/CLAUDE.md
project rules (no NON-NEGOTIABLE violation found in the diff).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 1 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] An explicit `--limit 0` or `--days 0` silently uses the default instead of failing like the MCP tool

- **Category**: Spec compliance
- **File**: `internal/app/memory_cli.go:79`
- **Problem**: `memoryIntFlag` returns nil when the flag value is 0, so `decisions --limit 0`,
  `recent --limit 0` and `recent --days 0` run with the defaults (7 / 8 / 7) and exit 0. The MCP
  tools reject the same arguments with `invalid limit: must be 1–50` / `invalid days: must be 1–365`
  (`checkLimit`, `checkDays` in `internal/mcpserver/input.go:40,55`; the `checkDays` doc says
  "An explicit 0 is an error"). This breaks FR-020 (same answer for the same arguments) and
  contracts/cli.md "A tool error (bad limit ...): its text on stderr, exit 1". Negative values do reach
  the check, so only 0 is affected. No CLI test covers 0 (`TestMemoryCLIErrors` uses 99 and 999).
- **Recommendation**: Detect whether the flag was set (`flag.FlagSet.Visit`, or register `*int`
  flags with a "set" marker) and pass a pointer for every explicitly set value, including 0. Add
  `--limit 0` and `--days 0` cases to `TestMemoryCLIErrors`.

### [WARNING] `@spec` tags of the memory CLI point to the record_note requirements

- **Category**: Maintainability
- **File**: `internal/app/memory_cli.go:20` (also lines 26, 37, 48, 59, 89, 108-109, 147-148, 174-175;
  `internal/mcpserver/server.go:273,280`; `internal/app/memory_cli_test.go:24-26,195-196,236,255,273,323`)
- **Problem**: The new read commands are tagged `@spec FR-002`, `FR-003`, `FR-004`. In
  `specs/022-manual-notes-cli/spec.md` these IDs are the `record_note` tool (FR-002), the `note`
  command (FR-003) and "no database write" (FR-004). The memory CLI requirements are FR-020 to
  FR-025. The traceability from code to spec is wrong, so a search by requirement ID finds the
  wrong code.
- **Recommendation**: Retag with the 022 IDs: FR-020/FR-022 (commands and flags), FR-021 (shared
  implementation, `internal/mcpserver/memory.go`), FR-023 (`printMemoryAnswer`), FR-024
  (`openMemoryServer`, `Server.Close`), FR-025 (error output, `Server.ErrorText`).

### [INFO] The CLI loses the cause of unknown database errors

- **Category**: Correctness
- **File**: `internal/app/memory_cli.go:137` (also 165, 194)
- **Problem**: For an error that is not a `userError`, `ErrorText` prints the fixed text
  `brain database error: could not read the database` and logs the cause through the server logger.
  `newMCPServer` does not set `WithLogger`, and the default logger writes to `io.Discard`
  (`internal/mcpserver/server.go:160`), so the cause is lost for the CLI user (possible support
  problem, for example with a locked or corrupt file).
- **Recommendation**: Pass a stderr or log-file logger to `newMCPServer` in `openMemoryServer`, or
  print the error type next to the safe text. Keep card text out of the message.

### [INFO] `TestMemoryCLINoDaemon` does not prove that no daemon is used

- **Category**: Test quality
- **File**: `internal/app/memory_cli_test.go:324`
- **Problem**: The test repeats a happy-path run on the seeded store. It would also pass if a
  command called the daemon API and fell back to the store, so it adds little over
  `TestMemoryCLIMatchesMCP`.
- **Recommendation**: Optional: point the config API address to a closed port (or a handler that
  fails the test when called) so a daemon call would fail the test.

### [INFO] Benchmark helper comment is wrong and the helper duplicates `runMemoryCLI`

- **Category**: Test quality
- **File**: `internal/app/memory_cli_bench_test.go:200`
- **Problem**: The comment says "The working folder is an empty folder, so the commands get no
  project from it", but `runMemoryCLIBench` does not replace `memoryGetwd`; the real working folder
  is used. It is harmless today because every bench `decisions` call passes `--project`. The body is
  a copy of `runMemoryCLI` (`memory_cli_test.go:35`) that differs only in `testing.TB`.
- **Recommendation**: Change `runMemoryCLI` to take `testing.TB` (it does not use `*testing.T`-only
  methods except `t.Cleanup`, which `TB` has) and delete the copy, or fix the comment.

### [INFO] Benchmark repeats the perf seed instead of reusing it

- **Category**: Maintainability
- **File**: `internal/app/memory_cli_bench_test.go:63`
- **Problem**: T023 asks to reuse the perf seed of `internal/search/perf_test.go`. The file repeats a
  minimal seed and documents why (a test file of another package cannot be imported). The deviation
  is reasonable but now two seeds can drift.
- **Recommendation**: Optional: move a shared 10 000-card seed into `internal/store/storetest` and
  use it from both tests.

## Positives

- FR-021 is met cleanly: `Decisions`, `Recent` and `Card` in `internal/mcpserver/memory.go` hold the
  only copy of the query logic; the three MCP tools are now thin wrappers, with no behavior change.
- `internal/mcpserver/memory_test.go` compares method answers and texts with the real MCP tools,
  including error texts, upper-case slugs, module filters and broken-atoms cards.
- The CLI test runs 20 argument sets against a live MCP client (SC-002) and checks that stdout is
  empty on every error path, with and without `--json`.
- Read-only access is preserved: `newMCPServer` opens the store with `store.ReadOnly`, and the
  missing-store check runs before the server is built.
- The perf test skips in CI unless `MEMORTEX_PERF=1`, which matches the known flaky-timing problem.

REVIEW_RESULT: critical=0 warning=2 info=4 report=specs/022-manual-notes-cli/reviews/phase-4-workflow-kit-review.md

## Follow-up (phase-runner)

- WARNING zero flag values: fixed in `fix(t021): reject a zero limit or days and fix spec tags`.
  `memoryIntFlag` now passes every value the user set, also 0, to the shared logic, so the CLI
  gives the same `invalid limit` / `invalid days` error as the MCP tool. New cases in
  `TestMemoryCLIErrors`.
- WARNING wrong `@spec` tags: fixed in the same commit (FR-020, FR-021, FR-023, FR-024).
- INFO findings: accepted as is.
