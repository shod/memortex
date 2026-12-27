# Code Review: Phase 1

**Date**: 2026-12-26
**Feature**: specs/tiny/261226-quick-fixes-status-due-docs
**Scope**: git diff fix/quick-fixes-status-due-docs...HEAD (6 commits, T001 to T006)
**Files reviewed**: 14
**Rules loaded**: memortex-review
**Rules not loaded**: none

Method: the review read the diff and the related code. It ran no tests (a full test run was
in progress in the working tree). The feature folder has no constitution-specific rule that the
change touches.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The "restored" condition is narrower than requirement 2

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/changes.go:538`
- **Problem**: Requirement 2 says that a file that comes back to the source of its stored item
  is logged as `markdown file restored`. The code also needs the same path
  (`from.Path == cand.Masked`). A file that returns to its source under a new path is logged as
  `markdown file moved` with equal `from_source` and `to_source`.
  `TestIncrementalRenameInOneSourceLogsMoved` fixes this behavior on purpose, and it is the
  better behavior. Only the spec text differs.
- **Recommendation**: Keep the code. Add "and the same path" to requirement 2 of `spec.md`.

### [INFO] Possible: the item-based scope ignores the hidden-counts state

- **Category**: Security
- **File**: `internal/app/status.go:1177`
- **Problem**: `buildStatus` computes `hideCounts` (team-only mode, allowlist state not `ok`,
  line 915) but `markdownStatus` does not get it. The scope of a Markdown source now comes from
  the item counts in every mode, so `personal` or `mixed` says that the source has personal
  items. This reveals nothing new: `scope.items` (`scopeStatus`, line 615) and the `files` count
  of the same source are shown in that state too, and the scope is display only (no access check
  reads it). It does not fail open: a broken bundle makes the items `personal`, the SQL `CHECK`
  allows only `personal` and `team`, and a source without live items falls back to the folder
  row and then to `personal`. No test covers this state.
- **Recommendation**: No change is needed now. If issue #91 hides more of the status, decide
  there if the Markdown block must show the folder scope in the hidden state, and add a test.

### [INFO] One more full read of `items` in each status call

- **Category**: Performance
- **File**: `internal/store/scope.go:865`
- **Problem**: The query groups all live items of all sources, also of sources that are not
  Markdown. No index covers `source_id`, `scope` and `stale_at`, so it reads the table.
  `ItemCountsByScope` already does the same read in the same status call, so the cost only
  doubles. Requirement 4 (one constant query, no query per source) is met.
- **Recommendation**: Optional. Limit the query to Markdown sources
  (`JOIN sources s ON s.id = items.source_id WHERE s.kind = 'markdown'`) if the status gets slow.

### [INFO] Older design notes of feature 031 name only the "moved" log line

- **Category**: Maintainability
- **File**: `specs/031-markdown-source/data-model.md:109`
- **Problem**: `data-model.md:109` and `research.md:227` say that the log line
  `markdown file moved` names every `MoveDoc` call. After T002 a file that comes back to its own
  source and path gives `markdown file restored`. No user document describes these log lines, so
  no user-facing text is wrong.
- **Recommendation**: Optional. Add the `markdown file restored` line to the two notes.

## Checked points

### `internal/app/status.go`: scope from item counts

- All team gives `team`, all personal gives `personal`, both give `mixed`, no live item gives
  the folder scope, no folder row gives `personal`. This matches requirement 3.
- A source with a team folder row and personal items shows `personal`. A source with a personal
  folder row on a team repository shows `team`. Both follow the items, as the spec asks.
- Stale items are not counted (`stale_at IS NULL`). A source with only stale items uses the
  folder scope.
- The status text line (`markdownLines`, line 1218) prints the scope with `%s`, so `mixed` does
  not break the layout. No other Go code (TUI, tray) switches on this field.

### `internal/collector/markdown/changes.go`: "restored" branch

- The branch is after `MoveDoc` and `UpsertSourceFile`. The only code after it is the "moved"
  log line, so the early `return nil` skips no work. The store calls did not change.
- The log has `cand.Masked` (masked path) and the source name from the config. No file text.
- `moveSource.Path` comes from `source_files.path` in all three lookups (`gonePool.take`,
  `FindDocByHash`, `FindActiveDocsByHash`). This is the same masked form as `cand.Masked`.

### Docs against the code

- `docs/openapi.yaml`: `scope` enum `[personal, team, mixed]` matches
  `apiproto.MarkdownSourceStatus`. `internal`, `cards`, `last_write_at` match the JSON tags and
  `omitempty` of `apiproto.Source` (`pkg/apiproto/types.go:494-504`) and the omit rule of
  `handleSources` (`internal/api/handlers_read.go:494-502`): `internal` stays, `cards` and
  `last_write_at` are left out when hidden, when zero, or when the source has no item.
- `docs/dashboard-api.md`: the list of internal kinds (`manual` except `profile`, `outcome`,
  `brain_sync`, module kinds) matches `store.IsInternalSourceOf`. The hidden rule matches
  `hidesAll`.
- `docs/setup.md`: the sample line matches the format
  `"  %-20s %-12s %-8s last write %s, %d cards"` (`internal/app/status.go:1066`), also the column
  widths. `last write never, 0 cards` matches the code for a source without items and for the
  hidden state (`status.go:977`).
- `docs/markdown-source.md` and `specs/031-markdown-source/contracts/status-search-mcp.md`:
  the four scope rules match `markdownSourceScope`.

## Positives

- Each fix has a regression test that is red without the fix. T004 tests go through the real
  path (config, Markdown job, scope runner, store, `GET /status` and the status text).
- The new store query is constant SQL and runs once for all sources (no N+1, no gosec G202).
- The tests use short temp folders (`os.MkdirTemp("", "kb")`) and start no external program.
- No migration changed. Collected text does not reach a log.
- The `due` fix trims only in the CLI, so the `list_due` tool text and the `--json` output stay.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/tiny/261226-quick-fixes-status-due-docs/reviews/phase-1-workflow-kit-review.md
