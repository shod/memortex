# Code Review: Phase 2

**Date**: 2026-11-07
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (tasks T004–T012, 9 commits)
**Files reviewed**: 18 (go.sum excluded)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 2 | 0 | 2 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 1 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **2** | **1** | **5** |

## Must fix (CRITICAL)

1. The "database not found" error shows the profile file path, not the database path — `internal/app/mcp.go:46`
2. `limit` 0 and `days` 0 are taken as "not set" instead of an input error — `internal/mcpserver/input.go:40`

## Findings

### [CRITICAL] The "database not found" error shows the profile file path, not the database path

- **Category**: Spec compliance
- **File**: `internal/app/mcp.go:46` (with `internal/mcpserver/server.go:177`)
- **Problem**: `mcpCommand` passes `profilePath` (`<config folder>/profile.md`) as the `path` argument of `mcpserver.New` (line 48). `Server.errorText` uses `s.path` in the text `brain database not found at <path>; start the daemon: memortex run`. So a real user without a database gets `brain database not found at C:\...\memortex\profile.md`. FR-005 and `contracts/mcp-tools.md` §Errors require the message to name the database path. The `mcpserver` tests (`server_test.go:85`, `:124`) pass a database path, so they do not catch the wrong wiring in `app`. The tasks file also gives the same `path` argument two meanings (T007: database path in the error; T017/T022: profile path for `about_me`).
- **Recommendation**: Pass `config.StorePath(dataDir)` as the database path. Give the profile path to the server through a separate parameter or an `Option` (for example `WithProfilePath`), so T022 can use it without a conflict. Add an `app`-level test (or the T030 subprocess test case "no database") that checks the database path in the error text.

### [CRITICAL] `limit` 0 and `days` 0 are taken as "not set" instead of an input error

- **Category**: Spec compliance
- **File**: `internal/mcpserver/input.go:40` (also `input.go:54`; input structs `internal/mcpserver/server.go:48`, `:59`, `:60`; tests `internal/mcpserver/input_test.go:41`, `:63`)
- **Problem**: The spec says "`limit` is 0, negative or above the maximum (50): the tool returns an input error" (Edge Cases) and US4 scenario 4 says `days` 0 gives an input error with the allowed range. The input structs use plain `int` with `omitempty`, and `checkLimit`/`checkDays` return the default for 0. An explicit `"limit": 0` or `"days": 0` from the agent therefore silently uses the default. The handlers cannot tell "not sent" from "sent as 0". T013 ("`limit` 0 and 51 give input errors") and T025 (`days` 0 → input error) will fail against this design.
- **Recommendation**: Use `*int` for `Limit` and `Days` in `searchInput` and `recentInput` (nil = not set). Change `checkLimit`/`checkDays` to take `*int` and return an error for 0. Replace the "unset uses default" table rows with a nil case and add a 0 → error case.

### [WARNING] Unknown store errors are hidden and never logged

- **Category**: Maintainability
- **File**: `internal/mcpserver/server.go:184` (and `internal/app/mcp.go:31`, the stderr logger was removed)
- **Problem**: Every error that is not a user error, a missing file, a schema mismatch or a cancel becomes the fixed text `brain database error: could not read the database`. The real cause is not written anywhere: `mcpCommand` no longer builds the `logModeMCP` stderr logger, and `mcpserver` has no logger. The tasks file says "Logs go to the stderr logger of `logModeMCP`". A locked file, a corrupt database or a permission problem cannot be diagnosed by the user.
- **Recommendation**: Keep the `logModeMCP` logger in `mcpCommand`, pass it to `mcpserver.New` (for example through an `Option`), and log the error kind and the safe error text to stderr in `errorText`'s default branch. Do not log card text (log rule).

### [INFO] `get_card` store queries do not filter by namespace

- **Category**: Spec compliance
- **File**: `internal/store/mcpread.go:171` (also `:132`, `:198`)
- **Problem**: FR-008 says every tool works only on the `personal` namespace. `CardDetail`, its related-cards query and `ShortCardsByID` have no namespace filter, so a card or a related card of another namespace would be returned. Today only `personal` exists (OOS-3), so there is no effect yet. The store contract also has no `ns` argument here.
- **Recommendation**: Possible future gap: add a namespace check in the `get_card` handler (T024) or an `ns` argument to these methods before a second namespace appears.

### [INFO] Wrong `@spec` IDs in the new `mcpserver` code

- **Category**: Spec compliance
- **File**: `internal/mcpserver/format.go:18` (also `format.go:40`, `types.go:6`, `types.go:46`, `types.go:69`, `input.go:26`, `:38`, `:52`, `:66`, `:82`)
- **Problem**: The tags point to IDs that mean something else in this spec: short-card code is tagged `FR-001` (the STDIO command; short card is `FR-050`), `FullCard` is tagged `FR-002`, `ActiveProject` `FR-004`, and all input checks `FR-005` (input rules are `FR-010`, `FR-020`, `FR-030`). Traceability from code to spec is misleading.
- **Recommendation**: Retag: short card/format → `FR-050`, `FR-053`; `FullCard` → `FR-021`; `ActiveProject` → `FR-042`; input checks → `FR-010`, `FR-020`, `FR-030`, `FR-006`.

### [INFO] The opened store is never closed

- **Category**: Correctness
- **File**: `internal/mcpserver/server.go:40`
- **Problem**: The cached `*store.Store` has no close path: `Server` has no `Close`, and `Run` does not close it when the session ends. The process exits right after, so there is no real leak today, but tests and any future in-process reuse keep the SQLite handles open.
- **Recommendation**: Close the cached store after `s.mcp.Run` returns (or add `Server.Close` and call it from `mcpCommand`).

### [INFO] Possible broken layout for multi-line summaries

- **Category**: Correctness
- **File**: `internal/mcpserver/format.go:47`
- **Problem**: Possible: `formatShortCard` indents only the first summary line. A summary with newlines (for example a profile card found by `search`, whose summary is the section text) prints its later lines at column 0, where they can look like separate entries.
- **Recommendation**: Replace newlines in the short-card summary with spaces, or indent every line.

### [INFO] Test swaps global `os.Stdin`/`os.Stdout`

- **Category**: Test quality
- **File**: `internal/app/cli_test.go:204`
- **Problem**: `TestMcpEmptyStdinExitsZero` replaces the process-wide `os.Stdin` and `os.Stdout`, because `mcpCommand` uses `&mcp.StdioTransport{}` and ignores `env.Stdout`. The test is safe only while no test in the package runs in parallel with it.
- **Recommendation**: Optional: build the transport from injected streams (for example `mcp.IOTransport` over `env`-provided reader and writer) so tests do not touch globals.

## Positives

- The lazy store open caches only a successful open and is covered by a retry test (`TestFailedOpenIsRetried`).
- `SchemaMismatchError` keeps `errors.Is(err, ErrSchemaMismatch)` and `ErrSchemaTooNew` behavior, with a test for both.
- Error mapping never echoes card text or SQL; default errors use a fixed safe text.
- Store queries are single queries with bound parameters; `ShortCardsByID` builds only placeholders; `ActiveProjects` uses window functions as planned.
- Store tests cover order, inclusive `since`, unknown slug, `ErrNotFound`, related-card limit and a `ReadOnly` store.
- Golden files pin the short-card text form, including the no-project case and the 400-rune cut with Cyrillic.
- `mcp` exit codes (0 on EOF/signal, 2 on extra args, 3 on config error) match `contracts/cli-mcp.md`, and no logs folder is created.

REVIEW_RESULT: critical=2 warning=1 info=5 report=specs/006-mcp-server/reviews/phase-2-workflow-kit-review.md
