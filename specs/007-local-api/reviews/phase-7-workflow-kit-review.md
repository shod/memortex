# Code Review: Phase 7 (US5 - A client controls the daemon)

**Date**: 2026-11-08
**Feature**: specs/007-local-api
**Scope**: git diff 007-local-api...HEAD (T043-T058: scheduler `WithPaused` and `TriggerSources`, carder `WithPaused`/`paused_user`/`Wake`, store `SetSettings`, settings registry and validation, `/sync`, `/sync/pause`, `/sync/resume`, `GET`/`PATCH /settings`, app wiring with the pause cache and `daemon.paused_since`, status `Paused:` line, client control calls)
**Files reviewed**: 28
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Checks: `go-arch-lint check` OK, `golangci-lint run` on `internal/api`, `internal/app`, `internal/carder`, `internal/store`, `internal/apiclient`, `internal/search`, `internal/collector` 0 issues.
Tests: `go test` on `./internal/api/...`, `./internal/app/...`, `./internal/carder/...`, `./internal/store/...`, `./internal/apiclient/...`, `./internal/search/...`, `./internal/collector/...` pass (including `TestIdleDaemonResources` in this run).
`-race` was not run: it needs cgo, which is off on this machine.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 1 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `PATCH /settings` can store a value that the real reader rejects

- **Category**: Correctness
- **File**: `internal/api/settings.go:207` (float), `internal/api/settings.go:232` (text)
- **Problem**: FR-023 wants a validated value to be the value the daemon uses. Two inputs pass validation but the reader falls back to its default:
  - Float: for `-0`, `-0.0` or `-0.00` (valid JSON numbers) the code strips the sign, `queue.ParseDecimal("0")` passes, `f = -0` is not `< 0`, and line 219 stores the raw text `"-0"`. `carder.ReadSettings` parses with `queue.ParseDecimal`, which rejects a sign, so `budget.daily_usd` falls back to 1.00 and `llm.price_*` to 0.10/0.50. A user who sets the cost limit to "zero" this way gets 200, `GET /settings` shows 0 (`wireValue` uses `strconv.ParseFloat`), and the carder still spends up to 1.00 USD a day.
  - Text: `llm.model` counts runes of the untrimmed string. `"   "` (1-100 spaces) passes; the carder trims (`internal/carder/settings.go:115`), gets `""` and uses `haiku`. `" opus "` is stored with spaces; the reader uses `opus`, while `GET /settings` shows `" opus "`.
- **Recommendation**: Store the normalized text, not the raw one: for float reject any leading `-` (all float minimums are 0) or store `strconv.FormatFloat(f, 'f', -1, 64)` after the range check; for text trim first, then check the length and control characters, and store the trimmed value.

### [WARNING] The drift test does not check the text that validation stores

- **Category**: Test quality
- **File**: `internal/app/settings_drift_test.go:66`
- **Problem**: `probesFor` writes texts that the test builds itself (`strconv.FormatFloat(min)`, `strings.Repeat("a", n)`), not the texts that `validateSettings` returns. So it proves that registry bounds match the readers, but not research R10's goal "a value accepted by the API is the value the daemon uses". It cannot catch the WARNING above (`-0`, spaces).
- **Recommendation**: Export a small test seam from `internal/api` (for example `api.NormalizeSetting(key string, raw json.RawMessage) (string, bool)` over `validateSettingValue`), feed it edge inputs (min, max, `-0`, `0.0`, `" x "`, each enum value) and store its output before calling the reader.

### [INFO] Carder `Wake` leaves the idle-wait goroutine alive for up to 60 s

- **Category**: Performance
- **File**: `internal/carder/carder.go:366`, `internal/app/carder.go:44`
- **Problem**: `carderClock.After` starts a goroutine and a ticker that end only when the ticker fires (`idleWait` = 60 s) or the daemon stops. When `Wake` ends the `select` early, that goroutine stays. Each pause or resume while the carder is idle adds one goroutine and one ticker for up to 60 s. A client that toggles the pause often (tray) raises the goroutine count; it is bounded in time, not leaked forever.
- **Recommendation**: Give the idle wait a cancel: for example a per-wait `done` channel (or a `context.WithCancel` around the wait) that `Run` closes after the `select`, or a `Clock.NewTimer` with `Stop`.

### [INFO] `TestIdleDaemonResources` flake is possibly not caused by Phase 7

- **Category**: Test quality
- **File**: `internal/app/idle_test.go:43`
- **Problem**: On the idle path, Phase 7 adds no goroutine: `newPauseCache` is synchronous, `isPaused`/`userPaused` only read an atomic, and `Wake` runs only after `SetPaused`, which the idle test never calls. The new daemon tests in `pause_test.go` run after `idle_test.go` (file order, no `t.Parallel`), so their goroutines cannot leak into it. The more likely cause is pre-existing: the baseline is taken in `afterReady`, before the carder reaches its first idle wait (the `carderClock.After` goroutine above, +1) and before the first scheduler pass may start a job goroutine; the count then grows by 1-3 with timing. Possible cause only; not reproduced.
- **Recommendation**: Take the baseline after the first `afterTick` (and after the carder state is `idle`), or compare against a goroutine count after a short settle loop.

### [INFO] A start can follow a pause answer by one pass

- **Category**: Correctness
- **File**: `internal/app/scheduler/scheduler.go:592`
- **Problem**: `plan` checks the pause before `ListSources`; `handleSources` checks it after `ListSources` (line 642) but before `start`. If `SetPaused(true)` returns 200 while a pass is between the check and `start`, one run can still start after the client saw "paused". The window is small (one SQLite read). Possible problem only.
- **Recommendation**: Check `isPaused` again right before each `start`, or accept and document it.

### [INFO] A full trigger queue gives 500 for `POST /sync`

- **Category**: Correctness
- **File**: `internal/app/scheduler/scheduler.go:544`
- **Problem**: `sendRequest` returns `errQueueFull` when 64 watcher triggers are queued; `schedulerSyncer.Sync` wraps it and the handler answers 500 `internal` with an error log. The condition is temporary, so 503 `unavailable` would fit better. Possible problem only.
- **Recommendation**: Map `errQueueFull` (exported as a sentinel) to `api`'s unavailable answer, or block on the send with `ctx`.

### [INFO] `GET /settings` reads 15 keys in 15 separate statements

- **Category**: Correctness
- **File**: `internal/api/handlers_control.go:191`
- **Problem**: The PATCH answer is not stale: `SetSettings` commits on the daemon RW handle before `writeSettings` runs, and every `GetSetting` on the RO handle is an autocommit read that sees the latest WAL commit. But the 15 reads are not one snapshot, so a parallel PATCH can give a mixed list. Possible problem only.
- **Recommendation**: Add a store read of all settings in one query (`SELECT key, value FROM settings WHERE key IN (...)`) and use it for the list.

### [INFO] `{"source": ""}` syncs all sources; a disabled source gives 202 with empty lists

- **Category**: Spec compliance
- **File**: `internal/api/handlers_control.go:99`, `internal/app/pause.go:305`
- **Problem**: The contract says `{}` means all sources. An explicit empty name is also treated as "all". A named source that exists but is disabled returns 202 with `started: []` and `busy: []`, not 404; the contract does not cover it.
- **Recommendation**: Answer 400 for `"source": ""`, and state the disabled-source case in `contracts/http-api.md`.

### [INFO] `daemon.paused_since` is only in `data-model.md`

- **Category**: Spec compliance
- **File**: `internal/app/pause.go:143`
- **Problem**: The second internal key is a sound choice: it is written in the same transaction as `daemon.paused` (`SetSettings`), it is outside the registry so `PATCH /settings` rejects it as unknown, a bad or blank value gives "since unknown", and pausing an already paused daemon keeps the first time. `data-model.md` documents it, but `contracts/status-delta.md` (`Paused: yes (since <time>)`) does not say where the time comes from or that it is UTC, and no test sends `daemon.paused_since` to `PATCH /settings`.
- **Recommendation**: Add one line to `contracts/status-delta.md` and one table row in `internal/api/settings_test.go` for `daemon.paused_since` as an unknown key.

## Points checked with care

- **`TriggerSources` concurrency**: the reply channel has a buffer of 1, so the `Run` loop never blocks on a caller that left on `ctx`. `sendRequest` checks `active` and sends under `trigMu`; `deactivate` clears `active` under the same lock and then drains the queue and closes each reply, so a request is either answered or closed (`errNoReply`), never lost. `handleSources` closes the reply on `beginPass` false and on a `ListSources` error, and calls `jobEnded` through `defer`. `busy` is read from the atomic of `sourceState`, so a source with a running job is never started twice. If `Run` panics without `deactivate`, the caller waits until its `ctx` ends; the HTTP client timeout bounds it.
- **Pause cache**: `Paused` is a lock-free atomic read for the scheduler and the carder. `SetPaused` holds `mu`, writes the store first and updates the cache after, so the cache never shows an unstored pause, and a store error keeps the old state. `wake` is set before the API starts and `Wake` never blocks.
- **Pause persistence and restart**: `newPauseCache` reads both keys at start; `"1"` is on, absent or other is off. While paused at start, `plan` returns before `ListSources`, so the first pass starts nothing and the due times stay; after resume the next tick starts due sources. The carder writes `paused_user` and keeps a running limit `ResumeAt` (and `loadPause` reads it back from `paused_user`), so a restart during a user pause still honors FR-013a. `status` reads the pause from the store, so the text, JSON and `GET /status` agree also when the daemon is down.
- **Settings validation**: int values must match `^-?\d+$` and are stored in canonical form (`FormatInt`); floats use `queue.ParseDecimal` (apart from the `-0` gap above); enums and text must be JSON strings; text rejects `unicode.IsControl` characters. Problem texts are fixed strings with the range or allowed values, never the value. 0 or more than 20 keys give 400. Budget keys, defaults and ranges come from `internal/queue`.
- **413**: the middleware wraps every body in `http.MaxBytesReader` (64 KB) and rejects a larger `Content-Length` early; `decodeBody` maps `*http.MaxBytesError` to 413 for a chunked body.
- **No error text in answers or logs**: handlers answer only fixed codes; `logInternal` logs the operation and the Go error type, not the text. Field problems echo only the key name, which the contract asks for.

## Positives

- `SetSettings` writes all pairs in one transaction in sorted key order, and the PATCH handler validates every field before any write, so one bad field changes nothing.
- The production readers now go through one function each (`search.ReadSettings`, `claudecode.ReadSettings`), so the drift test checks the code that `Search` and `loadRun` really use.
- `TriggerSources` keeps `Trigger`/`TriggerAll` unchanged for the watchers and gives the API a synchronous, bounded answer.
- `PATCH /settings` writes through the daemon RW store while reads stay on the RO handle (FR-019).

REVIEW_RESULT: critical=0 warning=2 info=7 report=specs/007-local-api/reviews/phase-7-workflow-kit-review.md

## Resolution

Both warnings were fixed in `19c974d` (`fix(phase-7)`): `PATCH /settings` now stores normalized values (floats via `strconv.FormatFloat`, so `-0` becomes `0`; `llm.model` is trimmed before the length check), and the drift test sends edge inputs through the new `api.NormalizeSetting` before it calls the real readers. `contracts/status-delta.md` now names `daemon.paused_since`. The `TestIdleDaemonResources` flake is left open: its likely cause is older code (the baseline is taken before the first carder idle wait).
