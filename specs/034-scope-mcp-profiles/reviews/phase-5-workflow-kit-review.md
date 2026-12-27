# Code Review: Phase 5

**Date**: 2026-11-30
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (phase 5, US3 team-only, T023-T033)
**Files reviewed**: 46
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 1 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 1 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 1 | 0 |
| **Total** | **2** | **3** | **5** |

## Must fix (CRITICAL)

1. The daemon exchange runner and the in-process CLI exchange still import cards in team-only mode — `internal/app/exchange.go:281`, `internal/app/exchange_cli.go:71`
2. A Claude Code session that the gate skipped becomes a team item on a later pass — `internal/collector/claudecode/process.go:222`

## Findings

### [CRITICAL] Card exchange import is not off in team-only mode (daemon runner and CLI in-process path)

- **Category**: Spec compliance / Security (scope fails open)
- **File**: `internal/app/exchange.go:281` (`buildExchangeRunner`), `internal/app/run.go:426`, `internal/app/exchange_cli.go:71`
- **Problem**: T031 says "the card exchange import off" in `run.go`, and FR-021 lists the card exchange
  import as a refused write. Only `POST /exchange` checks `teamOnly` (`internal/api/handlers_exchange.go`).
  `buildExchangeRunner` checks only `cfg.SyncDir`. When `[sync] dir` is set, the daemon still runs the
  exchange at start, every 15 minutes and after each wake. The CLI `memortex exchange` without a running
  daemon calls `exchangeInProcess` and imports too. Imported cards get the column default
  `scope = 'personal'` (migration 0008). So foreign, personal rows enter a team-only database
  (FR-019 broken). With an invalid allowlist they stay (no purge). On the next start
  `checkTeamOnlyStart` finds `CountPersonal > 0` and the daemon refuses to start (exit 2).
  No test covers team-only mode with `sync.dir` set.
- **Recommendation**: In team-only mode, do not build the exchange runner (or build it in export-only
  mode), and make `exchangeCommand` refuse with the `team_only` text before `exchangeInProcess`.
  Add a test: team-only config with `sync.dir` and a foreign card file, run the daemon, expect 0
  personal rows and no import.

### [CRITICAL] A skipped session is admitted as team on a later pass (scope widens)

- **Category**: Security (scope fails open)
- **File**: `internal/collector/claudecode/process.go:222` (`skipFile`), `internal/collector/claudecode/process.go:161` (`askGate(read.events)`)
- **Problem**: The gate sees only the events of the current pass. On skip, `skipFile` drops the item
  and saves the file row with `OpenOffset = ByteOffset = read.next` and `ItemID = nil`. The fact that
  the session touched a personal repository (or a folder outside any repository) is not kept. On the
  next pass the collector reads only the new lines. When these lines have only a team cwd and team
  tool paths, the gate admits, and `ApplyFileUpdateAdmitted` creates a new team item for the same
  session. In normal mode (feature 030) the same session stays personal, because `item_repos`
  accumulates all passes. The memortex rule says: "A later pass or a second cwd does not widen the
  scope of an item." The later lines of the dialog can quote or summarize the personal work, and
  this text then goes to the team database and to the LLM. No test covers "skip, then a team-only pass".
  The same pattern holds for "admit, skip (drop), admit again".
- **Recommendation**: Keep a "skipped" mark on the source file row of the session (for example a
  state or a flag that `skipFile` writes). While the mark is set, skip every later pass of the file
  without asking the gate again (as the markdown `skipTracked` does, but not cleared by growth).
  Add a collector test: pass 1 touches a personal repository (skip), pass 2 touches only a team
  repository; expect no stored item.

### [WARNING] FR-025 "hidden from every query" is applied only to MCP tools and CLI `search`

- **Category**: Spec compliance
- **File**: `internal/app/memory_cli.go:123` (`decisionsCommand`), `internal/app/memory_cli.go:162` (`recentCommand`), `internal/app/memory_cli.go:189` (`cardCommand`), `internal/app/due_cli.go:30` (`dueCommand`), `internal/api/handlers_read.go:92`, `:157`, `:205`, `:276`
- **Problem**: In team-only mode with the allowlist state `invalid` or `none`, FR-025 and quickstart
  scenario 4 step 8 say "all items hidden". The MCP tools check `sc.HideAll`, and CLI `search` checks
  `teamOnlyHidesAll`. The CLI commands `recent`, `due`, `decisions` and `card` call the public methods
  `Server.Recent`, `Server.Due`, `Server.Decisions` and `Server.Card`. These methods do not call
  `resolveScope`, so `HideAll` is never set. The HTTP read endpoints `GET /search`, `GET /cards`,
  `GET /cards/{id}` and `GET /graph` (used by the UI and the tray) do not check `teamOnly` either.
  The export CLI also exports all cards. The rows are team rows admitted under an older allowlist, so
  this is not a new personal row in the database. But items of a source that the user wanted to
  remove (and that broke the file while editing it) stay visible. T032 names only MCP and CLI search,
  so the task scope is narrower than FR-025.
- **Recommendation**: Move the hide rule into one shared helper (store state plus `teamOnly`) and use it
  in the four CLI commands, the HTTP read handlers and the export. Add one test per path, or record a
  human decision that FR-025 covers only MCP and CLI search.

### [WARNING] `closeIdleRun` writes as admitted without asking the gate and overwrites the scope reason

- **Category**: Correctness / Stack rules (scope)
- **File**: `internal/collector/claudecode/idle.go:190`
- **Problem**: With a gate, `closeIdleRun` always calls `ApplyFileUpdateAdmitted(ctx, upd, "scope gate")`.
  It does not ask the gate. `admitSourceTx` then sets `scope_repos.scope = 'team'` and
  `reason = 'scope gate'` on the repository row of the item. (a) This replaces the real rule
  (`pattern <p>`, `bundle repository`), which US4 `explain_scope` will show. (b) `recompute` runs
  `ApplyScope` and `PurgePersonal` in two transactions. An idle close between them promotes a just
  demoted repository back to team, writes a `scope_changes` row personal → team, and the purge keeps
  the items until the next recompute (up to 2 minutes). (c) With an invalid allowlist the gate
  defers, but the idle close still writes and forces team.
- **Recommendation**: Ask the gate in `closeIdleRun` (or only refresh the item scope without
  `admitSourceTx` on the repository row). Keep the stored rule when the row is already team.
  Consider one transaction (or a lock) for `ApplyScope` and `PurgePersonal`.

### [WARNING] `PurgePersonal` deletes entities that team cards still use

- **Category**: Correctness (data loss of team data)
- **File**: `internal/store/scope.go:754`
- **Problem**: `entityScopeExpr` makes an entity personal when any of its cards is personal. After a
  demotion, an entity shared by a demoted card and a kept team card is personal. The purge deletes it
  with `DELETE FROM entities WHERE scope = 'personal'`, so the team card loses its entity links
  (`card_entities` cascade). The entity is not recomputed after the personal cards are gone.
  `TestPurgePersonalDeletesPersonalRows` does not cover a shared entity.
- **Recommendation**: Delete the personal cards first, then recompute the entity scope with
  `entityScopeExpr`, then delete only entities that are still personal or have no cards. Add a store
  test with one entity shared by a team card and a personal card.

### [INFO] Markdown move from an admitted place to a skipped place leaves the old item (orchestrator point 4)

- **Category**: Security
- **File**: `internal/collector/markdown/collector.go:680`
- **Problem**: The gate runs before `findMove`. A file that moves from a team repository to a
  personal place is skipped at the new path (`skipFile`, a row without an item). The old path is gone,
  so `MarkDocsStale` marks the old item stale; the item stays team with its old text. This is not a
  leak of new personal text: the stored text was admitted while the file was in the team place, and
  later changes in the personal place are not read. The stale team item stays until stale cleanup.
- **Recommendation**: Optional: on a gate skip of a new path, look up a move source by hash and drop
  that item too, so the database follows the new place of the file.

### [INFO] `POST /exchange` is refused as a whole, so export is off too (orchestrator point 2)

- **Category**: Spec compliance
- **File**: `internal/api/handlers_exchange.go:16`
- **Problem**: The code matches the orchestrator decision. FR-021 asks only for the import to be
  refused; a team-only instance also cannot share its team cards through this endpoint now.
- **Recommendation**: Record this limit in the user docs (T048), or add an export-only mode later.

### [INFO] Markdown gate is stricter than the recompute for a file in a personal repository inside a mapped folder

- **Category**: Correctness
- **File**: `internal/app/scope_gate.go:81`
- **Problem**: For a file inside a repository, the gate uses only the repository rule. `itemScopeExpr`
  makes a markdown item team when its folder OR its repository is team. A file in a personal
  repository under a team-mapped folder is skipped by the gate but would be team in normal mode.
  This fails closed, so it is safe, but the two rules differ.
- **Recommendation**: Use the same rule in both places, or document the difference.

### [INFO] Purge requeue of a processing batch can reuse the same batch id

- **Category**: Correctness
- **File**: `internal/store/scope.go:739`
- **Problem**: Batches hold segments of one item, so a mixed batch is rare. When it happens, the team
  segments of a `processing` batch go back to `pending` while the LLM call runs. A new batch can get
  the same `batch_id` (first segment id). The stale result then releases the new batch's segments
  (`WHERE batch_id = ? AND status = 'processing'` in `cardresult.go`). The requeue itself correctly
  uses `batch_id` (orchestrator point 1).
- **Recommendation**: Optional: skip `processing` segments in the requeue and let the stale-result path
  release them.

### [INFO] Stale comment on `Server.teamOnly`; purge log key (orchestrator point 6)

- **Category**: Maintainability
- **File**: `internal/api/server.go:54`, `internal/app/scope.go:285`
- **Problem**: The comment says "the handlers do not read it yet (stub)", but three handlers read it
  now. The purge log uses a fixed message and the redacted key; for a repository without origin the
  key is the redacted root path. This follows the logging rule (no collected text).
- **Recommendation**: Update the comment.

## Orchestrator points checked

- (1) Batch handling uses `batch_id`; a dropped item makes an in-flight result stale (item not found). OK.
- (2) Matches the decision; see INFO above.
- (3) Documented in research R6 and quickstart. OK as a known limit. Note: the CRITICAL skip finding is
  the opposite direction (a skipped session is widened later), not this limit.
- (4) Not a leak of new personal text; see INFO above.
- (5) Leaks: CLI `recent`, `due`, `decisions`, `card`, `export` and HTTP read endpoints; see WARNING.
- (6) Acceptable; see INFO.
- (7) Correct: `resolveScope` uses `state == "ok"` in team-only mode, so `none` hides too. A request
  with scope `personal` is not hidden, but a team-only database holds no personal rows.

## Positives

- The gate fails closed in every unclear case: no valid snapshot defers, a masked root, a cwd outside
  a repository and a relative tool path without a base all skip.
- Admitted writes set scope `team` in the same transaction as the item, so no personal row exists
  between the write and the recompute.
- `PurgePersonal` is one transaction, writes audit rows before the delete, removes orphan feedback
  and usage rows, and a second run changes nothing.
- The start check runs before any collector, runner or API, with the fixed message and exit code 2.
- Profile cards are not registered in team-only mode; notes and outcomes return 403 `team_only`
  with the same text in MCP and CLI.
- The US3 end-to-end test goes through the real path (config, daemon, collectors, gate, store) and
  checks personal rows per table, carder calls and the purge audit row.
- All SQL is constant; scope lists of the gate use the same matcher as the recompute.

REVIEW_RESULT: critical=2 warning=3 info=5 report=specs/034-scope-mcp-profiles/reviews/phase-5-workflow-kit-review.md
