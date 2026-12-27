# Code Review: Phase 8

**Date**: 2026-12-02
**Feature**: specs/013-more-agent-collectors
**Scope**: git diff 013-more-agent-collectors...HEAD (User Story 6: Codex work is visible as Codex everywhere)
**Files reviewed**: 4
**Rules loaded**: memortex-review
**Rules not loaded**: none

The phase adds tests only: T035 (`TestBuildStatusCodexSourceNextToClaudeCode`), T036
(`TestBuildInputCodexSource`, the `codex` case of `TestSourceLabel`, `TestSourcesListCodex`).
T037 has no production change (research R16). The review also checked the downstream code for
special cases of the source kind, because FR-022 and FR-024 depend on generic handling.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Kind-specific code outside internal/collector

A search for `"claude_code"` / `'claude_code'` literals and kind comparisons outside
`internal/collector` found these places:

- `internal/store/scope.go:386` - `itemScopeExpr` gives the `team` scope only to items of kind
  `claude_code`, `markdown` and `case`. Codex items always stay `personal` (see WARNING 2).
- `internal/mcpserver/agenttools.go:342` - `sourceLabel` maps `claude_code` to `session`; other
  kinds stay as they are, so `codex` shows as `codex`. Correct for US6; the new test covers it.
- `internal/app/collectors.go:20` and `:334` - the default source row and the watcher switch;
  `codexKind` has its own case at `:336`. Correct.
- `internal/store/sources.go:31` and `internal/bundle/workflow_check.go:9` - allow lists of known
  kinds; both contain `codex`. Correct.
- `internal/app/search.go:295-310` and `internal/search/search.go:142-150` - the source of a search
  hit is filled only for markdown cards (see WARNING 1). This is not a `claude_code` literal, but it
  is a per-kind special case.

No kind map, icon map or kind filter exists in `internal/tui`, `internal/panel`, `internal/tray`,
`internal/api` or `internal/export`. They print the source name and the record kind as strings
(`internal/tui/card.go:533`, `internal/tui/status.go:474`, `internal/api/handlers_read.go:292`
and `:453`, `internal/export/obsidian/render.go:415` and `:510-514`,
`internal/mcpserver/format.go:238`). A `codex` source and its warnings therefore show in the TUI,
the panel and the exports in the same way as `claude-code`.

## Findings

### [WARNING] Search results and MCP search answers carry no source for agent cards (FR-024)

- **Category**: Spec compliance
- **File**: `internal/search/search.go:267`
- **Problem**: FR-024 and US6 scenario 2 say that a Codex card carries the `codex` source in
  search results, MCP tool answers, the local API and exports. `search.Result.SourceName`,
  `Path` and `Section` are filled from the markdown map only (`search.go:267-269`, comment at
  `:142-144`). `memortex search` (`internal/app/search.go:246` and `:301`) and the MCP search
  answer (`internal/mcpserver/tools.go:81`) therefore show no source for any agent card. A Codex
  card is not mislabeled as a Claude Code session, but it does not "carry the `codex` source" in
  search results either. The same was true for `claude_code` before this feature, so R16
  ("no change") missed this part of FR-024. No Phase 8 test covers search results or exports.
- **Recommendation**: Get a human decision. Option A: change FR-024 (and US6 scenario 2) to say
  that search hits do not name a source for agent cards, and that the card view (`get_card`,
  `/cards/{id}`, TUI, panel) and the export name it. Option B: add the source name of every card
  to `search.Result` and print it, then add a cheap test: one card of a `codex` source through
  `Searcher.Search` and `writeSearchJSON` must give `"source": "codex"`.

### [WARNING] Codex items never get the team scope

- **Category**: Correctness
- **File**: `internal/store/scope.go:386`
- **Problem**: `itemScopeExpr` gives `team` only when the source kind is `claude_code`,
  `markdown` or `case`. A Codex session in a team repository stays `personal` forever. This
  fails closed, so no data leaks. But the codex collector takes the team-only gate and the
  repository probe from the `claude_code` set "so both agents follow the same scope rules"
  (`internal/app/collectors.go:67-70`), and the scope runner wakes for Codex repository facts
  (`internal/app/team_only_wiring_test.go:180`). The scope rule itself does not follow. Codex
  cards will then be missing from team-scoped search, MCP answers and team exports, where Claude
  Code cards of the same repository appear. The spec does not mention this, and this phase does
  not change the file, so it needs a decision, not a quick fix.
- **Recommendation**: Decide if Codex items use the Claude Code team rule. If yes, add a new
  backlog item or task: extend the first `WHEN` to `IN ('claude_code', 'codex')` and add a test
  that a Codex item in a team repository with `touched_outside = 0` becomes `team`. If no, write
  the decision in `research.md` so the gap is intended.

### [WARNING] Codex sync counters are not asserted anywhere in the phase tests

- **Category**: Test quality
- **File**: `internal/api/overview_test.go:236`
- **Problem**: US6 scenario 1 and T035 say that the Codex source is listed "with its sync
  counters". `StatusReport.SourceStatus` (`internal/app/status.go:61-73`) has no counters, so
  T035 seeds `ItemsSeen`, `ItemsNew`, `SegmentsNew`, `ParseErrors` and others
  (`internal/app/status_test.go:1583-1590`) but cannot check them. The values only look
  checked. `/sources` does carry the counters in `LastSync` (`internal/apiproto/types.go:407-416`),
  but `TestSourcesListCodex` does not seed a sync run and does not check `LastSync`. A broken
  join of sync runs to a `codex` source would pass all Phase 8 tests.
- **Recommendation**: In `TestSourcesListCodex`, call the existing helper `e.syncRun` for the
  codex source and assert `LastSync.Status`, `ItemsNew`, `SegmentsNew` and `ParseErrors`. In
  T035, drop the counters that the status report cannot show, or note in the test comment that
  only last sync time and status reach the status report.

### [INFO] TestBuildInputCodexSource only echoes a hand-set field

- **Category**: Test quality
- **File**: `internal/carder/input_test.go:107`
- **Problem**: The test sets `bc.SourceKind = "codex"` and checks that `BuildInput` prints it
  (`internal/carder/input.go:39` writes the field as it is). The golden test already proves
  this. The real path that fills `SourceKind` from the source row is the queue query
  (`internal/store/queue.go:311`); no Phase 8 test runs it with a `codex` source. The query is
  generic, so the risk is low.
- **Recommendation**: Optional: add a store test that claims a batch of an item of a `codex`
  source and checks `bc.SourceKind == "codex"`, or seed the carder test from that store call.

### [INFO] Card view and export of a Codex card have no test

- **Category**: Test quality
- **File**: `internal/export/obsidian/render.go:415`
- **Problem**: The export (`render.go:415`, `:510-514`), MCP `get_card`
  (`internal/mcpserver/format.go:238`) and `/cards/{id}` (`internal/api/handlers_read.go:292`)
  print the source name generically, so a `codex` card shows `codex`. FR-024 names exports and
  MCP answers, but only `sourceLabel` of `get_decisions` has a `codex` case. The code is
  correct; the requirement is just not pinned by a test.
- **Recommendation**: Optional: one table case with `SourceName: "codex"` in an existing render
  or `get_card` test.

## Test hygiene

- No fixed ports, no real external programs, no real home folder in the new tests.
- All dates are built with `time.UTC`; the API env passes `time.UTC` as the location; time
  checks use `Equal`. Time zones are explicit.
- `statusConfig` and `newOverviewEnv` use `t.TempDir()`. No temp path goes through
  `internal/redact` in these tests (warning texts are fixed strings), so the short temp dir rule
  does not apply.
- The status test goes through the real path: a real store, `UpsertSource`, `StartSyncRun`,
  `FinishSyncRun`, `RaiseWarning`, then `BuildStatus`, `WriteJSON` and `WriteText`. The report is
  not hand-made. A real daemon run that shows the `codex` source in `BuildStatus` already exists
  (`internal/app/run_codex_backfill_test.go:141`).

## Positives

- The status test checks all three outputs (struct, JSON, text) and checks that the Codex warning
  is not attached to `claude_code`, both by position and by count. A wrong source join fails it.
- The `sourceLabel` case fails if someone maps all agent kinds to `session`, which is exactly the
  mislabel that US6 scenario 2 forbids.
- `TestSourcesListCodex` checks the source name on the warning DTO, which proves the warning is
  joined to the `codex` source row in the API.
- No production change was needed, which confirms that the downstream code (TUI, panel, API,
  export) has no `claude_code`-only filter or label map.

## Fixed after this review

Test-only commit by the phase runner, after this report:

- WARNING (no Phase 8 test checks the Codex sync counters): fixed. `TestSourcesListCodex` seeds a
  finished run and checks `LastSync` and its counters; `TestSyncResultCountersOfDialogFixture`
  checks the exact counters of a real codex sync; the daemon test reads the stored `sync_runs`.
- INFO (`TestBuildInputCodexSource` checks a field set by hand): fixed with
  `TestBatchContextCodexSource`, which runs the real queue query.
- INFO (no test pins `codex` in export, MCP `get_card` and `/cards/{id}`): `/cards/{id}` is now
  pinned by `TestCardByIDCodexSource`.

Found during the fix: in the daemon test the stored `segments_new` sum is 20 while 15 segments are
stored. The shared engine counts an open segment as new on each pass that rebuilds it
(`internal/collector/claudecode/build.go`), so the same holds for Claude Code. The test asserts
at least 15. A change to the engine counter is out of scope here (FR-026).

Not changed, left for a user decision:

- WARNING (search results and MCP search answers carry the source only for markdown cards): this is
  also true for Claude Code. Either FR-024 changes its wording, or the source name goes into every
  search result.
- WARNING (codex items never get the team scope): `itemScopeExpr` gives team scope only to the
  `claude_code`, `markdown` and `case` kinds. It fails closed, so nothing leaks. Making Codex
  work shareable with a team is a privacy decision; the spec does not state it.

The counts in the line below are the counts of this review, before these fixes.

REVIEW_RESULT: critical=0 warning=3 info=2 report=specs/013-more-agent-collectors/reviews/phase-8-workflow-kit-review.md
