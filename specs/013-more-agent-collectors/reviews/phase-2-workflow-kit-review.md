# Code Review: Phase 2

**Date**: 2026-12-02
**Feature**: specs/013-more-agent-collectors
**Scope**: git diff 013-more-agent-collectors...HEAD (T003–T013, 12 commits)
**Files reviewed**: 27
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 0 |
| Correctness | 0 | 1 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 2 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 1 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **4** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The watcher drops session files that sit directly in a root

- **Category**: Correctness
- **File**: `internal/collector/claudecode/watcher.go:962`
- **Problem**: `handle` returns early for every event whose parent folder is a root
  (`if w.isRoot(filepath.Dir(ev.Name)) { return }`). The Codex dialect accepts
  `rollout-*.jsonl` at depth 0 (`internal/collector/codex/dialect.go:53`), and the Codex
  `archived_sessions` root is flat. A file that Codex writes or moves into that root never
  reaches `record`, so only the next full scan finds it. This breaks the 10-second reaction of
  FR-005 for archived sessions. For Claude Code the early return was only a shortcut: `record`
  already filters through `isSessionPath`, and `claudeDialect.IsSessionFile` rejects depth 0.
  `dialect_watch_test.go` tests depth 3 and the depth limit, but not a file in the root.
- **Recommendation**: Remove the early return (or keep it only when `MaxDepth`/`IsSessionFile`
  cannot accept depth 0) and let `record` decide. Add a watcher test with the fake dialect: a
  `*.jsonl` file created directly in the root is marked dirty.

### [WARNING] `Dialect.ExternalID` has no caller in the engine

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/build.go:300`
- **Problem**: The engine still calls the Claude Code function `externalID` directly in
  `buildItem` (`build.go:300`), `sessionSkipped` (`process.go:306`) and `loadItem`
  (`process.go:409`). `codexDialect.ExternalID` (uuid at the end of `rollout-...-<uuid>.jsonl`)
  only runs in its unit test. Without a session id in the events, a Codex item gets the id
  `rollout-2026-...-<uuid>`, not `<uuid>` (research R6, FR-011). `sessionSkipped` also compares
  the file stem with the id, which never matches for Codex once the id is a uuid. No later task in
  `tasks.md` routes these calls through the dialect, so this gap will stay.
- **Recommendation**: Call `c.dialect().ExternalID(events, path)` at the three places, and in
  `sessionSkipped` compare `c.dialect().ExternalID(nil, o.Path)` with the id. Add a test with a
  fake dialect whose `ExternalID` differs from the file stem.

### [WARNING] A Claude Code log text changed (FR-026)

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/watcher.go:889`
- **Problem**: The old log line `"claude code root cannot be listed", "root", root` is now
  `"claude code folder cannot be listed", "dir", dir`. T007 asks that the Claude Code warning and
  failure log texts stay byte-equal, and FR-026 forbids observable changes. All other log texts
  keep their wording through `logName()`.
- **Recommendation**: Keep the old text and key for depth 0 (the root), and use the new text only
  for sub-folders. Or record the change as an accepted exception in the spec.

### [WARNING] The shared engine checks the concrete Claude Code dialect type

- **Category**: Maintainability
- **File**: `internal/collector/claudecode/retention.go:816`
- **Problem**: `checkRetention` uses `if _, claude := d.(claudeDialect); claude && !isClaudeProjects(root)`.
  T007 says to call the retention check only through `Dialect.Retention`. The type check leaks
  dialect knowledge into the engine: a dialect that wraps or decorates the Claude Code dialect (a
  test fake, for example) loses the `.claude/projects` rule, and every new dialect rule would need
  another type check. The behavior for Claude Code itself is the same as before.
- **Recommendation**: Move the `isClaudeProjects(root)` check into `claudeDialect.Retention`
  (return "" when the root is not a `.claude/projects` folder) and remove the type assertion.
  The existing Claude Code retention tests then prove byte-equal behavior.

### [INFO] An idle log line still says "claude code" for every dialect

- **Category**: Maintainability
- **File**: `internal/collector/claudecode/idle.go:547`
- **Problem**: `"claude code run segment not rebuilt, closed as dialog"` is hard-coded. All other
  engine log texts now use `logName()`, so a Codex source will log this line as Claude Code.
- **Recommendation**: Use `c.logName()+" run segment not rebuilt, closed as dialog"`.

### [INFO] `lineID` decodes the line a third time and only tests call it now

- **Category**: Maintainability
- **File**: `internal/collector/codex/parse.go:188`
- **Problem**: `Parse` already decodes `lineHead` with the ordinal. `lineID` decodes the same line
  again. It has no production caller in Phase 2 (T017 will use it).
- **Recommendation**: In T017, pass the decoded `env.Ordinal` to `lineID` instead of the raw line.

### [INFO] Possible: a wrong type of an unused head field makes the whole line a parse error

- **Category**: Correctness
- **File**: `internal/collector/codex/parse.go:96`
- **Problem**: `lineHead` decodes `timestamp` as a string and `ordinal` as `*int64`. If Codex
  writes `ordinal` as a string or `timestamp` as a number, `json.Unmarshal` fails and a good line
  counts as `LineParseError`. This can raise a false format warning (FR-020: a missing or odd
  field should get a default value).
- **Recommendation**: Decode `type` first, or decode `timestamp`/`ordinal` as `json.RawMessage`
  and convert them leniently. Add one table row for each case.

### [INFO] Possible: default Codex roots can overlap

- **Category**: Correctness
- **File**: `internal/collector/codex/config.go:55`
- **Problem**: When `CODEX_HOME` points to `~/.codex` (the Codex default location), the roots
  `$CODEX_HOME/sessions` and `$HOME/.codex/sessions` expand to the same folder. `Discover`
  (`internal/collector/claudecode/discover.go:399`) then returns each file twice. The second
  pass is probably a no-op because the offset already moved, but it costs a second read and a
  duplicate watch.
- **Recommendation**: De-duplicate `expandedRoots()` by cleaned path (case-insensitive on Windows).

### [INFO] Possible: the seeded cwd is the redacted value, but the engine treats `Event.Cwd` as raw

- **Category**: Correctness
- **File**: `internal/collector/claudecode/build.go:322`
- **Problem**: `parserFor` seeds `ParserSeed.Cwd` from `meta_json.cwd`, which is redacted
  (`dialect.go:360`). When T017 emits events with that cwd, `buildItem` uses `ev.Cwd` as the raw
  cwd for `isExcludedCwd` and `resolveProject`. On a resumed pass a redacted cwd can fail to match
  `exclude_cwd`. The sticky `cwd_excluded` and the kept project limit the impact.
- **Recommendation**: In T017, keep this in mind: mark seeded values or let the engine prefer the
  stored decision; add a test for a resumed pass with an excluded cwd.

### [INFO] One extra item read per processed file, unused by Claude Code

- **Category**: Performance
- **File**: `internal/collector/claudecode/dialect.go:350`
- **Problem**: `parserFor` calls `Store.GetItem` for every processed file and every idle re-read.
  The Claude Code parser ignores the seed, so this read is waste for the existing source.
  `loadItem` later reads the same item again.
- **Recommendation**: Optional: skip the read when the dialect needs no seed, or reuse the item
  that `loadItem` loads.

### [INFO] Small Claude Code watcher behavior changes

- **Category**: Performance
- **File**: `internal/collector/claudecode/watcher.go:898`
- **Problem**: `watchBelow` now lists every project folder at start (one extra `ReadDir` per
  project, with no deeper watch for depth 1). On `Create` of a new project folder, files already in
  it are now recorded as dirty (`watcher.go:957`). Both are harmless and arguably better, but they
  are observable changes for Claude Code (FR-026), and no test covers them.
- **Recommendation**: Do not list a folder whose children cannot be watched or recorded
  (`depth+1 > MaxDepth` and `record == false`); note the new record-on-create behavior in the spec.

## Phase 2 scope notes

- The Codex parser in `parse.go` returns no events (`mapEvents` is a stub). This is by design:
  the item mapping is T017 in Phase 3. The line classes and parser state match T010/T011.
- `ItemStream` as `meta_json.item_stream`: stored only when true, kept sticky because
  `buildItem` starts from the old meta, and fed back through `ParserSeed.ItemStream`. Tests in
  `dialect_test.go` cover the seed and the sticky flag.
- FR-026: the only edits to existing tests are the `lineKind` → `LineKind` rename. No expectation
  changed.
- `.go-arch-lint.yml`: the `collector` self-dependency has a reason and an approval date.

## Positives

- The seam is small and matches `contracts/collector-api.md`; a nil `Options.Dialect` keeps the
  Claude Code path.
- One parser per pass with a seed from the stored item solves the "pass starts at open_offset"
  problem (research R5), also for the idle re-read.
- Line counters stay per physical line when a line gives several events.
- `ParseConfig` errors carry no input text; config, dialect and parser have table tests.
- `QuietMissingRoots` and `ExcludeCwdGlob` have tests that fail when the caller does not use them
  (`TestQuietMissingRoots`, `TestSyncExcludeCwdGlobWired`, codex `TestNewDefaultRootsMissingNoWarning`).
- Tests use short temp dirs (`os.MkdirTemp("", "kb")`), fake dialects and an injected clock.

REVIEW_RESULT: critical=0 warning=4 info=7 report=specs/013-more-agent-collectors/reviews/phase-2-workflow-kit-review.md
