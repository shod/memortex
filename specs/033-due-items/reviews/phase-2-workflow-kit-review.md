# Code Review: Phase 2

**Date**: 2026-11-29
**Feature**: specs/033-due-items
**Scope**: git diff 033-due-items...HEAD (commits faad734 T003, 76b8a3f T004, 78cbe2e T005,
cd89bb0 T006, d5abf97 T007)
**Files reviewed**: 10 (`internal/config/config.go`, `internal/config/config_test.go`,
`internal/config/due.go`, `internal/config/due_test.go`, `internal/config/template.toml`,
`internal/config/testdata/template_keys.txt`, `internal/store/due.go`, `internal/store/due_test.go`,
`internal/mcpserver/due.go`, `internal/mcpserver/server.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A NULL item title fails the whole DueNotes call

- **Category**: Correctness
- **File**: `internal/store/due.go:53` (scan at `internal/store/due.go:90`)
- **Problem**: `items.title` is a nullable column (`internal/store/migrations/0001_init.sql:86`),
  and `upsertItemTx` stores an empty title as NULL (`NULLIF(?, '')`,
  `internal/store/collector.go:196` and `:209`). `dueNotesSQL` selects `i.title` without
  `COALESCE`, and `rows.Scan` reads it into a `string`. One row with a NULL title gives a scan
  error, and `DueNotes` returns an error for all notes. Later, `list_due`, `memortex due` and the
  `status` overdue count (T021 calls `DueNotes(ctx, "all")`) all fail because of one row. The
  markdown collector always sets a title today (`titleOf` falls back to `path.Base`,
  `internal/collector/markdown/collector.go:801`), so the risk is low now. But `ApplyDocUpdate` is
  a public store API that accepts an empty title. The same query already guards `i.url` with
  `COALESCE`, and T005 asks that one bad row does not fail the call.
- **Recommendation**: select `COALESCE(i.title, '')`. Add one row with an empty title to
  `TestDueNotesBrokenMeta` or a new test. SelectDue (T014) already has to fall back to the file
  name for an empty title (FR-011).

### [INFO] Field names with outer spaces pass the check and are stored with the spaces

- **Category**: Correctness
- **File**: `internal/config/due.go:151`
- **Problem**: possible problem. The check trims the value for the minimum length (line 147), but
  line 151 stores the value without the trim. `date_field = " due "` is accepted and gives the
  frontmatter key `" due "`. No note has this key, so the due list is empty without an error. The
  `[markdown]` table trims its `path` value (`internal/config/markdown.go:223`).
- **Recommendation**: store `strings.TrimSpace(*f.in)`, or reject a value whose trimmed form is
  not equal to the value. Add one test case for the chosen rule.

### [INFO] The test name promises a nil check that the test does not do

- **Category**: Test quality
- **File**: `internal/config/due_test.go:105`
- **Problem**: `TestDueClosedStatusesEmptyIsNotNil` checks only `len(...) == 0`. A nil slice also
  passes. The real nil-versus-empty check is in `TestDueOverrides` ("closed_statuses empty",
  line 75), because `reflect.DeepEqual` tells `nil` from `[]string{}`. The extra test adds no
  coverage, and its name is not true.
- **Recommendation**: add `cfg.Due.ClosedStatuses == nil` as a failure condition, or remove the
  test and keep the table case.

### [INFO] Two copies of the due defaults with no test that ties them

- **Category**: Maintainability
- **File**: `internal/mcpserver/due.go:16` (and `internal/mcpserver/due.go:58`)
- **Problem**: `mcpserver` copies the seven `[due]` defaults from `internal/config/due.go`,
  because the architecture does not allow `mcpserver` to import `config` (research R5). This
  copy is correct now. But no test fails when one copy changes and the other does not. The MCP
  server uses its own defaults when the app does not pass `WithDueSettings`, so a drift gives
  different results in tests and in tools.
- **Recommendation**: in T017, add a test in `internal/app` (it can import both packages) that
  builds `mcpserver` settings from `config` defaults and compares them with the tool defaults,
  for example through an exported `mcpserver.DefaultDueSettings()`.

### [INFO] Stub line with no purpose in SelectDue

- **Category**: Maintainability
- **File**: `internal/mcpserver/due.go:147`
- **Problem**: `_, _ = parseDueDate(set.DateField)` passes the field name, not a frontmatter
  value, and ignores the result. It only keeps the stub "used" for the linter. It is acceptable
  in a stub, but it can stay by mistake.
- **Recommendation**: remove the line in T013/T014 when `SelectDue` calls `parseDueDate` on the
  real frontmatter value.

## Verification notes

- `mise exec -- go test ./internal/config ./internal/store ./internal/mcpserver -count=1 -p 2`
  passes. `go vet` on the same packages reports nothing.
- T003/T004: all defaults, overrides, error texts, positions (line and column, also for an
  indented key) and the unknown-key error match `contracts/config-due.md`. The template has the
  commented `[due]` table after `[[markdown.sources]]`, and `template_keys.txt` lists the seven
  keys.
- T005/T006: one SQL query, the scope filter in SQL (research R6), `MIN(cards.id)` through a
  subquery that uses the `UNIQUE (item_id, seq)` index of `cards`. The method only reads.
  `occurred_at` parsing uses `time.RFC3339Nano` like `internal/store/items.go:187`.
- T007: the JSON names of `DueItem` and `DueAnswer` match data-model.md. `days_left` is `*int`
  with `omitempty`, so `days_left = 0` (due today) still encodes. `items` is initialized to an
  empty slice. `WithDueSettings` exists, and `New` sets the defaults.

## Positives

- `resolveDue` follows the `[markdown]` pattern: a raw table with pointer fields, key positions
  through `tableKeyPosition`, and defaults applied after the parse. A key set to its zero value
  (`days = 0`, `closed_statuses = []`) is kept, not replaced by a default.
- `DefaultDueClosedStatuses` returns a new slice each time, so no caller can change the shared
  default.
- The field length check counts characters, not bytes, and a test proves it with `ä`.
- `DueNotes` skips a row with a broken `meta_json` or no `frontmatter` object and does not fail,
  as T005 asks. A test breaks one row by raw SQL to prove it.
- The store tests check real values: the exact `MIN(cards.id)`, `ChangedAt` in UTC, the scope
  filter for each scope, and the errors for `""`, `everyone` and `TEAM`.
- `mcpserver` does not import `config`. The architecture rule of research R5 holds.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/033-due-items/reviews/phase-2-workflow-kit-review.md
