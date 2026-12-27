# Code Review: Phase 6

**Date**: 2026-11-30
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (T034-T040, 7 commits)
**Files reviewed**: 15
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A folder source path never resolves, so a team folder is explained as personal

- **Category**: Spec compliance
- **File**: `internal/app/mcp.go:146`
- **Problem**: `mcpSourceResolver` only calls `gitrepo.FindRoot`. A markdown folder source that is
  not inside a git repository returns `ok = false`. `explainSource` then replies `kind: folder`,
  `scope: personal`, `rule: no match` (`internal/mcpserver/explain.go:181`), and never reaches the
  `scope_folders` branch of `store.ExplainScopeSource` (`internal/store/scope.go:1004`). A folder
  that the bundle marks team (`folder <n>`) is reported as personal under the ceiling `all`, and as
  `hidden` under the ceiling `team`. data-model.md lists `kind: folder` and `rule: folder <n>` for
  this reply, and FR-026 accepts "a local path". This fails closed, so no leak, but the answer is
  wrong. No test covers a folder path through the real resolver.
- **Recommendation**: When `FindRoot` fails, return the redacted cleaned path as `root` with an
  empty origin and `ok = true`, so the store looks it up in `scope_folders`. Consider a lookup for
  a path inside a stored folder root (the recompute uses `insidePath`). Add a test in
  `internal/app/mcp_scope_wiring_test.go` or the US4 e2e test for a team folder path.

### [INFO] Docs still say "twelve tools"; T048 covers only prd.md

- **Category**: Spec compliance
- **File**: `docs/design/architecture.md:42`, `docs/prd.md:80`
- **Problem**: FR-030 makes the tool list fourteen tools. `docs/prd.md:80` (FR-50) and
  `docs/design/architecture.md:42` still list twelve tools. T048 names `docs/prd.md` FR-50 only;
  `architecture.md` is in no task. Phase 6 is not the owner of docs, so this is not a phase defect.
- **Recommendation**: Fix both lines in T048 (Phase 8). Add `docs/design/architecture.md:42` to
  the T048 scope, so T049 (docs vs tests) does not miss it.

### [INFO] The not-indexed reply has no note that the daemon has not seen the source

- **Category**: Spec compliance
- **File**: `internal/mcpserver/explain.go:199`
- **Problem**: research R9 says a not-indexed source shows the live match "with a note that the
  daemon has not seen it". The reply has `indexed: false`, but the text line is the same as for an
  indexed source.
- **Recommendation**: Add a short fixed note to the text when `indexed` is false, or accept
  `indexed: false` as the note and update R9.

### [INFO] Possible: root compare is exact, the recompute compare ignores case on Windows

- **Category**: Correctness
- **File**: `internal/store/scope.go:990`
- **Problem**: possible. `ExplainScopeSource` finds a repository by `root_path = ?`. The resolver
  root comes from `filepath.Abs` of the user input, so on Windows its case follows the input. The
  recompute uses `sameRoot` (case-insensitive on Windows). A path with other letter case misses the
  stored row. A repo with an origin still matches by origin. The bundle repository without a
  pattern match then gets the live match and shows `personal` (decision 3: the matcher cannot say
  `bundle repository`). This fails closed.
- **Recommendation**: Compare with `root_path = ? COLLATE NOCASE` on Windows, or normalize the
  case of the resolved root the same way as the collector stores it.

### [INFO] Possible: origin lookup picks any row when two repositories share an origin

- **Category**: Correctness
- **File**: `internal/store/scope.go:1015`
- **Problem**: possible. `SELECT ... FROM scope_repos WHERE origin = ?` with `QueryRow` takes an
  arbitrary row. Two clones or worktrees of one origin can have different stored scopes (for
  example `root masked` personal and `pattern <p>` team). A URL explain then gives an answer that
  depends on row order. Not a leak: a personal row gives `hidden` under the ceiling `team`.
- **Recommendation**: Add `ORDER BY scope = 'team' DESC, id` (or the strictest first, to fail
  closed) so the answer is stable, and state the rule in the doc comment.

### [INFO] The wiring test checks only that the options are not nil

- **Category**: Test quality
- **File**: `internal/app/mcp_scope_wiring_test.go:19`
- **Problem**: `ScopeSourceWired()` proves the three options are set, not that the URL input and
  the live matcher reach the real functions. The US4 e2e test covers the path input through the
  real resolver, but no app-level test calls `explain_scope` with `url` or with a not-indexed
  path. A swap of `mcpOriginNormalizer` for another non-nil function would still pass.
- **Recommendation**: In the e2e test, add one `explain_scope` call with the team URL and one with
  a not-indexed team-pattern path under the profile, and assert `scope: team`.

### [INFO] Exported test hook on Server

- **Category**: Maintainability
- **File**: `internal/mcpserver/server.go:233`
- **Problem**: `Server.ScopeSourceWired()` is a public method only for one test in `internal/app`.
  It is read-only and holds no data, so the risk is low. It still grows the public API of the
  package for a test.
- **Recommendation**: Accept it (the cross-package test needs it, and an `export_test.go` cannot
  cross packages). Mark it in the doc comment as a test hook, or replace it with a behavior test
  (see the finding above) and remove it.

## Orchestrator decisions (judged)

1. MCP usage log = usage posts to the daemon, failure reports, server log lines and stderr.
   Accepted. `TestScopeLeakUsageRecord` (`internal/mcpserver/scope_leak_test.go:323`) checks all
   four for personal ids and strings.
2. One hidden reply under the ceiling `team`. Accepted. `hiddenResult` is the only path for a
   personal source, a personal card, a missing card, an unresolved path or URL and the team-only
   `HideAll` case; it holds only `effective_scope`, `kind`, `message`. The e2e test checks the exact
   key set. Missing and personal cards run the same single query, so the timing is the same; an
   unresolved path skips one indexed SQLite lookup, which is not a useful signal over stdio.
3. Stored reason wins; the live matcher only answers for not-indexed sources and gets only an
   origin. Accepted, it matches R9. See the root-case INFO for the one side effect.
4. A nil resolver, normalizer or matcher fails closed (`personal`, `no match`). Accepted
   (`explain.go:171-181`, `explain.go:221`).
5. `Server.ScopeSourceWired()`. Accepted with the INFO above.
6. "twelve tools" in docs. Owner: T048 (Phase 8). Add `docs/design/architecture.md:42` to its scope.

## Positives

- Input validation runs before any store access: exactly one of `path`, `url`, `card_id`; 1-1024
  runes; `card_id` through `checkID`; `limit` 1-200 with default 50; `kind` repo or folder.
- The scope ceiling rule is shared: both tools use `resolveScope`/`effectiveScope`, so a request
  for `personal` under the ceiling `team` gets the fixed ceiling error, and `all` becomes `team`.
- `list_sources` filters rows and `total` in SQL by the effective scope, and the item and card
  counts use the same filter, so no personal count reaches a team client (FR-028).
- Constant SQL with positional arguments (`?1`, `?2`, `?3`); no string concatenation (G202).
- The resolver and normalizer redact roots and origins the same way as the recompute before the
  compare, so no unredacted value is compared or returned.
- The leak test calls all fourteen tools with scope variants and personal ids, and compares the
  replies of `team`, `all` and default to catch count leaks.
- The US4 e2e test goes through config → collector → carder → recompute → `newMCPCommandServer`
  with the real profile flag, and has controls (team path, server without a profile).
- Tests use `os.MkdirTemp("", "kb")` for the config path and no fixed ports or real LLMs.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/034-scope-mcp-profiles/reviews/phase-6-workflow-kit-review.md
