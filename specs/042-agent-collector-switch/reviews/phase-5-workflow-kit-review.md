# Code Review: Phase 5

**Date**: 2026-12-03
**Feature**: specs/042-agent-collector-switch
**Scope**: git diff 042-agent-collector-switch...HEAD (tasks T018-T026)
**Files reviewed**: 26
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 3 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 1 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] GET /sources gives collectors_off counts in team-only mode without the allowlist check

- **Category**: Security
- **File**: `internal/api/handlers_read.go:443` (the answer is filled at lines 485-487; the same
  counts go to `GET /status` and `memortex status` from `internal/app/status.go:1106` and `:1182`)
- **Problem**: In team-only mode with an allowlist state that is not `ok`, feature 034 FR-025 hides
  all items. `GET /queue` and `GET /quality` call `hidesAll` and also give no counts.
  `GET /sources` does not call it, and the new block gives `sources`, `sessions`, `segments`,
  `cards` and `waiting` per off kind. `waiting` is a queue count that `GET /queue` hides in the same
  state. No test covers this state for the new block
  (`internal/api/hide_read_test.go:18` does not read `/sources`).
- **Severity reason**: The answer holds no item, id, title, path or project name. A team-only
  database holds team items only (034 FR-023). `GET /status` already gave `cards_total`, the queue
  counts and the scope item counts in this state before this phase, and `GET /sources` already gave
  source names and last sync counters. So this widens an existing exposure of totals; it does not
  open hidden content. It is therefore not rated CRITICAL. It still does not follow the rule "scope
  and access checks fail closed".
- **Recommendation**: Make a human decision. The fail-closed choice: when `hidesAll` is true,
  keep `disabled_by_config` and one `collectors_off` entry per off kind, with zero counts. Apply
  the same rule in `collectorsOffStatus`, so `GET /status`, `memortex status`, the TUI and the
  panel agree. Add a case to the team-only test. The older totals of `GET /status` and
  `GET /sources` are outside this phase; record them as a backlog item if they must be hidden too.

### [INFO] The status time format differs from the example in the contract

- **Category**: Spec compliance
- **File**: `specs/042-agent-collector-switch/contracts/outputs.md:41`
- **Problem**: The example shows `last sync 2026-12-01 10:00`. The command prints RFC 3339 UTC
  (`internal/app/status.go:1479-1484`), as it did before this feature for all sources. The code is
  correct: SC-005 needs an unchanged form with no switch, and a second format for off sources only
  would be inconsistent.
- **Recommendation**: Change the example to `last sync 2026-12-01T10:00:00Z`. Do not change the
  code.

### [INFO] The doctor collector check can still warn after one agent is switched off

- **Category**: Spec compliance
- **File**: `internal/doctor/checks.go:121`
- **Problem**: Possible. The check is SKIP only when `claude_code` and `codex` are both off, as the
  contract says. With only `claude_code` off and no Codex use, the newest segment can be an old
  Claude Code segment (`internal/store/newest_segment.go:24` takes all enabled source rows). After 7
  days the check warns "last session N days ago". The user who stopped to use an agent then sees a
  warning that the switch caused (FR-009, spec use case 3).
- **Recommendation**: Decide if this is acceptable. If not, leave the sources of off kinds out of
  the newest segment, or name the off kinds in the message.

### [INFO] Queue totals still include segments of off collectors

- **Category**: Spec compliance
- **File**: `internal/tui/status.go:187`
- **Problem**: Possible. `queue.pending` and `queue.failed`, and the failed list of `GET /queue`
  (`internal/store/apiread.go:261`), include segments of off kinds. The TUI can show "N failed" in
  the error color, and a pending count that never goes down, only because of an off collector.
  FR-004 keeps these rows, and FR-005 and the contract do not ask to filter the totals.
- **Recommendation**: No change is needed for this phase. Explain in the user guide (T027) that the
  queue totals include the waiting and failed segments of off collectors.

### [INFO] The counts error test does not reach the counts query

- **Category**: Test quality
- **File**: `internal/api/sources_off_test.go:148`
- **Problem**: `TestSourcesOffCountsError` closes the store. Then `ListSources`, the first call of
  the handler, fails. The error path of `CollectorCounts` is not run, so the test also passes when
  that path is wrong.
- **Recommendation**: Rename the test to match what it checks, or make only the counts query fail.

## Open points that the caller asked about

### Scope leak of collectors_off in team-only mode

It is a real gap against the fail-closed rule, limited to totals. See the WARNING above.
`GET /status` and `memortex status` also give the new counts without the check.

### Time format of off sources

The code is right and the contract example is wrong. See the first INFO finding.

### FR-009: views that can still show a warning, failed or stalled state

No view in the FR-009 list (status command, local API, TUI, panel) shows a stored warning, a failed
last run or a backfill for an off source. Checked paths:

- `memortex status` and `GET /status`: `hideOffSource` clears the warnings, the backfill and the
  last status; `Status.Warnings` is built from the cleared lists.
- `GET /sources`: warnings, last status and error are cleared.
- Panel sources and summary pages: no state, error, warning or "Sync now" button for an off source.
- TUI: the warnings come from `GET /status`. The "syncing" set comes from events, and an off
  collector starts no sync.
- Tray: the warnings come from `GET /status` and from live events. An off collector raises no
  warning. The "syncing" state needs a last run with no finish time, and both run queries return
  finished runs only.
- Notifications: all callers of `RaiseWarning` for agent sources are inside the collector or its
  watcher, which do not run for an off kind.
- Doctor: the retention check of Claude Code and the collector check are SKIP as in the contract.

The two remaining edge cases are the second and third INFO findings (doctor with one agent off,
queue totals).

## Positives

- The count query is one constant statement with `json_each(?)`. Separate subqueries do not multiply
  segments and cards.
- Stored rows do not change. The US3 end-to-end test compares the full warning, run and file rows.
- The end-to-end test has a control step with Codex on, so the missing problems prove the effect of
  the switch.
- New JSON fields use `omitempty`, and tests compare the old form with no switch (SC-005).
- The new wiring (`OffKinds`, doctor switches) has tests through the real callers.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/042-agent-collector-switch/reviews/phase-5-workflow-kit-review.md
