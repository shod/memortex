# Code Review: Phase 2

**Date**: 2026-11-14
**Feature**: specs/020-brain-sync
**Scope**: git diff 020-brain-sync...HEAD (T003–T017, 15 commits, 93 files)
**Files reviewed**: 93
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Known and accepted (not reported): the `.go-arch-lint.yml` `export`/`brainsync` entries marked
"needs human approval"; flaky p95 perf tests under parallel `go test ./...`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 5 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **9** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Test uid generators make strings that are not valid ULIDs

- **Category**: Test quality
- **File**: `internal/store/storetest/storetest.go:41` (same in `internal/store/testinstance_test.go:20`)
- **Problem**: `storetest.WithInstance` makes uids like `01J000000000000000UID00001`. `U` and `I` are not in
  the Crockford alphabet, so `brainsync.ValidULID` rejects them. After 99,999 uids the `%05d` counter
  gives 27 characters. Data-model "Validation rules" require 26 Crockford characters for `uid`. Phase 3
  tests that export cards from a `storetest.New` store and parse them with `ParseCardNote` (T020/T024/T027)
  will fail validation for a reason that has nothing to do with the code under test. Every store made by
  `storetest.New` also shares one `InstanceID`, so two such stores cannot act as two instances.
- **Recommendation**: Make test uids valid Crockford strings (for example a fixed prefix plus a
  zero-padded base32 counter, fixed width of 26), or use `brainsync.NewULIDNow` where the package graph
  allows it. Add an assertion that test uids pass `ValidULID`. Consider a `WithInstanceID(id)` variant for
  two-instance tests.

### [INFO] No test that UpdateCard keeps uid and origin

- **Category**: Test quality
- **File**: `internal/store/cards.go:295`
- **Problem**: T011 says "`UpdateCard` never changes `uid` or `origin`". The code is correct (the
  UPDATE does not name these columns), but no test in `identity_test.go` or `cardresult_test.go` locks
  this in. A later refactor that reuses `insertCardArgs` in `UpdateCard` would pass all tests.
- **Recommendation**: Add a test: create a card, call `UpdateCard` with a changed `UID`/`Origin` in the
  struct, read it back, and assert the stored uid and origin did not change.

### [INFO] Phase 2 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/020-brain-sync/tasks.md:46`
- **Problem**: T003–T017 still show `- [ ]` (lines 46–60), but all 15 tasks have commits. Phase 1 tasks
  are marked `[x]`.
- **Recommendation**: Mark T003–T017 as `[x]` when the phase merges (if phase-runner does not do it).

### [INFO] Config key position lookup is not scoped to the table

- **Category**: Correctness
- **File**: `internal/config/config.go:363` (also `:354`)
- **Problem**: Possible. `keyPosition(data, "dir")` and `fail("name", ...)` return the first line that
  starts with `dir =` / `name =` in any table. Today no other table has these keys, so the line is right.
  A future `[x] dir = ...` or `name = ...` key placed above `[sync]` / `[instance]` would give a wrong
  line and column in the error. The `name` error text also starts with `name:` instead of `instance.name:`.
- **Recommendation**: Look up the key after the `[sync]` / `[instance]` header line, and use
  the full key name in the message prefix.

### [INFO] instance.json is renamed into place without fsync

- **Category**: Correctness
- **File**: `internal/brainsync/instance.go:91`
- **Problem**: Possible. The temp file is closed and renamed without `Sync()`. After a power loss the
  renamed file can be empty. `LoadOrCreateInstance` then fails with a parse error and the daemon does not
  start (by design it never makes a new id silently), so the user must repair the file by hand.
- **Recommendation**: Call `tmp.Sync()` before `Close()`. This makes the "created once" promise hold
  across a crash.

### [INFO] Duplicate frontmatter keys are accepted silently

- **Category**: Correctness
- **File**: `internal/brainsync/frontmatter.go:162`
- **Problem**: Possible. The parser is strict for every other unexpected input, but a second `origin:` or
  `uid:` line silently replaces the first one. The 010 writer never writes duplicates, so a duplicate is
  a sign of a damaged or hand-edited note from another machine.
- **Recommendation**: Return an error for a repeated key (it becomes `bad_frontmatter` in T027).

### [INFO] A UTF-8 BOM before the opening --- line fails the parse

- **Category**: Correctness
- **File**: `internal/brainsync/frontmatter.go:112`
- **Problem**: Possible. Some Windows editors add a BOM when a user opens and saves a note in the sync
  folder. The note then gives `frontmatter block not found` and is reported as bad. Constitution X asks for
  Windows-tolerant parsing.
- **Recommendation**: Decide on purpose: strip a leading `EF BB BF` before the first line, or keep the
  strict rule and add a test case that documents it. Note that the body hash (`body_sha256`) does not
  cover the BOM, so stripping it is safe.

### [INFO] Import filter lists are not cleaned

- **Category**: Correctness
- **File**: `internal/config/config.go:359`
- **Problem**: Possible. `import_projects = [""]` or `["  acme-b2c "]` is taken as written. A blank entry
  makes the list non-empty, so (per contract `sync-config.md`) cards without a project are excluded and no
  project matches `""`. The user gets no error.
- **Recommendation**: Trim entries and drop blanks (as `checkWorktreeRoots` does), or report a blank
  entry as a config error with line and column.

### [INFO] batchIdentitiesTx comment does not match the code

- **Category**: Maintainability
- **File**: `internal/store/cardresult.go:141`
- **Problem**: The comment says "A card without a uid or an origin is skipped". The code does not skip
  it: it keeps an entry with empty strings (`COALESCE(..., '')`). The result is correct, because
  `assignIdentity` fills empty values, but the comment misleads.
- **Recommendation**: Change the comment to "keeps its place with empty values, so the new card gets a
  new identity".

### [INFO] Query-plan workaround in agentread.go is outside the task list

- **Category**: Maintainability
- **File**: `internal/store/agentread.go:196`
- **Problem**: The `+c.namespace` change (planner hint after migration 0005) is not in any Phase 2 task.
  The explaining note sits between `DecisionRow` and `decisionFrom`, after four of the queries it
  explains (`ProjectSummary`, `projectTechnologies`).
- **Recommendation**: Move the note to the top of `ProjectSummary` (or to a shared constant), and mention
  the change in the T007 commit context or in `research.md`, so the reason survives.

## Positives

- Strict test-first order: each implementation commit follows a red test commit with a stub.
- `EnsureCardIdentity` runs in one transaction inside the writer `Open`, and a failure fails the open, as
  T009 asks. It is a no-op for `ReadOnly` stores.
- Uid reuse on re-carding reads old identities in `seq` order inside the same transaction as the delete,
  so the `(origin, uid)` unique index never conflicts.
- Migration 0005 matches data-model.md column by column; the v4→v5 test checks the backup file and that
  the backup holds the pre-upgrade state.
- `IsCloudPlaceholder` on Windows reads attributes only and never opens the file; both platforms have tests.
- The frontmatter parser is strict, CRLF-tolerant, and has a round-trip test against `obsidian.RenderCard`.
- `LoadOrCreateInstance` refuses a bad file and never makes a new id silently; instance creation runs
  under the single-instance lock in both writer paths (`run`, `backfill-projects`).

REVIEW_RESULT: critical=0 warning=1 info=9 report=specs/020-brain-sync/reviews/phase-2-workflow-kit-review.md
