# Code Review: Phase 4

**Date**: 2026-12-03
**Feature**: specs/042-agent-collector-switch
**Scope**: git diff 042-agent-collector-switch...HEAD (commit 5233e42)
**Files reviewed**: 1
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Verification

The two tests of the new file pass on the unchanged code
(`go test -p 1 -run 'TestUS2' ./internal/app`).

To prove that they can fail, the reviewer ran them with temporary changes of the production code.
The changed copies were outside the repository (`go test -overlay`).

| Temporary change | Result |
|---|---|
| The carder gets no skipped kinds (`internal/app/carder.go`) | `TestUS2DataStaysAndCollectionContinues` fails: segments and cards change in run 2, and session text goes to the provider |
| The scheduler gets no off kinds (`internal/app/run.go`) | `TestUS2DataStaysAndCollectionContinues` fails: files, items, segments, sync runs and warnings change in run 2 |
| The codex default source is created also when the switch is off (`internal/app/run.go`) | `TestUS2FreshDatabaseCreatesCodexSourceLater` fails |

## Coverage of T016

| Item of T016 | Proof in `internal/app/collectorswitch_us2_e2e_test.go` |
|---|---|
| Run 1 collects fixtures and makes cards | Lines 128-175 |
| Run 2 keeps sources, items, segments, cards, sync runs and warnings equal | `us2Snapshot` and `us2CheckUnchanged`, line 190; each table must hold rows before the run |
| The same after the session files are deleted | Lines 193-211. The test deletes the originals, which the saved read positions point to, and keeps a copy aside |
| Search, MCP `search` and the Obsidian export return the cards (SC-003) | `us2CheckCardsReturned`; the export folder is configured only in the off runs and removed between them |
| Run 3 adds only the new data, with no duplicate | `us2CheckOnlyNewData` |
| Run 3 sends the waiting segments to the fake provider (SC-004) | Lines 222-244 |
| A source row with `enabled = 0` stays off with the switch on (FR-012) | `us2CheckDisabledRowStaysOff` |
| Fresh database: no codex row while off, default row and sessions after the switch is on | `TestUS2FreshDatabaseCreatesCodexSourceLater` |

## Findings

### [WARNING] The "no defect" result of T017 is not recorded in a commit body

- **Category**: Spec compliance
- **File**: `specs/042-agent-collector-switch/tasks.md:98`
- **Problem**: T017 says: when T016 passes with no change, record this in the commit body. The only commit of the phase (5233e42) has a subject and an attribution line, and no such record. This is possible to be a timing matter, if the phase runner has not yet closed T017.
- **Recommendation**: Write in the body of the T017 commit or of the phase merge commit that T016 found no defect and that no production code changed.

### [INFO] The snapshot compares only some columns of the stored rows

- **Category**: Test quality
- **File**: `internal/app/collectorswitch_us2_e2e_test.go:574`
- **Problem**: T016 asks for equal counts, and the test is stronger than that. But FR-005 also says that no stored data changes. `us2RunQuery` reads only `id` and `source_id`, so a changed status, finish time or counter of an old sync run passes. `us2CardQuery` does not read `summary`, `body` fields or `scope`. `us2SegmentQuery` does not read `text` or `scope`.
- **Recommendation**: Add the remaining columns to the queries, at least the status, times, counters and error of `sync_runs`.

### [INFO] Run 3 does not check that the old carded segments stay carded

- **Category**: Test quality
- **File**: `internal/app/collectorswitch_us2_e2e_test.go:245`
- **Problem**: Possible weak check. `us2SegmentIdentityQuery` leaves out `status`. If a start with the switch on put old carded segments back into the queue, the run could stop before the carder takes them. Then the "0 provider calls" check and the card comparison would still pass.
- **Recommendation**: Before run 3, keep the ids of the carded segments. After run 3, check that each of them still has the status `carded` and the same `batch_id`.

### [INFO] The test does not assert one card for each agent

- **Category**: Test quality
- **File**: `internal/app/collectorswitch_us2_e2e_test.go:163`
- **Problem**: The message says "want a card of each agent", but the check is only `len(cards) < 2`. `us1ItemDone` also accepts a `failed` or `skipped` segment. Two cards of one agent would pass, and SC-003 would then not be proved for the other agent.
- **Recommendation**: Select the source kind with each card and require at least one card of `claude_code` and one of `codex`.

### [INFO] `us2Dump` and `us2Texts` do the same work

- **Category**: Maintainability
- **File**: `internal/app/collectorswitch_us2_e2e_test.go:789`
- **Problem**: Both functions run a query with one text column and return the rows. The only difference is the `args` parameter.
- **Recommendation**: Remove `us2Dump` and use `us2Texts` for both cases.

## Positives

- The test goes through the real path: config file, daemon, store, API, MCP and export.
- The negative checks are protected against an idle daemon: a Markdown heartbeat proves that the scheduler and the carder work. The waiting note is older than the agent segments, so a carder that does not skip the agents takes them first.
- `us2CheckUnchanged` fails when a table is empty before the run, so an equal result has a meaning.
- The test follows the project test rules: fake provider, missing claude command, free loopback port, short temp dir, UTC time and `perfslack` limits.
- The phase changes no production code, as T017 requires when T016 finds no defect.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/042-agent-collector-switch/reviews/phase-4-workflow-kit-review.md
