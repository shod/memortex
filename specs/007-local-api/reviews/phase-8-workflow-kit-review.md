# Code Review: Phase 8 (Polish & Cross-Cutting Concerns)

**Date**: 2026-11-08
**Feature**: specs/007-local-api
**Scope**: git diff 007-local-api...HEAD (T059-T065: secret leak test (SC-007), concurrency test (SC-006), API perf tests (SC-001, SC-002), idle resource check (SC-004), architecture local API section, contract notes in 002 `cli.md`/`config.md`, research R14 follow-up, quickstart results, T065 walk-through commit)
**Files reviewed**: 9
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Checks: the caller reports `golangci-lint fmt`, `golangci-lint run`, `go-arch-lint check` and `go test ./...` pass. This review did not run them again.
The phase adds no production code: only tests and documents.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The raw-secret half of the SC-007 test cannot fail

- **Category**: Test quality
- **File**: `internal/app/api_secrets_test.go:194-200`, `internal/app/api_secrets_test.go:364`
- **Problem**: Every text that reaches the daemon is masked by `internal/redact` before the store (`apiSecMasked`), and `quietJob` adds no text. The raw secret values never enter the daemon process: not in the store, not in a request, not in a job. So the check "no answer, frame or log holds a raw secret" is true by construction; only the API token check (line 364) and the `[REDACTED:` marker check (line 391) can fail. The test follows the T059 text ("seed the store with the secret test set masked by `internal/redact`"), but it does not prove SC-007 for the inputs that the daemon really sees unmasked: request parameters and bodies. Quickstart §7.3 also expects "the query text" to be absent from the log, and no test sends a secret there.
- **Recommendation**: Also send raw secrets as client input and keep them in the needles: a `/search?q=<raw secret>` call, a `PATCH /settings` with `{"llm.model": "<raw secret>"}` (rejected or accepted), a `POST /sync` with `{"source": "<raw secret>"}` (404), and a request with a wrong `Authorization: Bearer <raw secret>`. Then the log and error answers have a real chance to leak, and 0 matches means something.

### [WARNING] SC-004 is not verified over the 10-minute window

- **Category**: Spec compliance
- **File**: `specs/007-local-api/quickstart.md:73-83`; commit `d4aed10` (T065)
- **Problem**: SC-004 asks for 100 MB and below 1 % CPU "on average over 10 minutes". The T065 commit message says "7.4 (idle resources): 1-minute smoke run only, 10-minute run open". T065 asks to walk through sections 1-7, and T061 recorded its numbers in `quickstart.md`, but no idle numbers are recorded anywhere. The success criterion has a test but no result.
- **Recommendation**: Run `go test -tags apiidle ./internal/app -run TestAPIIdleResources -v -timeout 15m` once on the development machine and add the memory and CPU numbers to `quickstart.md` (a row in the "Measured numbers" table or a line under §7.4), or record in `tasks.md`/the phase merge that SC-004 is still open.

### [INFO] The concurrency test does not prove that reads and writes overlapped

- **Category**: Test quality
- **File**: `internal/app/api_concurrency_test.go:182-195`
- **Problem**: The writer and the 4 clients start together, but nothing checks that they ran at the same time. If the clients finish their 1000 calls before the writer gets far (or the other way), the test passes without testing SC-006. With the current numbers (2 transactions per card, about 1000 HTTP calls) overlap is likely, so this is a possible weakness only.
- **Recommendation**: Record the number of written cards when the last client call ends (and when the first one starts), and require `0 < writtenAtEnd < concurrencyCards` or at least `writtenAtStart < concurrencyCards`; or keep the clients running until `writesDone` and count calls past 1000.

### [INFO] Idle check measures runtime estimates, not process CPU and RSS

- **Category**: Test quality
- **File**: `internal/app/api_idle_measure_test.go:40-64`
- **Problem**: `/cpu/classes/total - /cpu/classes/idle` is a Go runtime estimate (the Go docs say it is not comparable to OS CPU time), and `MemStats.Sys` is not the process RSS. The quickstart text says this, so the numbers are not hidden. Because the test process also holds the 3 clients and the test, the CPU number is an over-estimate, which is the safe side. Possible gap only.
- **Recommendation**: Optional: also log the OS process CPU time (for example `GetProcessTimes` on Windows, `getrusage` on Linux, behind the build tag) to show the two agree.

### [INFO] The Windows clock note contradicts the event timing code

- **Category**: Maintainability
- **File**: `specs/007-local-api/quickstart.md:23`
- **Problem**: The note says "The clock on Windows has a coarse tick, so the event times below one tick show as 0." `perf_test.go:228-229` uses `time.Since` on the monotonic clock, which the code comment calls "finer than the wall clock on Windows", and the table shows a non-zero max (0.65 ms). The note also says "below" while the table is above it.
- **Recommendation**: Remove the note, or reword it to match what the test measures.

### [INFO] Perf tests run in every local `go test ./...`

- **Category**: Performance
- **File**: `internal/api/perf_test.go:70-78`, `mise.toml:67-69`
- **Problem**: `mise run test` runs `go test ./...` without `-short` and without `CI`, so each local run (and the pre-push hook) seeds 10 000 cards and asserts p95. This matches `internal/mcpserver/bench_test.go` (same `MEMORTEX_PERF` rule), and the local margin is large (p95 53 ms vs 150 ms). But `internal/collector/claudecode/bench_test.go:74` uses `MEMORTEX_PERF` the other way (opt-in, never in CI), so the variable has two meanings in the repo.
- **Recommendation**: Accept, or document the two meanings of `MEMORTEX_PERF` in one place (for example the `test:perf` task description).

### [INFO] Quickstart §7.2 was not walked through

- **Category**: Spec compliance
- **File**: commit `d4aed10` (T065)
- **Problem**: "7.2 (clean stop with an open stream): manual; no stop command or signal on Windows here, automated tests cover it". The reason is sound, but the step text in `quickstart.md:70-71` stays as a manual step that cannot be done on Windows as written.
- **Recommendation**: Add a short line to §7.2 that names the automated test that covers it on Windows (or how to stop the daemon there, for example Ctrl+C in its console).

### [INFO] T059-T065 are still unchecked in `tasks.md`

- **Category**: Spec compliance
- **File**: `specs/007-local-api/tasks.md:217-223`
- **Problem**: All Phase 8 tasks show `- [ ]`, while 58 earlier tasks show `- [x]`. If phase-runner marks them at merge, this is expected.
- **Recommendation**: Mark T059-T065 as done when the phase merges.

## Points checked with care

- **Perf event test start-up**: `sse.go:37` subscribes the stream before `WriteHeader` at line 56, so when `client.Do` returns, the stream is subscribed and no early event is lost. A dropped event makes the reader wait until the 60 s context ends and the test fails with a clear error, not a hang. `sentLog.add` runs before `Publish`, so `sent.at(n)` never reads past the slice.
- **p95 index**: `perfP95` uses `(len-1)*p + 0.5` on sorted samples; with 200 or 600 samples this is the usual nearest-rank value.
- **Skip rule**: `skipPerfInCI` skips with `-short` and with `CI` unless `MEMORTEX_PERF=1`, the same as `internal/mcpserver`, as T061 asks.
- **Secret test coverage of places**: answers are recorded by a transport that keeps every body (errors too); event frames, stderr and every file in the log folder are searched; 17 calls are made and the test requires at least 14; `apiSecMasked` fails if a new `redact` type has no sample, so the set stays complete.
- **Concurrency test**: writes go through the daemon's own RW store handle while the API uses its RO handle, which is the FR-019 split; the final card count (`1001`) proves no write was lost.
- **Architecture doc against code**: port 47821 (`config.DefaultAPIPort`), `api.token` next to `config.toml` (`config.TokenPath`), `0600` (`token.go:80`), reasons `port_in_use`/`listen_error`/`token_error` (`app/api.go:29-31`), buffer 256 and 16 streams (`hub.go:15-17`), `Last-Event-ID` ignored (`sse.go:58`), event sources (scheduler `segment.queued`, carder `card.created`/`budget.exhausted`, store hook warnings) all match. "Next: 014" matches T063.
- **Contract notes**: the notes in `002-daemon-runtime/contracts/cli.md` and `config.md` link the correct relative path to `status-delta.md`. The R14 follow-up does not edit the constitution, as T064 asks.

## Positives

- Secret values are built at run time from parts, so the secret scanner stays quiet and no real-looking key is committed.
- The secret test checks that the seeded text really reached the API (`[REDACTED:` markers) and that the expected frames arrived, so an empty run cannot pass.
- The idle test keeps the long run behind a build tag and allows a short smoke run with `MEMORTEX_IDLE_MINUTES`.
- Measured perf numbers are recorded with date, machine and command.

REVIEW_RESULT: critical=0 warning=2 info=6 report=specs/007-local-api/reviews/phase-8-workflow-kit-review.md

## Resolution

Fixed in `cf638d3 fix(phase-8): address review findings`:

- **W1 (SC-007 test cannot fail):** fixed. The test now sends raw secrets as client input: a search
  query, a rejected `llm.model` value, an unknown sync source and a wrong bearer token. The setting,
  source and token values must be in no answer, event, stderr text or log. The query must be in no
  event, stderr text or log; the search answer echoes it by design, and the test checks that echo.
- **W2 (no 10-minute SC-004 result):** partly addressed. The 1-minute smoke numbers are in the
  quickstart table. The 10-minute run started, but the host stopped it for low memory. The full run
  stays open.
- **Info, quickstart clock note and section 7 step 2:** fixed.
- **Info, tasks.md marks:** done in the next commit.
- Other Info items: accepted as they are.
