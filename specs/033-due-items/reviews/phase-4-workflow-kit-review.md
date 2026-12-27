# Code Review: Phase 4

**Date**: 2026-11-29
**Feature**: specs/033-due-items
**Scope**: git diff 033-due-items...HEAD (T018, T019, T020, T021)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] CLI filter test seeds UTC dates but the command counts days in the local zone

- **Category**: Test quality
- **File**: `internal/app/due_cli_test.go:72` (assertion at `internal/app/due_cli_test.go:218`)
- **Problem**: `dueCLISeed` builds the due dates from `time.Now().UTC()`. `Server.Due` uses the
  server clock (`time.Now()`, local zone), and `SelectDue` counts calendar days in the zone of
  "today" (research R4). In a zone east of UTC, between local midnight and UTC midnight (for
  example 00:00-03:00 in UTC+3), the local date is one day after the UTC date. Then `soon.md`
  (UTC +2 days) is local +1 day and falls into `--days 1`, so `a.Total` is 3, not 2, and
  `TestDueCLIFiltersReachSharedCall` fails. The test depends on the time of day and the machine
  zone. `TestDueCLIMatchesSharedCall` is not affected, because it compares with a reference
  call at the same moment. The status tests (`status_due_test.go`) use the local `time.Now()`
  and are correct.
- **Recommendation**: Seed the dates from the local date (`time.Now()` without `.UTC()`), as
  `dueStatusDate` does, or give the server a fixed clock in the test.

### [INFO] Possible: a store read error of the due count now fails the whole status

- **Category**: Correctness
- **File**: `internal/app/status.go:711`
- **Problem**: Possible. `dueStatus` returns the error of `Store.DueNotes` to `fillStoreStatus`,
  so `memortex status` and `GET /status` fail as a whole. `DueNotes` returns an error on one row
  with a bad `occurred_at` (`internal/store/due.go:101`). A diagnostic command then loses all
  other lines because of one extra summary line. The pattern matches `markdownStatus`, so this
  is consistent with the current code.
- **Recommendation**: Consider leaving `r.Due` nil (or logging a warning) when the due count
  fails, so the rest of the status stays visible.

### [INFO] The due count scans and decodes every markdown note on each status call

- **Category**: Performance
- **File**: `internal/app/status.go:763`
- **Problem**: Each `memortex status` and each `GET /status` reads all active markdown notes and
  decodes their `meta_json` to count the overdue ones. This is the design of research R10 and is
  fine for a typical notes folder. If the tray or another client polls `GET /status` often,
  the cost grows with the note count.
- **Recommendation**: No change now. Watch the status latency with large note folders; a cached
  count from the collector is an option later.

### [INFO] The "status output is the same as before" check is weaker than the task text

- **Category**: Test quality
- **File**: `internal/app/status_due_test.go:256`
- **Problem**: T019 asks that, without a markdown source, "the full text output equals the
  output of the same store before this feature". The test checks only that the text has no
  `due:`, `overdue` or `Markdown sources` text. The test comment says this. A future change that
  adds other lines would not be caught here.
- **Recommendation**: Optional: compare the full text with a golden output of the
  `seedStatusStore` store (with time fields masked), or note in tasks.md that the absence check
  is the accepted form.

### [INFO] Zero-value fallback in `dueStatus` exists only for test configs

- **Category**: Maintainability
- **File**: `internal/app/status.go:760`
- **Problem**: `config.Resolve` always fills `cfg.Due` with `defaultDue()`
  (`internal/config/config.go:796`), so `due.DateField == ""` happens only for configs built as
  literals in tests (`statusConfig`). The MCP path (`newMCPServer` -> `dueSettings`) has no such
  fallback, so the two callers of the shared selection treat a zero `config.Due` differently.
- **Recommendation**: Optional: move the fallback into `dueSettings` so both paths behave the
  same, or let the tests set `cfg.Due` explicitly.

### [INFO] `memortex due` prints an extra empty line at the end

- **Category**: Maintainability
- **File**: `internal/app/due_cli.go:50`
- **Problem**: `formatDueText` already ends with `\n` (`internal/mcpserver/due.go:210`), and
  `printMemoryAnswer` prints it with `Fprintln`, so the plain output ends with an empty line.
  The other read commands (for example `recent`) do not end their text with `\n`, so they print
  no empty line. The test hides it with `strings.TrimRight` (`internal/app/due_cli_test.go:176`).
- **Recommendation**: Optional: trim the trailing newline before `printMemoryAnswer`, or accept it
  and note it in `contracts/cli-due.md`.

## Positives

- `memortex due` calls the same `Server.Due` as `list_due`, so FR-021/FR-024 hold by
  construction; the tests compare the CLI output with that shared call for ten filter sets.
- The command reuses `openMemoryServer`, `memoryIntFlag`, `printMemoryAnswer` and
  `srv.ErrorText` exactly like `recent`; no second way to do the same thing.
- The status count reuses `mcpserver.SelectDue` with `days` 0 and scope `all`, so the number
  matches `counts.overdue` of the tool (research R10).
- `Status.Due` is a pointer with `omitempty`, so old clients and stores without a markdown source
  see no change (SC-005); tests cover the absent case and the case where the last source is
  removed.
- Both the status and the CLI open the store read-only (constitution IV); no collected text
  goes to a new output path (constitution II).
- Error tests cover bad `--days`, `--limit`, `--scope`, an extra argument, a missing store and
  an empty list, in both plain and `--json` mode.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/033-due-items/reviews/phase-4-workflow-kit-review.md
