# Code Review: Phase 6

**Date**: 2026-11-06
**Feature**: specs/004-claude-code-collector
**Scope**: git diff 004-claude-code-collector...HEAD (T037–T039: 9d10d50, c272c88, 79755c6, 1ac5c9b)
**Files reviewed**: 6
**Rules loaded**: none
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] cwd_excluded is recomputed on every pass from the first cwd of that pass

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/build.go:271`
- **Problem**: `buildItem` sets `meta["cwd"]` once (keep-once, `setMeta`), but it overwrites
  `cwd_excluded` on every pass. In an incremental pass `rawCwd` is the first cwd of the lines read
  from `OpenOffset`, not the session cwd. Claude Code writes the current shell cwd on every line,
  so a `cd` inside a session changes it. A session that starts under an `exclude_cwd` folder (or
  `LLMWorkDir`) and later moves out gets `cwd_excluded=false` on the next pass, and its later
  segments become `pending` and go to the card queue (LLM). The reverse also happens. Before T039
  the decision used the stored first cwd and was stable for the session. So the answer to "can a
  session under an excluded folder be indexed" is yes, in this case.
- **Recommendation**: Keep the decision once set, like the other meta values: compute it only when
  `meta[metaCwdExcluded]` is empty, or make it sticky (`old || new`). Add a test with a session
  whose cwd changes between two passes.

### [WARNING] buildUpdate has no fallback for items stored before cwd_excluded existed

- **Category**: Correctness
- **File**: `internal/collector/claudecode/build.go:62`
- **Problem**: `buildUpdate` reads only `metaValue(it.MetaJSON, metaCwdExcluded) == "true"`.
  `closeIdle` uses `itemExcluded`, which falls back to the stored cwd for old items. When a pass
  has no line with a cwd (so `buildItem` does not set the key) and the item was stored before T039,
  segments that close in this pass are not checked against the exclude list (`sessionInfo.Cwd` is
  empty). The two close paths decide differently for the same item.
- **Recommendation**: Use `itemExcluded(it.MetaJSON, run.filter)` in `buildUpdate` too, so there is
  one rule for both paths.

### [WARNING] A mirror file never takes over when the primary file is gone

- **Category**: Correctness
- **File**: `internal/collector/claudecode/process.go:138`
- **Problem**: `isMirror` does not look at `State`. When the primary file (lower row ID) of a
  session is marked `gone`, a copy of the same session in a second root is still a mirror:
  `storeMirror` moves its offsets to the end and its new lines are never read. With `gone` now
  set by T039, this is the "no loss" path of User Story 4. `primaryFile` in `idle.go:205` already
  skips gone files; `isMirror` does not.
- **Recommendation**: Skip files with `State == "gone"` in `isMirror`, and decide how the mirror
  catches up (a rebuild from offset 0). Add a test.

### [INFO] Secrets test does not put a secret in cwd, version or the file path

- **Category**: Test quality
- **File**: `internal/collector/claudecode/secrets_test.go:160`
- **Problem**: The test loops over `redact.Default().Types()` and fails for a type without a maker
  (lines 179–187): this part is correct. The per-segment check `g.Redactions == markers` is also
  correct (lines 257–264). But the session uses the fixed `fixtureCwd`, so the meta `cwd` and
  `cli_version` paths are covered only by the unit test `TestRedactMetaCatchesSecretAfterSeparator`,
  not end to end. `items.url` is not checked.
- **Recommendation**: Add a secret to the cwd and version of the session and check `items.url` too.

### [INFO] Possible: the raw cwd is still stored and logged inside the file path

- **Category**: Security
- **File**: `internal/collector/claudecode/build.go:231`
- **Problem**: Possible. Claude Code names the project folder after the cwd (separators replaced by
  `-`). `items.url` and `source_files.path` store this path raw, and `collector.go:225` and
  `idle.go:167` log it. The comment at `build.go:234` says the raw cwd is "never stored", but an
  encoded form of it is. A secret in a folder name is rare.
- **Recommendation**: Decide if `items.url` must be redacted (FR-021, constitution II), or correct
  the comment.

### [INFO] cwd_excluded is not documented in the data model

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/build.go:22`
- **Problem**: `data-model.md:60` lists the meta_json keys as `cwd`, `gitBranch`, `cli_version`,
  `root`. The new key `cwd_excluded` is not there.
- **Recommendation**: Add the key to `data-model.md`.

### [INFO] markGone and back-to-active have gaps in test cover

- **Category**: Correctness
- **File**: `internal/collector/claudecode/collector.go:252`
- **Problem**: The logic is correct: only in `SyncFull`, only under a root that exists, only when
  `os.Stat` returns `fs.ErrNotExist`, and the store only runs `UPDATE ... SET state = 'gone'` (no
  delete). A returned file goes back to `active` through `buildFile`/`storeMirror`, because
  `unchanged` treats a gone file as changed. The tests do not cover a file in a folder excluded by
  `exclude_projects_glob` (exists, not discovered, must stay active) or a `SyncDirty` that must not
  mark anything gone.
- **Recommendation**: Add these two cases to `collector_test.go`.

### [INFO] sessionInfo.Cwd is now dead

- **Category**: Maintainability
- **File**: `internal/collector/claudecode/filter.go:27`
- **Problem**: No caller sets `sessionInfo.Cwd` after T039. `skipReason` still checks it at
  `filter.go:42`, so there are two ways to pass the exclusion decision.
- **Recommendation**: Remove the field and keep only `Excluded`.

## Positives

- `markGone` checks the file with `os.Stat` and `fs.ErrNotExist`, so an unreadable or excluded file
  is never marked gone; a missing root marks nothing (tested).
- The store call is one transaction and only changes `state`; items, segments and cards stay (tested
  with a carded segment and a card).
- `redactMeta` redacts the whole value and each path part, and the reason is documented with a test.
- Project match and exclusion use the raw cwd in memory, so a redacted folder name no longer breaks
  them (tested for both the idle and the in-pass close paths).
- The secrets test builds every value at run time and records every slog attribute.

REVIEW_RESULT: critical=0 warning=3 info=5 report=specs/004-claude-code-collector/reviews/phase-6-workflow-kit-review.md
