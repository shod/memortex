# Code Review: Phase 8

**Date**: 2026-11-06
**Feature**: specs/004-claude-code-collector
**Scope**: git diff 004-claude-code-collector...HEAD (commits e723a9c, d43d220, edd1fa7; tasks T046–T050)
**Files reviewed**: 10
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Phase 8 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/004-claude-code-collector/tasks.md:199`
- **Problem**: T046–T050 (lines 199–203) are still `- [ ]`, but T046, T047 and T049 have commits,
  T048 is met (91.6% coverage of `internal/collector/claudecode`) and T050 results are below.
  Earlier phases (for example T040–T042) are marked `[x]`. The task list does not show the real state.
- **Recommendation**: Mark T046–T050 as `[x]` when the phase merges. Note for T048 that no code change
  was necessary.

### [INFO] Fast path and slow path differ for a line with a duplicate `message` key

- **Category**: Correctness
- **File**: `internal/collector/claudecode/parse.go:140`
- **Problem**: `typedLine.Message` is a pointer. When a line has two `message` objects,
  `encoding/json` decodes the second object into the same struct, so the fields merge.
  The slow path (and the code before T046) keeps only the last raw value.
  Checked with a scratch program: `{"message":{"content":"a"},"message":{"role":"r"}}` gives
  role `r` and content `"a"` in the fast path, and role `r` with no content in the slow path.
  For all other inputs the two paths give the same result: the head fields are loose and never fail,
  `content` stays raw bytes, a `null` or absent message gives `nil` in both paths, and a message of a
  wrong type makes the fast path fail and go to the slow path. `decodeContent` and `resultText` are
  shared, so string content and every `tool_result` shape go through the same code.
  Claude Code does not write duplicate keys, so the risk is low.
- **Recommendation**: Accept and document the difference, or set `tl.Message` to a fresh value per key
  (for example, decode `message` as `json.RawMessage` only when a duplicate key is found). A
  differential fuzz test (next finding) would catch this class of difference.

### [INFO] The fuzz test does not compare the fast path with the slow path

- **Category**: Test quality
- **File**: `internal/collector/claudecode/parse_test.go:208`
- **Problem**: `FuzzParseLine` checks only that blocks are empty for a kind other than `lineOK`.
  The claim of T046 is that `parseLine` and `parseLineSlow` give identical results. No test checks it
  for random input.
- **Recommendation**: In `FuzzParseLine`, also call `parseLineSlow(bytes.TrimSpace(line))` and compare
  the kind and the event with `reflect.DeepEqual`. Exclude or accept the duplicate-key case above.

### [INFO] `tool_result` content now decodes every nested value

- **Category**: Performance
- **File**: `internal/collector/claudecode/parse.go:120`
- **Problem**: `rawBlock.Content` is now `any`. A `tool_result` with image blocks (large base64
  `source.data`) or other non-text items is decoded into maps and strings that `resultText` then drops.
  Before T046, `[]rawBlock` decoding skipped unknown fields. Possible extra allocation for image-heavy
  sessions; the R4 benchmark uses only text results, so it does not show this.
- **Recommendation**: If image-heavy sessions show up as slow, use a small typed item struct
  (`type`, `text`) with a custom unmarshal that keeps the "non-object item gives empty text" rule.

### [INFO] Schema test compares object names only, not columns

- **Category**: Test quality
- **File**: `internal/store/schema_test.go:45`
- **Problem**: `schemaObjects` reads only `type` and `name` from `sqlite_master`. A missing or different
  column in `docs/design/schema.sql` (for example in the new `sync_runs` counters or
  `source_files.open_offset`) does not fail the test. By hand: `schema.sql` matches `0001_init.sql` +
  `0002_collector.sql` (4 `sync_runs` counters, `open_offset`, `source_warnings` with the same columns
  and `UNIQUE (source_id, kind)`, `user_version = 2`). Only the column position of `open_offset`
  differs, which is harmless.
- **Recommendation**: Also compare `pragma_table_info` (name, type, notnull, default) per table, sorted
  by column name.

## Positives

- The fast path removes the second pass over large strings and falls back to the old exact rules
  only when `message` has a wrong type. `TestParseLineMessageOfWrongType` pins the kinds for
  user, assistant, ignored, unknown and untyped lines and for a `null` message.
- `TestResultTextShapes` covers absent, string, mixed arrays with `nil`, non-object items, number and
  object content; the behavior matches the code before T046.
- The timing test gating is reasonable: `TestReopenOpenSegmentUnderLimit` runs only with `MEMORTEX_PERF`
  and outside CI (`bench_test.go:74`), `mise run test:perf` sets the variable, and the
  best-of-5 measurement after a warm-up reduces noise. The benchmark still runs with `-bench`.
  The gating is stricter than the T046 text ("skipped in CI"), and the deviation note in
  `docs/design/spec-collector-claude-code.md` documents it.
- The backfill test is skipped with `-short` and checks `Partial`, `ItemsSeen`, `mtime`, progress
  and `HeapInuse` after GC.
- The docs match the code: watcher quiet time 5 s and idle request every 60 s (`watcher.go:19`),
  warning kinds (`store/warnings.go:21`), sticky `cwd_excluded` (`build.go:25`), mirror files
  (`collector.go:377`) and migration 0002 contents.

## T050 quickstart results

Run on 2026-11-06 on Windows 11.

- `mise run check`: exit 0, all steps passed. The renovate-config step prints a `re2.node` module error
  to the log, but it validates the config successfully.
- `mise run test` (`go test ./...`): exit 0, all packages ok.
- `mise run test:perf`: reopen of a 20 MB open segment, best of 5 = 226.9 ms (limit 300 ms).
  Known risk: a dialog-heavy 20 MB segment takes about 2.1 s, mostly in redaction.
- T047 backfill: 1000 sessions in one `SyncFull` in about 10.5 s, `HeapInuse` 1.6 MB after GC
  (limit 100 MB).
- T048 coverage: `internal/collector/claudecode` 91.6%
  (`go test -short -cover ./internal/collector/...`), above the 80% gate.
- `graphify update .`: ok.
- Open decision: `sync_runs` does not store the unrecognized-line count. This needs a migration.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/004-claude-code-collector/reviews/phase-8-workflow-kit-review.md
