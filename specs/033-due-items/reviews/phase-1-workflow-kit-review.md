# Code Review: Phase 1

**Date**: 2026-11-29
**Feature**: specs/033-due-items
**Scope**: git diff 033-due-items...HEAD (commits 62bc929 T001, 2f12165 T002)
**Files reviewed**: 2 (`internal/store/due.go`, `internal/store/due_fixture_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Fixture scope set by raw SQL can be reset by a scope refresh

- **Category**: Test quality
- **File**: `internal/store/due_fixture_test.go:93`
- **Problem**: possible problem for later tasks. `seedDueNotes` sets `items.scope` and
  `cards.scope` with a direct `UPDATE` (lines 93-96 and 116-120). The store computes scope from
  folders and repos with `itemsScopeSQL` (`internal/store/scope.go:408`). `MoveDoc` calls
  `refreshItemScopeTx` (`internal/store/docs.go:354`), and the full refresh
  (`internal/store/scope.go:472`) runs the same SQL. Either call puts a "team" note of the
  fixture back to "personal". T023 uses `MoveDoc` on fixture notes. A later test that combines
  `Scope: "team"` with a move or a scope refresh gets a wrong scope without a clear failure.
- **Recommendation**: add one sentence to the `dueSeed.Scope` comment. It must say that the
  scope is a forced value and that a move or a scope refresh recomputes it. T025 already uses a
  real `sources.yaml` for the scope proof, so no code change is necessary now.

### [INFO] Fixture self-test does not check all fields that T005 reads

- **Category**: Test quality
- **File**: `internal/store/due_fixture_test.go:172`
- **Problem**: `TestSeedDueNotes` checks kind, scope, meta, stale, enabled and the card count.
  It does not check `items.occurred_at` (the future `DueNote.ChangedAt`), `items.url` (`Path`),
  the title, the source name, or that the session item belongs to a `claude_code` source.
  T005 and T022 depend on these values. If `ApplyDocUpdate` changes how it stores them, the
  fixture test stays green and the failure shows up later in a less clear place.
- **Recommendation**: optional. Add `i.occurred_at`, `i.url` and `src.name`/`src.kind` to the
  query in `read`, and compare them with the seed values.

### [INFO] Fact (a) names the wrong place for the source kind

- **Category**: Maintainability
- **File**: `internal/store/due.go:7`
- **Problem**: the comment says "the markdown collector registers its sources with the kind
  markdown". The collector package does not do this. `internal/app/markdown.go:23`
  (`markdownKind`) and `internal/app/markdown.go:63` register the source rows. The fact is
  true, but a reader who looks in `internal/collector/markdown` does not find it.
- **Recommendation**: change the reference to `internal/app/markdown.go` (`markdownKind`).

## Verification notes

The review checked the four T001 facts against the code:

- (a) `ApplyDocUpdate` writes `Kind: "file"` (`internal/store/docs.go:99`). The source kind
  is `"markdown"` (`internal/app/markdown.go:23`). True.
- (b) `occurred_at` changes through `upsertItemTx` (`internal/store/collector.go:208-214`).
  For file items, only `ApplyDocUpdate` calls it (`internal/store/docs.go:141`). The other
  callers are `profile.go` and `syncimport.go`, which write other item kinds. `touchFile`
  (`internal/collector/markdown/changes.go:595`) only calls `UpsertSourceFile`. `MoveDoc`
  (`internal/store/docs.go:343-345`) does not set `occurred_at`. The collector passes the file
  mtime (`internal/collector/markdown/collector.go:706-709`). True.
- (c) `nodeValue` returns `n.Value` for `!!timestamp` (`internal/collector/markdown/frontmatter.go:185-186`). True.
- (d) `frontmatterMeta` stores `{"frontmatter": masked}` or `{"frontmatter_error": pos}`
  (`internal/collector/markdown/frontmatter.go:276`, `:288`). True.

`mise exec -- go test ./internal/store -run TestSeedDueNotes -count=1` passes.

## Positives

- T001 records each research fact with the exact function and file. Later tasks can check the
  facts again fast. The task rule "stop if a fact is false" did not trigger, and the facts hold.
- `seedDueNotes` uses the real write paths (`ApplyDocUpdate`, `MarkDocsStale`, `CreateCard`),
  not raw inserts, so the fixture data has the same shape as collector data.
- The fixture has guards with clear messages: duplicate paths and a card count outside 0..2.
- The session item has a `due`-like frontmatter in `meta_json`. This is a good negative case:
  a query that forgets the `kind = 'file'` or source-kind filter will fail.
- The disabled source exists only when a note asks for it, so other tests keep a small store.
- The helper reuses the existing test helpers (`applyDoc`, `docParts`, `sha256Hex`, `execSQL`,
  `openProjectsStore`, `collectorBase`) and adds no second way to do the same thing.
- Scope matches tasks.md: no production code besides the comment block (T001), and the helper
  covers every option that T002 lists.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/033-due-items/reviews/phase-1-workflow-kit-review.md
