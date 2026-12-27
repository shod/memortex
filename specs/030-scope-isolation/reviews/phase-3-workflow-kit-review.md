# Code Review: Phase 3 (User Story 1, MVP) — T015–T025

**Date**: 2026-11-27
**Feature**: specs/030-scope-isolation
**Scope**: git diff 030-scope-isolation...HEAD (branch phase/3-030-scope-isolation, 11 commits)
**Files reviewed**: 31
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 0 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 2 |
| Performance | 0 | 1 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **1** | **5** |

## Must fix (CRITICAL)

1. A later pass overwrites `items.repo_id`, and a cwd change inside a session is ignored. A session can become `team` after it worked in a personal repository — `internal/store/scope.go:145`, `internal/collector/claudecode/scope.go:52`

## Findings

### [CRITICAL] The session repository follows only the first cwd of each pass, and a later pass overwrites it (fail open)

- **Category**: Spec compliance (FR-014, FR-015, fail-closed principle of G-6)
- **File**: `internal/store/scope.go:145`, `internal/collector/claudecode/scope.go:52`
- **Problem**: `collectScopeFacts` takes the root of the first event with a `cwd` in `read.events`.
  In an incremental pass, `read.events` holds only the new tail of the file. `applyRepoFactsTx`
  then runs `UPDATE items SET repo_id = ?` with that root. The old `repo_id` is dropped and is not
  added to `item_repos`. The `cwd` of later events in the same pass is not checked at all.
  Claude Code writes the current `cwd` on every line, and it changes after a `cd` in Bash.
  Example: pass 1 runs with `cwd` in personal repository P (only Bash or chat, no file tool calls).
  Pass 2 starts with `cwd` in team repository T. `repo_id` becomes T, `item_repos` has no P row,
  and the next recompute makes the item, all its segments (also the pass 1 segments about P) and its
  cards `team`. The reverse case also fails open: a session that starts in T and moves to P, or
  moves outside any repository, stays `team`, but FR-015 says a working folder outside a
  repository gives `personal`. A wrong `team` mark is the failure that the feature must prevent.
  No test covers a second pass with a different `cwd` or a `cwd` change inside one pass.
- **Recommendation**: Treat every distinct event `cwd` like a touched path. Its root goes to
  `TouchedRoots`, and a `cwd` outside a repository sets `TouchedOutside`. In the store, set
  `repo_id` only when it is NULL (the first working folder of the session), or add the old
  `repo_id` to `item_repos` before you change it. Add a collector test (cwd change inside one pass)
  and a store test (second update with a different `RepoRoot` keeps the first repository as a
  source).

### [WARNING] The collector wakes a full scope recompute after every pass of a session in a repository

- **Category**: Performance
- **File**: `internal/collector/claudecode/process.go:170`
- **Problem**: T024 says that the collector calls `Wake()` "after a file update that adds new
  repository roots". The code calls `OnRepoFacts` when `upd.RepoRoot != ""` or `TouchedRoots` is
  not empty. That is true for almost every pass of every session in a repository, also when all
  roots are already known. Each wake runs one full recompute: it reads `.git/config` of every
  known repository and runs `ApplyScope` (`internal/store/scope.go:261`). `ApplyScope` scans all
  items, segments, cards, entities and links with correlated subqueries in one writer transaction.
  While a session is active, the collector runs many passes, so the daemon runs this full write
  transaction again and again and competes with the collector and the carder for the single
  writer. The test `TestOnRepoFactsCalledOnlyWithRoots` checks only "with roots / without roots".
- **Recommendation**: Let `ApplyFileUpdate` report whether it inserted a new `scope_repos` row or a
  new `item_repos` row (for example `FileUpdateResult.NewRepoFacts`). Call `OnRepoFacts` only in
  that case. Add a test: a second pass in the same repository does not call it.

### [INFO] Possible: an item stays `team` between a new personal fact and the next recompute

- **Category**: Correctness
- **File**: `internal/store/scope.go:139`
- **Problem**: `applyRepoFactsTx` adds a touched personal repository or sets `touched_outside = 1`,
  but it does not demote the item. The item keeps `team` until the runner applies the recompute.
  A card that `ApplyCardResult` stores in this window takes `team` from the item
  (`internal/store/cardresult.go:310`), and a team search returns it. The wake makes the window
  short, but it is not zero, and a recompute that fails (`scope.failed`) keeps it open until the
  next cycle. data-model.md does not require an insert-time demotion, so this is not a spec
  violation.
- **Recommendation**: In `applyRepoFactsTx`, when the update sets `touched_outside`, links a repository
  whose scope is not `team`, or changes `repo_id`, set the item, its segments and its cards to
  `personal` in the same transaction. Demotion is always safe. Only the recompute raises a scope.

### [INFO] Possible: one source can get more than one history record per change

- **Category**: Correctness (SC-005, Phase 6 area)
- **File**: `internal/store/scope.go:123`, `internal/app/scope.go:210`
- **Problem**: `scope_repos.root_path` is unique by exact text. On Windows, `C:\Projects\x` and
  `c:\Projects\x` (a `cwd` and a tool path can differ in case) give two rows for one repository.
  A worktree root and its main root also give two rows with the same origin. A change of the
  allowlist then writes one `scope_changes` row and one log line per row, all with the same
  `source_key` (the origin). SC-005 asks for exactly one record per scope change of a source.
- **Recommendation**: Keep this in mind for the history tasks of Phase 6. Normalize the root key
  (clean path; lower case on Windows) before the upsert, or write the change history once per
  `source_key`.

### [INFO] `redact.Secrets()` is also used for the bundle path, not only for roots and origins

- **Category**: Security
- **File**: `internal/app/scope.go:184`
- **Problem**: The user decision limits `redact.Secrets()` (no `high_entropy`) to repository roots
  and origins. `computeScope` also uses it for `BundlePath`, which goes to `scope_state.bundle_path`
  and later to `status`. This is a reasonable choice (it is a path that must stay readable), but it
  is outside the agreed decision. All other collected text in the diff uses the full redactor:
  problem messages (`internal/app/scope.go:189`, `:193`) and the log reason (`:216`). Roots and
  origins use `Secrets()` in `internal/collector/claudecode/scope.go:110` and
  `internal/app/scope.go:236`, as agreed.
- **Recommendation**: Confirm the use for `BundlePath` with the user and note it in research.md or
  plan.md, or switch it to `redact.Default()`.

### [INFO] No test checks that a token in a repository root path is masked and then fails closed

- **Category**: Security / Test quality
- **File**: `internal/collector/claudecode/scope_test.go:196`
- **Problem**: `TestScopeRedactsRootsAndOrigins` seeds a token only in the origin. Origins are
  already safe twice: `NormalizeOrigin` drops the user part, and `Secrets()` masks the rest. No
  test seeds a token in a root path (for example a folder named after a `ghp_…` token). The
  expected behavior is that the stored `root_path` is masked, the runner cannot `os.Stat` it, and
  the repository gets `root missing` / `personal` (`internal/app/scope.go:232`). The code does
  this, but no test locks it.
- **Recommendation**: Add one collector case with a token in the root path (assert that
  `RepoRoot` and `TouchedRoots[].Root` do not contain it) and one runner case (a masked root gives
  `root missing`).

### [INFO] The control-set test does not exercise the allowlist pattern

- **Category**: Test quality
- **File**: `internal/app/scope_controlset_test.go:102`
- **Problem**: The bundle folder is inside the team repository, so `team-kb` becomes `team` with
  the reason `bundle repository` (FR-012). The pattern `github.com/acme/team-kb` in `sources.yaml`
  (line 108) never decides anything. The end-to-end test of SC-001 / NFR-09 passes also when the
  pattern match is broken. `TestScopeRunnerTargets` covers the pattern at unit level, so the gap is
  only in the end-to-end test.
- **Recommendation**: Put the bundle in a separate folder (or a third repository) and keep the
  allowlist pattern as the only way to `team`. Optionally add a session outside any repository to
  the control set.

## Positives

- The search filter sits inside the `hits` CTE before the BM25 limit (research R11), and
  `TestScopeFilterBeforeLimit` proves it. `Search` rejects an unknown scope with `ErrInvalidScope`
  before any query, and the CLI gives the exact contract error text.
- The runner fails closed in every branch of `repoTarget`: an invalid or missing bundle, a missing
  root and an unreadable origin all give `personal`. Every known repository gets a target in each
  cycle, so no row keeps an old `team` scope.
- Matching uses the origin read fresh from disk, not the stored (redacted) origin. Redaction
  therefore never turns a non-matching origin into a match.
- Raw `cwd` and raw tool paths only go to the probe and are never stored or logged. A relative
  path without a `cwd` fails closed (`TouchedOutside`).
- Every link insert path (`UpsertCardLink`, auto links, verdict links, outcome links, imported and
  resolved links) uses one rule (`refreshLinkScope` / `linkScopeExpr`). Entity linking only
  demotes. `LinkCardEntity` now runs in a transaction.
- The repository probe is safe for concurrent use, has a short cache life, and has tests for
  worktree, submodule, broken config and token URLs. Every implementation task has its red tests
  in an earlier commit.

REVIEW_RESULT: critical=1 warning=1 info=5 report=specs/030-scope-isolation/reviews/phase-3-workflow-kit-review.md

## Resolution

Fixed on `phase/3-030-scope-isolation` before the merge (commit `fix(scope): ...`):

- **CRITICAL (working folder change across passes)**: fixed.
  - `collectScopeFacts` keeps the first `cwd` as `RepoRoot`. Every other distinct `cwd` of the
    pass is now a fact: inside a repository it joins `TouchedRoots`, outside any repository it
    sets `TouchedOutside`.
  - `applyRepoFactsTx` never replaces a stored `repo_id` (`WHERE repo_id IS NULL`) and always
    adds the `RepoRoot` repository to `item_repos`. A personal working-folder repository in any
    pass now keeps the session personal.
  - Tests: `TestScopeCwdChangeToOtherRepositoryIsTouched`,
    `TestScopeCwdChangeOutsideRepositoryIsOutside`, `TestApplyFileUpdateRepoChangeAcrossPasses`
    (personal then team, team then personal, team in both passes).
- **WARNING (wake on almost every pass)**: fixed. `store.FileUpdateResult.NewRepoFacts` is true
  only when a pass adds a new `item_repos` row, sets `repo_id` from NULL or sets
  `touched_outside`. The collector calls `OnRepoFacts` only then. Tests:
  `TestOnRepoFactsNotCalledWithoutNewFacts`, `TestApplyFileUpdateNewRepoFactsOnlyOnce`.
- **Found during the re-check (not in the report)**: `scopeRunner.Run` made a new 2-minute
  `clock.After` timer after every recompute, also after a Wake. Each pending timer holds a
  goroutine, so many wakes left many goroutines alive for 2 minutes. `TestIdleDaemonResources`
  failed with 20-26 goroutines (limit 19). Now only a fired timer gets a new one. Test:
  `TestScopeRunnerWakeKeepsTimer`. `qualityRunner` has the same loop shape; it gets few wakes,
  so it stays for a later change.
- **Info findings**: left for later (no change in this phase).

After the fixes: `golangci-lint fmt --diff` empty, `golangci-lint run ./...` 0 issues,
`go-arch-lint check` OK, `go test -p 2 ./...` all `ok`.
