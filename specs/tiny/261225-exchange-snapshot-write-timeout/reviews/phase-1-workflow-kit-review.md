# Code Review: Phase 1

**Date**: 2026-12-26
**Feature**: specs/tiny/261225-exchange-snapshot-write-timeout
**Scope**: git diff fix/exchange-snapshot-write-timeout...HEAD
**Files reviewed**: 11
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 1 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The exchange without an export filter reads the links slower than before

- **Category**: Performance
- **File**: `internal/store/export.go:137` (query at `internal/store/export.go:302`)
- **Problem**: `OwnOnly` alone also selects `selectedCardLinksQuery`. `runExchange` always sets
  `OwnOnly`, so an instance without an export filter passes the IDs of all own cards. When most
  cards are own cards, the first part reads every link by primary key, and the second part reads
  the full `idx_card_links_dst` index again and drops every row with `NOT IN`. A scratch
  measurement with the same schema and both query texts (C SQLite 3.50.4, 40,000 cards,
  1,280,000 links, all cards selected) gave 3.4 s for the old full query and 4.7 s for the new
  query, about 35 % slower. The Go driver was not measured for this case: the speed test logs
  the no-filter time (3.09 s for 330,000 links) but has no baseline and no limit for it. The
  spec (requirement 3) asks for this path, so this is not a spec violation. It makes the
  default configuration of issue #109 slower, not faster.
- **Recommendation**: Use the selected-card queries only when the selected set is clearly smaller
  than the card table (for example a filter is set, or the store holds foreign cards). Otherwise
  keep `allCardLinksQuery`. Add a speed check that compares the `OwnOnly` snapshot without a
  filter with the full read. This needs a decision, because it changes requirement 3.

### [INFO] A client timeout shows as `canceled` in the daemon log, not as `timeout`

- **Category**: Correctness
- **File**: `internal/api/handlers_control.go:86`
- **Problem**: Possible confusion for issue #110. When the client stops after its own timeout,
  the server request context ends with `context.Canceled`. The log then holds
  `error_class=canceled`. The class `timeout` appears only for a deadline that the daemon sets.
  The mapping is the one that requirement 5 defines, so the code is correct.
- **Recommendation**: Write this meaning of `canceled` in the comment of `errClass` or in the
  troubleshooting docs. No code change is necessary.

### [INFO] All tasks are still `[ ]` in tasks.md

- **Category**: Spec compliance
- **File**: `specs/tiny/261225-exchange-snapshot-write-timeout/tasks.md:7`
- **Problem**: The branch has one commit for each task T001 to T006, but `tasks.md` shows no
  task as done. The spec section "Done When" asks for `[x]` on all tasks.
- **Recommendation**: Mark the tasks as done before the merge, if phase-runner does not do it.

## Positives

- All six requirements have code and tests. The focused runs passed: `internal/store`
  (`TestExportSnapshot*`, `TestIsBusy`, `TestPerfExportSnapshotSmallFilter`), `internal/app`
  (`TestRunExchange*`, `TestExchangeFiles*`), `internal/api` (`TestErrClass`,
  `TestFailedOperationLogsErrorClass`), `pkg/apiclient` (`TestWrite*`). The full test suite was
  not run in this review.
- The filter is wired: `runExchange` passes both lists, and
  `TestRunExchangePassesExportFilterToSnapshot` fails when the caller drops either list. It has
  a control run that proves the poison row has an effect.
- `TestExchangeFilesSameWithAndWithoutStoreFilter` compares the written files with a reference
  run on the full snapshot, so requirement 4 has an end-to-end proof.
- The SQL text is constant and the IDs go in as one `json_each(?)` argument. The query plan uses
  the primary key for the source part and `idx_card_links_dst` for the destination part.
- The filtered snapshot is fast: 174 ms for one project of 100 on 10,000 cards and 330,000
  links, against a limit of 1 s scaled with `MEMORTEX_PERF_SLACK`.
- The log holds only `op`, `error_type` and `error_class`. The test checks the exact attribute
  set and that no error text is in the log. `IsBusy` uses the SQLite result code, not the text.
- The write timeout leaves the client timeout and a timeout of 0 unchanged. The MCP and CLI
  callers use `apiclient.New(ep)` and add no shorter deadline, so the 20 s reach the request.
- No migration changed, no fixed port, short temp dirs, no real external program in the tests.

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/tiny/261225-exchange-snapshot-write-timeout/reviews/phase-1-workflow-kit-review.md
