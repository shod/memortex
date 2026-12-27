# Code Review: Phase 2

**Date**: 2026-11-28
**Feature**: specs/031-markdown-source
**Scope**: git diff 031-markdown-source...HEAD (commits caa4a22..8482a5e, tasks T004–T011)
**Files reviewed**: 25
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md, tasks.md (Phase 2), data-model.md, research.md (R9–R12),
contracts/config-markdown.md, `.specify/memory/constitution.md`, CLAUDE.md, AGENTS.md.
The `.go-arch-lint.yml` `excludeFiles` rule for `.claude/worktrees/` is a user-approved change
(2026-11-28) and is not a finding. Quality gates (`mise run check`) were not run by this review
(read-only review; only git read commands are allowed).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] ApplyDocUpdate never stores the file path in items.url

- **Category**: Spec compliance
- **File**: `internal/store/docs.go:92`
- **Problem**: The item literal sets `SourceID`, `ExternalID`, `Kind`, `Title`, `MetaJSON` and
  `OccurredAt`, but not `URL`. `DocUpdate.Path` is used only in an error message (line 107).
  `upsertItemTx` writes `url = NULLIF(?, '')` on insert and on update
  (`internal/store/collector.go:196`, `:209`), so every markdown item has `items.url = NULL`, and
  each later update clears it again. data-model.md ("Markdown file": `items.url` = the relative
  path) requires the path there. T015 (collector test: `url` = relative slash path) and T021/T022
  (search `Path` = the item `url`, spec FR-036) depend on it. The collector (T018) cannot set it,
  because `DocUpdate` has no other URL field. `docs_test.go` has no assertion on `url`, so the gap
  is not visible in Phase 2.
- **Recommendation**: Set `URL: u.Path` in the item literal of `ApplyDocUpdate`. Add an assertion
  on `items.url` to `TestApplyDocUpdateFirstUpdate`, and check that a second update keeps it.

### [WARNING] A doc update can delete a segment that the carder is processing; the late cards become orphans

- **Category**: Correctness
- **File**: `internal/store/docs.go:175`
- **Problem**: The segment diff deletes every old segment whose hash is not in the new parts,
  whatever its status, including `processing`. The carder works on a batch outside the writer
  transaction. When it finishes, `ApplyCardResult` (`internal/store/cardresult.go:21`) inserts
  the cards of that batch, and `finishSegmentsTx` (`internal/store/cardresult.go:407`) updates 0
  rows without an error. Result: cards with the text of a removed section stay in search, and no
  later `ApplyDocUpdate` can remove them, because `listDocSegmentsTx` finds no segment of that
  batch. The batch id is the id of the first segment (`internal/store/queue.go:244`), and
  `segments.id` has no AUTOINCREMENT, so a reused id can also attach these orphan cards to a
  later, unrelated batch (`storeCardsTx` replaces the cards of a batch by id). Research R10 wants
  segments and cards to stay consistent. The existing `ApplyFileUpdate` avoids this case by
  deleting only `open` and `pending` segments.
- **Recommendation**: Choose one rule and test it. Option A: in `ApplyCardResult`, check that all
  segments of the batch still exist (or check `RowsAffected` in `finishSegmentsTx`) and drop the
  result when one is gone. Option B: in `ApplyDocUpdate`, do not delete a `processing` segment;
  mark it so that the carder result is discarded. Add a store test: claim a batch, run a doc
  update that removes its segment, apply the card result, and expect 0 cards of that batch.

### [INFO] A default source name is not checked against the name rule

- **Category**: Spec compliance
- **File**: `internal/config/markdown.go:248`
- **Problem**: Possible problem. `validSourceName` runs only on a configured `name`. A name taken
  from the last folder of the path (for example `C:\Notes` → `Notes`, or `C:\My Notes` →
  `My Notes`) is accepted as is. The contract says names "use a-z, 0-9, - and _". The source row
  name (`markdown:<name>`), the CLI line (`— <name>:<path>`) and MCP `source` will then hold
  upper-case letters or spaces.
- **Recommendation**: Normalize the default name (lower case; replace other characters with
  `-`), or report a problem that asks for an explicit `name`. Add a test case with `C:\My Notes`.

### [INFO] Name clash rule differs between data-model.md and the contract

- **Category**: Spec compliance
- **File**: `internal/config/markdown.go:276`
- **Problem**: The code disables the second entry on a name clash, also when both names are
  defaults (`TestMarkdownDuplicateDefaultName`). This matches contracts/config-markdown.md and
  T006. data-model.md ("Markdown source": `name` … "unique (a number suffix on a clash)") says the
  opposite. Two different folders with the same last name (`/a/notes`, `/b/notes`) and no `name`
  disable the second source.
- **Recommendation**: Confirm the intended rule and update data-model.md to match the contract
  (or change the code to add a suffix for default names only).

### [INFO] Config problems can have no position for other TOML forms

- **Category**: Correctness
- **File**: `internal/config/markdown.go:90`
- **Problem**: Possible problem. `newMarkdownFile` finds key positions only under `[markdown]`
  and `[[markdown.sources]]` header lines. Valid TOML forms such as a dotted key at the top level
  (`markdown.max_segment_chars = 1`) or an inline array (`sources = [{ path = "x" }]`) give
  `textPos{}`, so the problem has `Line 0`. Spec FR-007 asks for the file, the line and the
  column.
- **Recommendation**: Fall back to the line of the `markdown` key (or of the inline value) when
  the header form is not used, or document that only the header form gets positions. Add one test
  for a dotted key.

### [INFO] Misleading comment on the optional file_hash write

- **Category**: Maintainability
- **File**: `internal/store/collector.go:253`
- **Problem**: The comment says the hash column is written only when set "so a database of an
  older schema version still works". `ListSourceFiles` (`internal/store/collector.go:291`) now
  always selects `file_hash`, and the store always migrates on open, so that reason is not true.
  The real effect is that an empty `FileHash` keeps the stored hash (an update can never clear
  it), which T029 relies on for size/mtime-only updates.
- **Recommendation**: Reword the comment: an empty `FileHash` keeps the stored value; other
  source kinds keep NULL.

### [INFO] @spec tags in docs.go point at an unrelated requirement

- **Category**: Maintainability
- **File**: `internal/store/docs.go:17`
- **Problem**: `DocPart`, `DocUpdate`, `DocUpdateResult`, `ApplyDocUpdate` and
  `listDocSegmentsTx` carry `@spec FR-006`. In this feature, FR-006 is "overlapping sources". The
  code implements FR-012 (segment keeps path and heading) and FR-014 (content hash diff).
- **Recommendation**: Change the tags to `@spec FR-012, FR-014` (or the PRD ID FR-46).

## Positives

- Migration 0009 is forward-only, creates `scope_folders` before the `items.folder_id` reference,
  rebuilds `scope_changes` with a full row copy and re-creates its index; `docs/design/schema.sql`
  and `TestMigrationMatchesDesignSchema` stay in sync.
- `TestUpgradeV8ToV9KeepsData` seeds a real version 8 database and checks every old row, the
  `scope_changes` rows and that no item becomes stale.
- `ApplyDocUpdate` validates every part before it opens the transaction, runs all writes in one
  transaction, and `TestApplyDocUpdateRollsBack` proves the rollback with a trigger that fails
  the last step (cards, FTS rows, title, stale mark, repository and hash all stay).
- The segment diff matches equal texts once each, keeps `seq` and status of unchanged segments,
  and deletes cards by `(item_id, batch_id)`; FTS cleanup is checked with real `MATCH` queries.
- The pack rule is a small `isSolo` helper; the old "doc packs like dialog" case was replaced by
  three explicit cases that match research R11, and `PromptVersion` stays 1.
- Config problems never stop the start, carry `file:line:column`, and one broken entry does not
  disable the others; Windows case-insensitive duplicate paths are tested.
- Existing version-8 assertions were updated, not removed; no test was skipped or weakened.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/031-markdown-source/reviews/phase-2-workflow-kit-review.md
