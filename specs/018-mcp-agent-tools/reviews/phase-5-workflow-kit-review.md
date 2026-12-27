# Code Review: Phase 5

**Date**: 2026-11-11
**Feature**: specs/018-mcp-agent-tools
**Scope**: git diff 018-mcp-agent-tools...HEAD (Phase 5 = US3 `record_outcome`, tasks T028-T046)
**Files reviewed**: 36
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Known context, not findings: the store does not accept source kind `git` yet (feature 011).
`TestPerfSearchP95` and `TestSearchToolP95Latency` are timing tests. They can fail under load.
The unknown-tool error (FR-050) belongs to Phase 6 (T047).

The review did not run the tests. The skill allows only read commands.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 1 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **1** | **4** |

## Must fix (CRITICAL)

1. The outcome project slug is not trimmed and not lower-cased — `internal/outcome/build.go:134`

## Findings

### [CRITICAL] The outcome project slug is not trimmed and not lower-cased

- **Category**: Spec compliance
- **File**: `internal/outcome/build.go:134` (also `internal/outcome/hash.go:57`, `internal/store/outcome.go:85`)
- **Problem**: The data model says `project` is "trimmed and lower-cased like `ProjectFromCwd`".
  Research R4 says the hash uses the "lower-case project slug". The code does neither.
  `Validate` trims only for the check. `Build` passes the raw `in.Project` to the store.
  `ensureProjectTx` looks up `slug = ?` with exact case (the `slug` column has no `NOCASE`).
  So `"Stargazer"` or `" stargazer "` creates a second project with a bad slug.
  The outcome cards go to that project, not to `stargazer`.
  The hash only trims the project, so `"Stargazer"` and `"stargazer"` give two items.
  This breaks FR-044 (the same project must give a duplicate) and the project link of FR-043.
  No test covers a project with upper-case letters or spaces.
- **Recommendation**: Normalize the project once in `Recorder.Record` (trim and lower-case, the same
  rule as `ProjectFromCwd`), before `Mask`, `Hash` and `Build`. Add a recorder or e2e test:
  `"Stargazer"` and `" stargazer "` store into the existing `stargazer` project and the second
  call is a duplicate. Optional: use the same normalized slug in the MCP answer text
  (`internal/mcpserver/outcome.go:155` prints the raw input).

### [WARNING] The 503 answer gives the text "not available ()" with empty parentheses

- **Category**: Spec compliance
- **File**: `internal/app/mcpdaemon.go:99`
- **Problem**: When the API answers 503 `unavailable` (no outcome recorder), `mapDaemonError`
  makes `DaemonError{Code: "unavailable"}` with an empty `Reason`.
  `outcomeErrorText` (`internal/mcpserver/outcome.go:188`) then prints
  `the brain daemon API is not available (); check memortex status. The outcome was not saved`.
  The contract (`contracts/mcp-tools.md`, `record_outcome` errors) expects a reason in the
  parentheses. `TestMCPDaemonRecordOutcomeErrors` has no 503 case.
- **Recommendation**: Set a short fixed reason for an API error with code `unavailable`
  (for example `the outcome store is not ready`). Add a 503 case to the table test.

### [INFO] A source with the name "Agent outcomes" and another kind is reused

- **Category**: Correctness
- **File**: `internal/store/outcome.go:81`
- **Problem**: The upsert uses `ON CONFLICT(name)`. Possible problem: if the user already has
  a source named `Agent outcomes` of another kind (for example `manual`), outcomes go to that
  source. Its kind is not `outcome`, so `get_decisions` shows the wrong source kind.
- **Recommendation**: Look up the outcome source by `kind = 'outcome'`, or return an error when
  the found source has another kind.

### [INFO] One regular expression is compiled for each project entity

- **Category**: Performance
- **File**: `internal/store/outcome.go:211`
- **Problem**: `projectEntitiesInTextTx` reads all `tech` and `topic` entities of the project.
  Then `containsWholeWord` compiles one regexp per entity, inside the write transaction.
  Possible problem: a large project has hundreds of entities, and this makes the write slower.
- **Recommendation**: Tokenize the outcome text once and check entity names against the token set,
  or keep the regexp but measure the time on a large fixture.

### [INFO] The "object or plain string" decoding exists in three places

- **Category**: Maintainability
- **File**: `internal/outcome/validate.go:65` (also `internal/apiproto/types.go`, `internal/mcpserver/outcome.go:itemFields`)
- **Problem**: The same rule is written three times. The architecture rules explain part of this.
  But `outcome.Decision/Rejected/Problem.UnmarshalJSON` have no production caller: the daemon
  builds `outcome.Input` from `apiproto` types. Only tests use them.
- **Recommendation**: Keep it if the tests need JSON fixtures, but add a comment that says why.
  Or decode the fixtures through `apiproto` types and remove the unused methods.

### [INFO] Wrong `@spec` tags on the record_outcome tool

- **Category**: Maintainability
- **File**: `internal/mcpserver/outcome.go:133` and `internal/mcpserver/outcome.go:173`
- **Problem**: `recordOutcomeTool` and `outcomeErrorText` carry `@spec FR-045`. FR-045 is about
  links to session cards. The error texts implement FR-047.
- **Recommendation**: Change the tags to `FR-047` (and `FR-046` for the answer ids).

## Positives

- The MCP process never opens the store for writes. `record_outcome` is registered without `bind`
  and goes through the `Daemon` interface (FR-041, constitution IV).
- Validation lives in one place (`outcome.Validate`, R3), with table tests and sorted field names.
- Masking runs before the hash, the store and the events. A recorder test checks 0 secrets in
  `cards`, `items` and `entities` (SC-004).
- `RecordOutcome` is one transaction. `ON CONFLICT (source_id, external_id) DO NOTHING` makes the
  duplicate check atomic. Tests cover parallel calls and rollback.
- The 256 KiB body limit applies only to `POST /outcomes` and has tests for 413 and 100 KiB.
- The daemon adapter runs `Discover` on each call and maps Windows `WSAECONNREFUSED`. The e2e test
  uses a free port and checks the not-running text after the daemon stops.
- The API log and the event code never write outcome text.

## Fix round

- CRITICAL (project slug): `Recorder.Record` now trims and lower-cases the project before Validate, Mask, Hash and Build (`internal/outcome/recorder.go`). `Hash` also lower-cases the project (`internal/outcome/hash.go`). New tests: `TestRecordProjectNormalized` (`recorder_test.go`) and `TestHashProjectCaseAndSpace` (`hash_test.go`).
- WARNING (503 text): `mapDaemonError` sets the reason "the daemon answered 503" for the `unavailable` code (`internal/app/mcpdaemon.go`). New 503 case in `internal/app/mcpdaemon_test.go`.
- INFO (source kind): the source upsert now returns `kind`. The store returns an error if it is not `outcome` (`internal/store/outcome.go`). New test `TestRecordOutcomeRejectsForeignSourceKind`.
- INFO (regexp per entity): `containsWholeWord` now uses a plain string search with letter, digit and underscore boundaries. No regexp is compiled (`internal/store/outcome.go`). New test `TestContainsWholeWord`.
- INFO (three "object or plain string" parsers): not changed. The review asked for no change.
- INFO (`@spec` tags): changed to FR-046 on `recordOutcomeTool` and FR-047 on `outcomeErrorText` (`internal/mcpserver/outcome.go`).

REVIEW_RESULT: critical=1 warning=1 info=4 report=specs/018-mcp-agent-tools/reviews/phase-5-workflow-kit-review.md
