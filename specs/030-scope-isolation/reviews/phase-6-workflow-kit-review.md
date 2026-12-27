# Code Review: Phase 6 (User Story 4, T033–T035)

**Date**: 2026-11-27
**Feature**: specs/030-scope-isolation
**Scope**: git diff 030-scope-isolation...HEAD (commits f98c0fe, ec2ddd0, 5f5cfd9)
**Files reviewed**: 5 (`internal/app/scope.go`, `internal/app/scope_change_test.go`, `internal/app/scope_skipparse_test.go`, `internal/store/scope_change_test.go`, `internal/store/scope_perf_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Out of scope: the uncommitted changes in `docs/intent.md`, `docs/prd.md` and the untracked `docs/*.md` files. They are not part of this phase.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Fail-closed analysis of the skip-parse cache

The phase brief asked two questions. The answers are below.

**1. Is any input of `bundle.Load` left out of the fingerprint?** No, not today.
`bundle.Load(path, folders)` reads these inputs:

- `path`: a fixed value from the config (`cfg.BundlePath`, `internal/app/run.go:494`). `filepath.Abs` depends on the process working folder, which does not change.
- `folders`: a fixed value from the config (`cfg.BundleFolders`). Nothing changes it at run time, and only `Snapshot.Folders` and item-level problems depend on it. `computeScope` does not use `Snapshot.Folders` for the team mark.
- The bundle folder itself (`os.Stat`, `internal/bundle/bundle.go:92`): `fingerprintBundle` opens the folder with `os.OpenRoot`. A missing or non-folder path gives `ok=false`, so the parser runs and the result is invalid.
- `bundle.yaml` and `sources.yaml` (through `os.Root.ReadFile`, `internal/bundle/bundle.go:220`): the fingerprint covers both files through the same `os.Root` (size, mtime, sha256).

The other inputs of a cycle do not come from the cache. The origins (`readOrigin`), the repository root check and `gitrepo.FindRoot(snap.Root)` for the bundle repository run every cycle (`internal/app/scope.go:358`, `:321`).
An invalid bundle and a failed fingerprint are never cached (`internal/app/scope.go:216-220`).

**2. Can a reused snapshot keep a `team` mark that a fresh parse removes?** Only in one narrow race, see W1.
The fingerprint and the parse read the files at two different times. The cache can pair a snapshot of one file version with the fingerprint of an older version.
A plain later edit changes the fingerprint, so the next cycle parses again and the cache heals.
The cache keeps a stale `team` mark only when the files later return to the older version with the same size, nanosecond mtime and content. A sync tool or `cp -p` / `rsync -t` / archive extraction that keeps the mtime can do that.

## Findings

### [WARNING] The cached snapshot and the cached fingerprint can come from two different file versions

- **Category**: Correctness (fail closed, FR-017 / FR-019)
- **File**: `internal/app/scope.go:212-219`
- **Problem**: `snapshot()` calls `fingerprintBundle` (read 1) and then `r.load` (read 2). When a file changes between the two reads, the cache stores `snap` of version B with `prints` of version A. Sequence that keeps a wrong `team` mark:
  1. The files are version A (no pattern for repository X).
  2. `fingerprintBundle` hashes A.
  3. The files change to B (pattern for X) before `r.load` reads them. `r.load` returns ok with the pattern. The cache stores (snapshot B, fingerprint A).
  4. Later the files return to A with the same mtime (a sync tool restores the old version, or a copy that keeps mtime).
  5. Every cycle now matches fingerprint A and returns snapshot B. X stays `team` until a restart or the next file change, although a fresh parse gives `personal`.

  The window is short and step 4 needs an exact mtime, so the risk is low. But the result is a team mark that the allowlist does not allow, which is the one failure that this feature must not have.
- **Recommendation**: Cache only a snapshot whose bytes are the hashed bytes. Option A (no change in `internal/bundle`): call `fingerprintBundle` again after `r.load`, and store the cache only when the second print equals the first. Option B: add a `bundle` function that parses given bytes (or returns the bytes it parsed), and hash those bytes. Add a test with a `load` stub that rewrites `sources.yaml` before it calls `bundle.Load`, and check that the next cycle with the old content parses again.

### [INFO] The list of bundle files is a second copy of the parser's file names

- **Category**: Maintainability
- **File**: `internal/app/scope.go:225`
- **Problem**: `bundleFileNames` repeats `bundleFile` and `sourcesFile` from `internal/bundle/bundle.go:46-47`, and `fingerprintBundle` repeats the `Abs`/`Clean`/`OpenRoot` path logic of `bundle.Load`. If `internal/bundle` later reads one more file (for example an include file), the fingerprint does not see it, and the cache keeps an old snapshot after a change in that file. No test catches this drift.
- **Recommendation**: Let `internal/bundle` own the file list (for example an exported `bundle.Files` or a `bundle.Fingerprint(path)` function) so the parser and the fingerprint use one list. Alternatively, add a test that fails when `bundle.Load` opens a file that is not in `bundleFileNames`.

### [INFO] No runner-level test for a failing ApplyScope followed by a good cycle

- **Category**: Test quality
- **File**: `internal/store/scope_change_test.go:38`
- **Problem**: FR-021 is tested at store level: the test calls `ApplyScope` twice by hand. T033 says "the next cycle reaches the final state". No test runs `scopeRunner.recompute` with a failing store and then a good one, and checks that the failed cycle writes no `scope changed` log line and that the next cycle writes exactly one line and one `scope_changes` row. The code is correct today (`internal/app/scope.go:184-195` logs only after a successful `ApplyScope`), but nothing protects that order.
- **Recommendation**: Add a short test in `internal/app` with a `fakeScopeStore` that fails the first `ApplyScope` call. Check the log lines after each cycle.

## Positives

- The skip rule follows research R12 exactly: size, mtime and sha256 of both files must match. Any read error, a missing file, a non-regular file or an invalid bundle parses again (fail closed). The origins are read every cycle.
- The fingerprint reads the files through `os.Root`, like the parser, so a link out of the bundle folder fails in both places in the same way.
- The skip-parse tests check the important cases: same size and same mtime with new content (`TestScopeSkipParseHashCatchesSameSizeAndTime`), mtime only, a deleted file that gives an invalid state and `personal`, and no cache for an invalid bundle.
- `TestScopeChangePromoteAndDemote` checks the whole world (items, segments, cards, entities, links) after each step. It also checks one history row and one log line per change, no row and no line for an unchanged cycle, and unchanged `llm_calls`, `sync_runs` and `source_files` (FR-020, SC-005).
- The partial-state test uses a real SQLite trigger after the item step, so the rollback is tested on the real transaction.
- The timing test follows the project perf rule: it skips with `-short` and in CI unless `MEMORTEX_PERF=1`, uses `perfslack.Scale`, measures only the `ApplyScope` call, and checks the exact result counts.

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/030-scope-isolation/reviews/phase-6-workflow-kit-review.md

## Resolution

- **W1 (fixed in baa59cb):** `snapshot()` now runs the fingerprint again after the parse. It caches the snapshot only when both fingerprints are equal. `TestScopeSkipParseChangeDuringParse` changes the file between the fingerprint and the parse, then restores the first version with the first modification time. The test fails on the old code (the repository stays `team`) and passes with the fix.
- **I1 (left for later):** `bundleFileNames` is a second copy of the parser file list. A later change can export the list from `internal/bundle`.
- **I2 (left for later):** FR-021 has a store-level test only. An app-level test of `recompute` with a failing `ApplyScope` can come later.
