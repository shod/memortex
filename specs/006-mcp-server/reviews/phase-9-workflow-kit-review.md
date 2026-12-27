# Code Review: Phase 9

**Date**: 2026-11-07
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (tasks T034–T037; T038 is a manual walk-through and is out of scope)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Claude Desktop config example is not valid JSON

- **Category**: Correctness
- **File**: `docs/mcp-setup.md:31`
- **Problem**: The example has `"command": "C:\path\to\memortex.exe"` with single backslashes. In JSON, `\p` is an invalid escape and `\t` and `\b` become a tab and a backspace. A user who copies this line gets a parse error in Claude Desktop, or a wrong path. The source contract `specs/006-mcp-server/contracts/cli-mcp.md:38` correctly uses `C:\\path\\to\\memortex.exe`, so the doc also differs from the contract that T036 says to copy.
- **Recommendation**: Use double backslashes (`C:\\path\\to\\memortex.exe`), as in the contract. Optionally add one sentence that JSON needs `\\` in Windows paths.

### [INFO] Startup test does not measure the process start

- **Category**: Spec compliance
- **File**: `internal/mcpserver/startup_test.go:24`
- **Problem**: SC-003 says "ready ... 1 second or less after the MCP host starts it". The test starts the clock after the store is open and uses the in-memory transport, so it does not cover the process spawn, config load and stdio setup of `memortex mcp`. It matches the T035 task text, so this is only a possible gap.
- **Recommendation**: Optionally add a timing check to the stdio test in `internal/app/mcp_stdio_test.go`, which already builds and starts the binary.

### [INFO] Benchmark template folder is never removed

- **Category**: Test quality
- **File**: `internal/mcpserver/bench_test.go:120`
- **Problem**: `os.MkdirTemp("", "brain-mcp-bench-*")` creates a folder with a 10,000-card SQLite file on every test run. Nothing removes it, so `%TEMP%` grows by one file per `go test` run. The same pattern exists in `internal/search/perf_test.go:94`, so the change is consistent with the project.
- **Recommendation**: Add a `TestMain` in the package that removes `filepath.Dir(benchTemplatePath)` after `m.Run()`.

### [INFO] Wall-clock p95 test runs in the default test suite

- **Category**: Test quality
- **File**: `internal/mcpserver/bench_test.go:205`
- **Problem**: `TestSearchToolP95Latency` is skipped only with `-short`, and `mise run test` / CI run `go test ./...` without `-short`. A slow or busy CI runner can fail it (measured p95 is 53 ms against a 100 ms budget). It also adds the 10,000-card seed time to every test run. This follows the existing `internal/search` perf test, so it is a possible risk only.
- **Recommendation**: Keep as is if the CI budget is acceptable; otherwise gate it behind an env variable or a build tag, and keep the benchmark as the record.

### [INFO] Helper `padRunes` has no `@created-by` tag

- **Category**: Maintainability
- **File**: `internal/mcpserver/size_test.go:14`
- **Problem**: Other test helpers in the package (`newStore`, `seedCards`, `benchPick`, `p95`) carry `@created-by` tags. `padRunes` does not. This is not a documented rule, so it is minor.
- **Recommendation**: Add `// @created-by T034` for consistency.

### [INFO] Doc does not say how to set `profile.path`

- **Category**: Maintainability
- **File**: `docs/mcp-setup.md:57`
- **Problem**: The text says "set the store setting `profile.path`" but gives no command or file to do it. A user cannot follow this step from the doc alone.
- **Recommendation**: Add the command or the place where store settings are changed, or link to the document that explains store settings.

## Positives

- The size test uses worst-case cards (80-rune titles, 400-rune summaries, mixed RU/EN) and asserts the exact card count before the token estimate, so it cannot pass on an empty answer.
- The benchmark seeds once per test binary and copies the file per test, so the 10k seed cost is paid once; the seed is deterministic (`rand.NewPCG(1, 2)`).
- Control queries cover EN, RU, mixed and prefix searches, and every call checks `IsError`.
- The startup test starts the clock before `New`, so server construction is inside the measured time.
- Measured numbers are recorded in `specs/006-mcp-server/quickstart.md` with date and machine, as T035 asks.
- `docs/mcp-setup.md` follows the simple-English and step style of the project; the error texts match `internal/mcpserver/server.go:243` and `internal/mcpserver/tools.go:136`.
- The architecture state and the 002 CLI contract note are updated as T037 asks, without editing the old stub text.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/006-mcp-server/reviews/phase-9-workflow-kit-review.md
