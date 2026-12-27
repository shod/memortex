# Code Review: Phase 3

**Date**: 2026-11-07
**Feature**: specs/007-local-api
**Scope**: git diff 007-local-api...HEAD (commits d5a4e9c T007, 5606cbe T008, 3eb9fc3 T009, 93aa01d T010, 0e99b11 T011, cc3f914 T012, 94e0884 T013, 1d35848 T014, 74ee846 T015, 0a3d041 T016, 3575cd5 T016 test fix). Commit 928c55d (project status reporting) is unrelated to the feature and is excluded from the review.
**Files reviewed**: 17 (`internal/api/{token,middleware,handlers_read,server}.go` and tests, `internal/api/testdata/status.golden.json`, `internal/apiclient/client.go` and test, `internal/app/{api,run,runinfo,status}.go`, `internal/app/api_test.go`, `cmd/memortex/main_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] API stop gets the full shutdown_timeout, not the remaining time

- **Category**: Spec compliance
- **File**: `internal/app/run.go:419`
- **Problem**: T016 says: "stop it first on shutdown with the remaining `shutdown_timeout`". The code gives the API a fresh `context.WithTimeout(..., cfg.ShutdownTimeout)`. After that, `lc.Stop` waits for jobs with its own full `cfg.ShutdownTimeout` (`internal/app/lifecycle.go:186`). With an open API request and a slow job, the daemon stop can take up to 2 × `shutdown_timeout`. This breaks the shutdown budget of feature 002. `TestAPIStopWithOpenRequest` does not catch it, because the test has no running job and allows a 2 s margin.
- **Recommendation**: Compute one deadline (`time.Now().Add(cfg.ShutdownTimeout)`) at the start of the stop sequence. Give the API a context with this deadline, and give the lifecycle only the time that is left (for example, pass the remaining duration or a deadline to `lc.Stop`). Add a test with an open API request and a job that ignores cancel.

### [INFO] run.json gets fields that the contract does not define

- **Category**: Spec compliance
- **File**: `internal/app/runinfo.go:34`
- **Problem**: `contracts/status-delta.md` adds only `api_addr` to `run.json`. The code also writes `api_state` and `api_reason`, so that the `status` process can show `API: failed (<reason>)`. The comment documents the choice, but the contract is now out of date.
- **Recommendation**: Add `api_state` and `api_reason` to `contracts/status-delta.md` §`run.json` (or record the decision in `research.md`).

### [INFO] status shows "off (api_port = 0)" when the API state is unknown

- **Category**: Correctness
- **File**: `internal/app/status.go:275`
- **Problem**: `apiFromRunInfo` returns `off` for every case that is not `on` or `failed`: run.json cannot be read, or the daemon is still starting and has not published the API state yet. `apiStatusText` then prints `off (api_port = 0)`, which is possibly wrong when `api_port` is not 0.
- **Recommendation**: Return `off` only when `cfg.APIPort == 0`. In the other cases show an unknown state (for example `API: -`) or `starting`.

### [INFO] Discover accepts an empty token file

- **Category**: Correctness
- **File**: `internal/apiclient/client.go:98`
- **Problem**: When `api.token` is empty or whitespace only, `Discover` returns an `Endpoint` with an empty token. Every later call then fails with `ErrUnauthorized`, which tells the caller to call `Discover` again, and the result is the same. Possible retry loop in clients.
- **Recommendation**: Return a clear error (or `ErrNotRunning`) from `Discover` when the trimmed token is empty.

### [INFO] Chunked bodies over 64 KB are not rejected by the middleware itself

- **Category**: Correctness
- **File**: `internal/api/middleware.go:84`
- **Problem**: The 413 check in the middleware uses `r.ContentLength` (line 120). A chunked body has `ContentLength == -1`, so it passes; only `http.MaxBytesReader` stops it when a handler reads the body. No handler reads a body in this phase, so there is no defect now. Possible gap for the `PATCH /settings` and `POST /sync` handlers (T056).
- **Recommendation**: In the body-reading helper of T056, map `*http.MaxBytesError` to 413 `too_large`, and add a test with a chunked body over 64 KB.

### [INFO] Each GET /status opens the store again

- **Category**: Performance
- **File**: `internal/app/api.go:167`
- **Problem**: `statusSource.Status` calls `fillStoreStatus`, which opens the store read-only on every request. This reuses the `status` command logic (FR-010 "same data"), but a client that polls `/status` often (tray, TUI) opens and closes a SQLite connection each time.
- **Recommendation**: Accept for now. If polling cost shows up in the SC-004 idle check (T062), read through the daemon's open store or cache the report for a short time.

## Positives

- The request checks follow `contracts/access.md` exactly: order Host → Origin → token → size, `crypto/subtle.ConstantTimeCompare`, `WWW-Authenticate: Bearer` on 401, and an error body only.
- The warn throttle (one line per code per minute) uses an injectable clock and has a test; the debug log carries only method, route pattern, status and duration, and a test checks that the token, headers, query and body never reach the log.
- `LoadOrCreateToken` writes atomically (temp file + rename), uses `crypto/rand` 32 bytes with `RawURLEncoding`, keeps an existing token, and its errors never carry file content.
- `statusWriter` implements `Unwrap`, so `http.ResponseController` (write deadline, future SSE flush) keeps working behind the middleware.
- An API failure never stops the daemon: busy port, listen error and token error are logged once and shown in `status` text and JSON; daemon-level tests cover each case, loopback binding, `api_port = 0` and stop with an open request.
- The client maps dial errors to `ErrNotRunning`, 401 to `ErrUnauthorized` and error bodies to `*apiproto.APIError`; tests check that `Endpoint.String()` and error texts never contain the token.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/007-local-api/reviews/phase-3-workflow-kit-review.md
