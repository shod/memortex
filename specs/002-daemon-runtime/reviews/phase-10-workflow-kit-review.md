# Code Review: Phase 10

**Date**: 2026-11-05
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (commits 1edbfdf T048, bd0a65c T049, 757a18d T050)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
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

### [INFO] The subprocess case does not show that the daemon is not blocked

- **Category**: Test quality
- **File**: `cmd/memortex/lock_test.go:205`
- **Problem**: US8 scenario 3 says "the search works and the daemon is not blocked". The test checks only that `search` exits 0 and does not report "already running". It does not check that `run` is still healthy after the search, and the store has no cards, so the read path is shallow. This is a possible gap, not a defect.
- **Recommendation**: After the search, run `status` again and assert `running = true`. Optionally seed one card, so the search returns a row while `run` holds the store.

### [INFO] `--limit` is parsed twice and in a different way from `--json`

- **Category**: Maintainability
- **File**: `internal/app/search.go:78`
- **Problem**: `--limit` is an `fs.Int` flag, so the flag package already parsed it. The code reads it back as a string and parses it again with `fmt.Sscanf`. For `--json` the same function uses `flag.Getter` (line 116). This gives two ways to read a typed flag in one file.
- **Recommendation**: Read `--limit` through `flag.Getter` (`g.Get().(int)`), as for `--json`, and keep only the `n < 0` check.

### [INFO] The error text for a negative `--limit` is misleading

- **Category**: Maintainability
- **File**: `internal/app/search.go:80`
- **Problem**: `--limit -1` gives `--limit: "-1" is not a valid number`. `-1` is a valid number; the real rule is "must not be negative". The exit code (2, usage) is correct.
- **Recommendation**: Use a message such as `--limit: must be 0 or more, got -1`.

## Positives

- `search` matches `contracts/cli.md`: flags, the text row format, the JSON fields, `store not found: <path>` with exit 1, empty query and bad date with exit 2.
- The store opens with `store.ReadOnly`, and a missing store is detected with `os.Stat` first, so the command never creates the data folder or the store (FR-005). Tests cover both cases.
- The `--until` rule (whole day, exclusive end `D+1 00:00 UTC`) is documented in the contract in the same change and tested.
- The filter test compares the command output with a direct `search.Search` call, so the command only exposes feature 001 ranking and does not re-implement it.
- `mcp` writes nothing to stdout, logs to stderr only (`logModeMCP`), and the test asserts that no `logs` folder appears (FR-006, FR-027).
- The removed `notImplemented` helper has no remaining callers; no dead code is left.
- Tests came first (T048 commit) and cover error paths, not only the happy path.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/002-daemon-runtime/reviews/phase-10-workflow-kit-review.md
