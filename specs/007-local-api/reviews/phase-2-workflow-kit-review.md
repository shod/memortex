# Code Review: Phase 2

**Date**: 2026-11-07
**Feature**: specs/007-local-api
**Scope**: git diff 007-local-api...HEAD (commits 9560357 T005, 8a7019b T006)
**Files reviewed**: 4 (`internal/api/deps.go`, `internal/api/respond.go`, `internal/api/server.go`, `internal/api/server_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] ReadTimeout cancels the request context of long-lived handlers after 10 s

- **Category**: Correctness
- **File**: `internal/api/server.go:79`
- **Problem**: `http.Server.ReadTimeout` (10 s) sets a connection read deadline that stays active while the handler runs. In `net/http`, the background read of the connection then fails with a timeout and calls `cancelCtx()`, so `r.Context()` of any request that runs longer than 10 s is cancelled. The `/events` stream (T031) is long-lived and will see its context end about 10 s after it starts, unless the handler clears the read deadline. `withWriteDeadline` already skips `/events` for the write side, but nothing covers the read side. The contract (`contracts/access.md` §Timeouts) only exempts `/events` from the write timeout, so this gap is easy to miss in T031.
- **Recommendation**: In the `/events` handler (T031), call `http.NewResponseController(w).SetReadDeadline(time.Time{})` before the stream loop, or clear it in a server-level wrapper for `/events` next to `withWriteDeadline`. Add a T024 test case that keeps a stream open longer than `ReadTimeout` (or make the timeout injectable for the test).

### [INFO] 501 stub answers carry code `internal` with message "internal error"

- **Category**: Spec compliance
- **File**: `internal/api/server.go:27`
- **Problem**: `notImplementedCode = apiproto.CodeInternal` gives a 501 status with code `internal`. Clients and tests cannot tell a stub route from a real internal failure. This is temporary (handlers arrive in later phases), so the impact is low.
- **Recommendation**: Accept as temporary, or make sure every stub is replaced before the feature merges (a test that no route answers 501 in Phase 8 would catch a leftover).

### [INFO] Panic recovery writes a second header when the handler already wrote one

- **Category**: Correctness
- **File**: `internal/api/server.go:202`
- **Problem**: Possible: if a handler panics after it wrote headers or part of a body, `writeError` calls `WriteHeader` again ("superfluous WriteHeader") and appends a JSON body to the partial answer. The client gets a 200 with a broken body. The panic is also not logged anywhere, so an operator cannot see that it happened.
- **Recommendation**: When the middleware chain adds a status-recording writer (T013 request log), skip `writeError` if headers were already sent, and log one error line with the route pattern only (no panic value, per constitution II).

### [INFO] Unclean paths get a non-JSON 301 redirect from ServeMux

- **Category**: Correctness
- **File**: `internal/api/server.go:58`
- **Problem**: Possible: `http.ServeMux` redirects unclean paths (for example `//status` or `/a/../status`) with a 301 and an HTML body before the catch-all runs. This is not a JSON answer and not one of the documented errors in `contracts/http-api.md`.
- **Recommendation**: Low priority. If strict JSON answers matter, check `path.Clean(r.URL.Path) != r.URL.Path` in a wrapper and answer 404 `not_found`.

### [INFO] 405 tests check only that `Allow` is not empty

- **Category**: Test quality
- **File**: `internal/api/server_test.go:74`
- **Problem**: `TestWrongMethodIs405WithAllow` asserts `Allow != ""`. A wrong method list (for example a missing `PATCH` on `/settings`) would still pass.
- **Recommendation**: Assert the exact value per case, for example `GET, HEAD` for `/status`, `GET, HEAD, PATCH` for `/settings`, `POST` for `/sync`.

### [INFO] Timeouts, write deadline and base-context cancel are not tested

- **Category**: Test quality
- **File**: `internal/api/server.go:141`
- **Problem**: T006 asks for the `http.Server` timeouts, the 30 s write deadline and a base context that `Shutdown` cancels first (research R13). No test checks these values or that a handler sees its context end on `Shutdown`. T024 will cover the stream case later, but the server-level behavior has no direct test now.
- **Recommendation**: Add a test that registers a blocking handler via `withExtraRoute`, calls `Shutdown`, and checks that the handler context ends and `Shutdown` returns before its deadline. Optionally assert `s.srv` timeout fields in a white-box test.

### [INFO] `joinMethods` duplicates `strings.Join`

- **Category**: Maintainability
- **File**: `internal/api/server.go:182`
- **Problem**: The function builds the string by hand with `+=`; `strings.Join(methods, ", ")` does the same.
- **Recommendation**: Replace with `strings.Join`.

## Positives

- Error messages are fixed per code and never echo input; the panic test checks that the panic value does not leak (FR-040, constitution II).
- The catch-all route computes `Allow` from the real mux patterns, so the 405 list stays in sync with the route table.
- `Serve`/`Shutdown` handle both shutdown paths (context end and explicit `Shutdown`), with a bounded grace period and a fallback `Close`.
- `Deps` keeps the server free of imports of the daemon packages; the test seam `withExtraRoute` is unexported and documented.
- Tests follow test-first order (T005 red stub, T006 green) and use `t.Context()` and loopback listeners only.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/007-local-api/reviews/phase-2-workflow-kit-review.md
