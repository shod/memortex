# Code Review: Phase 1 (round 3)

**Date**: 2026-12-11
**Feature**: specs/tiny/261211-markdown-source-sync-opt-out
**Scope**: git diff feat/markdown-source-sync-opt-out...HEAD (T001–T005, the round-1 fix 169dfd7
and the round-2 fix 2025241)
**Files reviewed**: 14
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Round 2 status

- CRITICAL "the opt-out fails open when the entry never had a valid `sync = false`": **fixed for
  the reported cases**. `resolveMarkdown` now records the name of a dropped entry (bad key or
  duplicate) whose `sync` key is not the boolean `true` in `cfg.MarkdownSyncOffNames`, and
  `exportFilterFor` excludes `markdown:<name>` for each of them. Both reported examples
  (`sync = "false"`, and `sync = false` plus a bad `namespace`) are covered end to end by
  `TestExchangeExcludesEntryThatNeverHadValidSyncOff`: the source first runs with the default
  `sync`, the first export writes its note, the second export removes it. The test fails when
  `exportFilterFor` does not read `MarkdownSyncOffNames`. `TestMarkdownSyncOffNames` covers the
  config side. One narrower case is still open; see the WARNING below.
- INFO "turning the export back on needs a daemon start": **fixed**. `docs/markdown-source.md`
  now says that the change from `false` to `true` takes effect after the next daemon start and
  that the old name stays excluded.
- INFO "side effect on projects and entities when only ExcludeSources is set": **fixed**. The
  behavior is now documented in `docs/markdown-source.md` (projects and entities that no kept card
  links are dropped; this hides the entity names of private cards).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 1 | 0 |
| **Total** | **0** | **1** | **1** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The opt-out matches by name only; it misses the old cards when the same edit breaks or changes the name

- **Category**: Stack rules (memortex-review: scope checks fail closed; documented behavior)
- **File**: `internal/config/markdown.go:289` (also `internal/config/markdown.go:258`,
  `internal/config/config.go:299`, `docs/markdown-source.md:41`)
- **Problem**: The exclusion list holds source names, and a row is matched only by
  `markdown:<name>`. Two cases still leave the cards of the folder in the export:
  - Invalid `name` with `sync` off. Example: a source ran as `markdown:priv` (default name from
    `/w/priv`); the user adds `name = "Priv"` (invalid) and `sync = false`. `noteSyncOff` lists
    `"Priv"`, which can never match a row (rows exist only for valid names). The old row
    `markdown:priv` keeps `no_sync` false, its cards stay in the store as stale (FR-021), and the
    export keeps writing them; the earlier notes are not removed. The same happens when the path
    is bad and no `name` is set (`src.Name` is empty, nothing is listed).
  - A valid rename plus `sync = false` in one edit. The new row `markdown:<new>` gets `no_sync`,
    but `disableRemovedMarkdownSources` (`internal/app/markdown.go:148`) disables the old row with
    `no_sync` false, and its stale cards are still exported.

  In both cases the cards were already in the sync folder before the edit, so no new text leaves
  the machine unless the same edit also turns on the export for them (sets `sync.dir` or adds
  the project to `sync.export_projects`). That is why this is a WARNING, not a CRITICAL. But the
  user guide promises more than the code does: "A broken entry that has a `sync` key which is not
  `true` also stays out of the sync folder" is not true for the invalid-name case. The limit in
  the `MarkdownSyncOffNames` comment ("no valid name and no usable path") is also not exact: an
  invalid name with a usable path is listed, but it has no effect.
- **Recommendation**: Match the opt-out by folder too, not only by name. For example:
  1. For a dropped entry with `sync` off, also record the cleaned path (when it is valid), and
     fall back to `lastSegment(path)` when `name` is invalid.
  2. In `exportFilterFor`, exclude every markdown row whose `config_json` `root` equals a
     recorded path, and every row whose root equals the path of a valid entry with
     `sync = false` (this covers the rename case).
  3. Add a test for the invalid-name case and the rename case.

  If this is out of scope, narrow the sentence in `docs/markdown-source.md` and the comment in
  `config.go` to the real limit: the opt-out follows the source name, so an edit that breaks or
  changes the name at the same time does not remove the old notes.

### [INFO] A dropped duplicate with `sync` off also excludes the valid entry with the same name

- **Category**: Correctness
- **File**: `internal/config/markdown.go:321`
- **Problem**: When entry 1 duplicates the `name` of a valid entry 0 and has `sync = false`,
  `noteSyncOff` lists that name, and `exportFilterFor` then excludes the cards of the valid
  entry 0, which has `sync = true`. This fails closed, so it is safe, and the config already
  shows a problem for the duplicate. The docs do not say it.
- **Recommendation**: Accept it as fail closed, or add one sentence to `docs/markdown-source.md`.
  No code change is needed.

## Positives

- The round-2 fix keeps the opt-out intent of a broken entry and treats a `sync` value of a wrong
  type as off (fail closed), with a clear comment.
- The new end-to-end test goes through the real path (config → `syncMarkdownSources` → store →
  `exchangeLocalRun` → sync folder), checks the removal of an earlier note and keeps a control
  card. It fails when the caller ignores `MarkdownSyncOffNames`.
- `TestMarkdownSyncOffNames` covers the negative cases too: `sync = true` on a broken entry, no
  `sync` key, a valid `sync = false` (not listed, because the valid entry already excludes it),
  and the duplicate case.
- Both callers still read the rows on every run and fail the run when `ListSources` fails; a row
  whose `config_json` does not decode is excluded, and no config text is logged.
- The docs now describe the daemon-start rule and the side effect on projects and entities.
- The tests use the shared helpers, short temp dirs, no ports and no external programs.

REVIEW_RESULT: critical=0 warning=1 info=1 report=specs/tiny/261211-markdown-source-sync-opt-out/reviews/phase-1-workflow-kit-review.md
