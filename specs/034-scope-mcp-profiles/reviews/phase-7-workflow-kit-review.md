# Code Review: Phase 7

**Date**: 2026-11-30
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (T041-T045, 5 commits)
**Files reviewed**: 10
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Team-only mode without an allowlist shows "allowlist missing" with the idle icon

- **Category**: Spec compliance
- **File**: `internal/tray/view.go:174`, `internal/tray/view_test.go:394`
- **Problem**: Orchestrator decision (1) maps `bundle_state = none` + `mode = team-only` to
  `allowlist missing`, and `scopeInvalid` returns true only for `invalid`. The test pins the icon
  to `IconIdle` for this case. The spec assumptions (`spec.md:355-357`) call a missing allowlist in
  team-only mode "a failure, not a decision", and in that state the recompute writes no scope
  (`internal/app/scope.go:224`). FR-031 lists the tooltip states as "not configured, valid, or a
  warning", and FR-032 says an allowlist warning puts the icon in the warning state. A team-only
  instance that has no allowlist is degraded (every new item defers), but the tray looks healthy.
  Note also: a configured bundle path whose folder is gone gives `invalid` from `bundle.Load`
  (`internal/bundle/bundle.go:115`), so `allowlist missing` only appears when team-only mode has no
  bundle path at all. The label itself (no own state in `ScopeStatus`) is acceptable.
- **Recommendation**: Treat `none` + `team-only` as a warning too: extend `scopeInvalid` (or add a
  `scopeWarning` helper) and give the cause line `allowlist missing`. Change the `missing` row of
  `TestViewTooltipScope` to `IconWarning`. If the team wants the idle icon, record that decision in
  `contracts/config-cli-api.md` ("Tray tooltip"), which today says only that `invalid` gives the
  warning state and that `none` has no scope line.

### [WARNING] The local-time HH:MM conversion is not tested when the machine zone is UTC

- **Category**: Test quality
- **File**: `internal/tray/view_test.go:367`, `internal/tray/integration_test.go:203`
- **Problem**: The view test builds `readAt` in `time.Local` and expects `14:02`; the integration
  test builds it in UTC and expects `readAt.Local().Format(...)`. On a machine or CI runner with
  `TZ=UTC` both tests pass also when `scopeTooltipLine` drops the `.Local()` call
  (`internal/tray/view.go:170`). AGENTS.md: "Set the time zone explicitly in date tests."
- **Recommendation**: In the view test, set `time.Local` to a fixed non-UTC zone (for example
  `time.FixedZone("T", 3*3600)`, restore it with `t.Cleanup`, no `t.Parallel`), give `readAt` in
  UTC (`11:02Z`) and expect `14:02`.

### [WARNING] No app-level test joins "invalid sources.yaml" to GET /status

- **Category**: Test quality
- **File**: `internal/tray/integration_test.go:211`
- **Problem**: Orchestrator decision (4): T045 cannot import `internal/app` or `internal/store`
  (`.go-arch-lint.yml`), so it serves a hand-built `ScopeStatus`. This is the right call for the
  tray package, and the tray half of SC-008 (status change → one update → warning icon and
  `allowlist invalid`) is proved through the real `api.New` + apiclient + controller. The daemon
  half is split: `scope_failclosed_test.go` checks only `store.ScopeState` after a bad fixture,
  and `status_scope_test.go` checks `mode`/`items` on a seeded store. No test runs
  config → recompute with a broken `sources.yaml` → `statusSource.Status` (the GET /status source)
  and checks `scope.bundle_state = invalid` with `mode` and `items`. The memortex rule asks for one
  end-to-end test per User Story through the real path.
- **Recommendation**: Yes, add one app-level test. Put it in T049 (Phase 8, "compare quickstart
  with the tests"; quickstart Scenario 6 step 3 is the behavior). Suggested file:
  `internal/app/status_scope_test.go` or `internal/app/scope_failclosed_test.go`: valid bundle →
  recompute → `statusSource.Status` gives `ok` with `LastOKReadAt`; break `sources.yaml` →
  recompute → `invalid`, the same `items` counts, the old `last_ok_read_at`.

### [INFO] `deletions_7d` is omitted in team-only mode when the count is 0

- **Category**: Spec compliance
- **File**: `internal/apiproto/types.go:1017`
- **Problem**: With `omitempty`, a team-only status with zero deletions has no `deletions_7d`
  field, the same as normal mode. A JSON client cannot tell "0" from "not reported". The text
  output prints `scope_deletions 0 (7 d)` correctly. No test checks the JSON field at all.
- **Recommendation**: Acceptable as is (the contract only names the text line). If a client will
  read it, use `*int` or drop `omitempty`, and add a JSON assertion to
  `TestStatusScopeModeItemsJSON`.

### [INFO] The 7-day window uses `time.Now()`, not the store clock

- **Category**: Correctness
- **File**: `internal/app/status.go:568`
- **Problem**: Orchestrator decision (3). The rows get `deleted_at` from the store clock
  (`internal/store/scope.go:370`), the window from the wall clock. In production both are the real
  clock, so the result is correct. The test cannot fix the time, so it relies on wide margins
  (1 d / 6 d inside, 8 d / 30 d outside), which is stable.
- **Recommendation**: Optional: add a store method that counts from `s.now()`
  (for example `ScopeDeletionsLast(ctx, d)`), so a test with a fixed clock can check the edge.

### [INFO] A long cause line drops the scope line; no test covers the limit with a scope line

- **Category**: Test quality
- **File**: `internal/tray/view.go:85`
- **Problem**: The order is head, cause, scope, cards. `fitCause` may use all of the 127 units, so
  the end-trim drops the scope line first after the cards line. The first line and the 127-unit
  limit stay safe. With a status warning as the cause (decision 5 also lets a paused limit/budget
  win), `allowlist invalid` can then be hidden, but the icon stays warning. The table test checks
  the limit only with no cause.
- **Recommendation**: Add one row with a long warning message and a team-only scope line; assert
  `<= tooltipLimit` and that line 1 is kept. Optional: cap the cause so the scope line fits.

### [INFO] T041-T045 are not checked in tasks.md

- **Category**: Test quality
- **File**: `specs/034-scope-mcp-profiles/tasks.md:168`
- **Problem**: The phase commits exist, but the task boxes are still `[ ]`.
- **Recommendation**: Mark T041-T045 `[x]` when the phase is merged.

### [INFO] The mode literal "team-only" repeats in status code

- **Category**: Maintainability
- **File**: `internal/app/status.go:566`, `internal/app/status.go:593`
- **Problem**: The app package already has `instanceModeTeamOnly` (`internal/app/run.go:873`);
  `status.go` and `internal/tray/view.go` compare with string literals.
- **Recommendation**: Use the existing constant in `internal/app`; optionally add mode constants in
  `internal/apiproto` for the tray.

## Checked focus points

- **SC-008 / FR-031..FR-033**: scope line with `Items` counts (decision 2, tested with `Cards`
  different on purpose), allowlist state and read time; `invalid` gives the warning icon;
  `Team-only.` prefix; status text shows `mode: team-only` and the 7-day `scope_deletions` count.
  Gaps: see the three WARNING findings.
- **Tooltip length**: end-trim keeps the 127 UTF-16 limit and line 1; table test asserts it.
- **Local-time HH:MM**: code uses `.Local().Format("15:04")`; the test gap is a WARNING above.
- **Wiring**: `cfg.InstanceMode` reaches `fillStoreStatus` from both `BuildStatus` (offline
  `status`) and `statusSource.Status` (daemon GET /status, built at `internal/app/api.go:239`);
  `config.go:837` defaults it to `normal`. `TestStatusScopeModeItemsJSON` and
  `TestStatusScopeModeItemsAPI` cover both paths.
- **Constant SQL**: `ItemCountsByScope` and `ScopeDeletionsSince` use constant queries with `?`.
- **No collected text in status**: only counts, mode and times are new; `copyScope` drops
  `Problems` in the tray; existing bundle strings stay masked by `redact`.
- **Decision 5** (paused limit/budget wins the cause line): fine, the scope line still says
  `allowlist invalid`. **Decision 6** (scope cleared when leaving ConnConnected): fine, and the view
  also hides the line when not available; `TestViewTooltipScopeNotAvailable` covers it.
- **Arch / ports**: the tray test listens on `127.0.0.1:0` via `httptest`; the fake clock means
  the update in T045 comes from the event, not from a poll.

## Positives

- The tray test does not depend on app internals and still drives the real API, client and
  controller.
- `copyScope` makes a deep copy and drops problem text, so the tray state holds no collected text.
- Item counts in tests come from raw SQL, not from the code under test.
- The scope line is cleared on disconnect, so the tray never shows old counts.

REVIEW_RESULT: critical=0 warning=3 info=5 report=specs/034-scope-mcp-profiles/reviews/phase-7-workflow-kit-review.md
