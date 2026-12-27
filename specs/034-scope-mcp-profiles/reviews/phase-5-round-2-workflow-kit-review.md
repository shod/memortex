# Code Review: Phase 5 (round 2)

**Date**: 2026-11-30
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (phase 5, US3 team-only), focus on fix commit 85322e1
**Files reviewed**: 60
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 1 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **1** | **3** |

## Must fix (CRITICAL)

1. A pass skip marks only the read file, so a mirror copy of the session admits it again —
   `internal/collector/claudecode/process.go:228`

## Round-1 findings: status

| Round-1 finding | Status | Test |
|---|---|---|
| CRITICAL exchange import in team-only (runner and CLI) | Fixed. `buildExchangeRunner` returns nil in team-only mode (`internal/app/exchange.go:285`); `exchangeCommand` refuses before the daemon call and `exchangeInProcess` (`internal/app/exchange_cli.go:68`). No other import path found (`POST /exchange` refuses since round 1). | `TestExchangeRunnerOffInTeamOnly`, `TestExchangeCommandRefusesInTeamOnly` |
| CRITICAL skipped session admitted on a later pass | Fixed for the main path: `skipFile` writes the durable state `skipped`, and `processFile` returns early for it (`process.go:122`). The `gone` state forces a full re-read, so a deleted and restored file is safe. **Not fixed** for a mirror copy of the session, see the new CRITICAL below. | `TestGateSkippedSessionStaysSkipped`, `TestGateAdmitSkipAdmitStaysSkipped` |
| WARNING FR-025 hide only in MCP tools and CLI `search` | Mostly fixed: `Server.Recent`, `Decisions`, `Card`, `Due` (CLI), `GET /search`, `/cards`, `/cards/{id}`, `/graph` and the export (CLI and daemon runner) hide all items. Still open: `GET /quality` and `GET /queue`, see WARNING below. | `TestPublicReadsHideAllInTeamOnly`, `TestMemoryCommandsTeamOnlyHideAll`, `TestReadEndpointsHideAllInTeamOnly`, `TestGuardExportOpenHidesInTeamOnly` |
| WARNING `closeIdleRun` writes as admitted without the gate | Fixed. The idle close asks the gate: defer keeps the segment open, skip drops the item and marks all its files, admit passes the real rule. `admitSourceTx` keeps the stored rule of a row that is already team (`internal/store/docs.go:294`). The recompute race (b) is closed in practice: `setGateSnapshot` runs before `ApplyScope` (`internal/app/scope.go:221`), so an idle close between `ApplyScope` and `PurgePersonal` asks a gate that already has the new allowlist. | `TestGateIdleRunAsksGate` (3 subtests), `TestAdmitKeepsStoredRuleOfTeamRepository` |
| WARNING `PurgePersonal` deletes entities of team cards | Fixed. Personal cards go first, then the entity scope is recomputed with `entityScopeExpr`, then personal entities are deleted. An entity with no card left is personal by the expression and is deleted, as the comment says (`internal/store/scope.go:755`). | `TestPurgePersonalKeepsEntityOfTeamCard` |

## Findings

### [CRITICAL] A pass skip marks only the read file; a mirror copy of the session admits it again

- **Category**: Security (scope fails open)
- **File**: `internal/collector/claudecode/process.go:228` (`skipFile`), `internal/collector/claudecode/process.go:130` (`isMirror`), `internal/collector/claudecode/process.go:338` (`loadItem` by external ID)
- **Problem**: The same session can exist in two roots (T039): the primary file feeds the item,
  the copy is a mirror with its offsets at its end (`storeMirror`). When a later pass of the
  primary file is skipped (admit, then skip), `skipFile` drops the item and marks **only the
  primary file** as `skipped`. The mirror row keeps state `active`; `DropItem` sets its `item_id`
  to NULL (FK `ON DELETE SET NULL`), and in the same run `run.files` still holds the old item ID.
  On the next change of the mirror, `isMirror` is false (the primary has no item now),
  `loadItem` finds no item (dropped), and the mirror reads only its new lines from `OpenOffset`
  (its old end). The gate sees only these lines. When they touch only team paths, the gate
  admits, and a new team item for the same session appears. This is the round-1 widening, through
  the mirror. The idle path does it right: `skipIdleItem` (`idle.go:225`) marks every file of the
  item. No test covers a skip with a mirror copy.
- **Recommendation**: In `skipFile`, when `item != nil`, mark every `run.files` row with
  `ItemID == item.ID` as `skipped` (share one helper with `skipIdleItem`). Add a collector test:
  a session in two roots, admit, skip on the primary, then grow the copy with team-only lines;
  expect no item. Optional: also keep the mark per session external ID, so a new file of the same
  session ID that starts mid-dialog cannot be admitted on its partial lines.

### [WARNING] FR-025: `GET /quality` and `GET /queue` still show card and item titles while all items are hidden

- **Category**: Spec compliance
- **File**: `internal/api/handlers_quality.go:26`, `internal/api/handlers_read.go:499`, `internal/api/handlers_read.go:480`
- **Problem**: FR-025 says all items are hidden from every query when the allowlist state is
  `invalid` or `none`. `GET /quality` returns `worst` cards (ID, title, project) and duplicate
  groups; `GET /queue` returns failed segments with `item_title`; `GET /projects` lists project
  slugs of cards. None of them calls `hidesAll`. The UI and the tray read these endpoints. These
  are team rows admitted under an older allowlist, not new personal rows, so the severity stays
  as in round 1.
- **Recommendation**: Call `s.hidesAll` in these three handlers and return the empty answer
  (counts only, or zero). Extend `TestReadEndpointsHideAllInTeamOnly` with them.

### [INFO] Possible failed idle close when a dropped item still has a queued close

- **Category**: Correctness
- **File**: `internal/collector/claudecode/idle.go:192`, `internal/store/collector.go:466`
- **Problem**: Possible. `closeIdle` collects closes for all open segments and writes them in one
  `CloseSegments` transaction. When `skipIdleItem` drops an item and a close for another open
  segment of the same item is already in the list, `CloseSegments` fails with "segment is not
  open" and rolls back the closes of the other items for this pass. The builder keeps one open
  segment per item, so this needs an unusual state; the next pass recovers.
- **Recommendation**: Optional: after a skip, remove the closes of that item from the list (or
  skip later segments of a dropped item).

### [INFO] The `skipped` mark is never cleared

- **Category**: Correctness
- **File**: `internal/collector/claudecode/process.go:122`, `internal/store/sources.go:149`
- **Problem**: No code clears the mark. A session that was skipped stays out even after the
  allowlist admits its repository later (fail closed, as research R6 says). If a database leaves
  team-only mode, the gate is nil, the early return does not run, and the file is read from its
  stored offsets at the end, so the skipped lines are never collected. Both are safe for privacy.
- **Recommendation**: Document the limit in the user guide (T048), or add an explicit "re-check
  skipped sessions" action later.

### [INFO] Status and logs in team-only mode with `sync.dir` or a hidden export

- **Category**: Spec compliance
- **File**: `internal/app/api.go:476`, `internal/app/export.go:127`
- **Problem**: `buildExchangeStatus` reports `enabled: true` when `sync.dir` is set, but the daemon
  builds no exchange runner in team-only mode. With a hidden state, the daemon export runner
  fails at the open step and logs `export.failed` every cycle. Both are misleading, not unsafe.
- **Recommendation**: Report the exchange as off (or "off: team-only") in status, and log the
  hidden export once with a fixed message instead of as a failure.

## Positives

- Every round-1 CRITICAL and WARNING has a targeted test that fails without the fix.
- The skipped mark needs no migration (the state column has no CHECK) and is validated in both
  `UpsertSourceFile` and `applyFileUpdate`.
- The idle close now follows the pass rules exactly: defer writes nothing, skip drops and marks,
  admit keeps the real rule.
- The hide rule is one small helper per layer (`mcpserver.Server.hidesAll`, `api.Server.hidesAll`,
  `teamOnlyHidesAll`) and fails closed when the state cannot be read.
- The export guard closes the store before it returns `errExportHidden`, and the CLI prints the
  fixed allowlist warning, not collected text.
- The purge entity fix is in the same transaction and uses the shared expression, so normal mode
  and team-only mode agree.

REVIEW_RESULT: critical=1 warning=1 info=3 report=specs/034-scope-mcp-profiles/reviews/phase-5-round-2-workflow-kit-review.md
