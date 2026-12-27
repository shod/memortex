# Code Review: Phase 5 (US3 - A client gets daemon events live)

**Date**: 2026-11-08
**Feature**: specs/007-local-api
**Scope**: git diff 007-local-api...HEAD (T023-T036: event hub, `/events` SSE handler, scheduler events, store warning hook, client `Events`/`Stream`, carder event fields, app wiring)
**Files reviewed**: 22
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Checks: `go-arch-lint check` OK, `golangci-lint run ./...` 0 issues, `go vet ./internal/...` clean.
Tests: `go test ./internal/api/... ./internal/apiclient/... ./internal/store/... ./internal/carder/... ./internal/app/...` pass,
with one flaky failure of `TestIdleDaemonResources` in 1 of 3 full `internal/app` runs (see INFO below).
`-race` was not run: it needs cgo, which is off on this machine.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 2 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **8** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The warning hook can lose a `format.warning` / `retention.warning` event while the store is busy

- **Category**: Correctness
- **File**: `internal/app/api.go:224`
- **Problem**: The store hook calls `storeSourceName`, which runs `ListSources` on the daemon `ReadWrite` store (one connection, `SetMaxOpenConns(1)`) with a 1 s timeout. The hook runs synchronously inside `RaiseWarning` (`internal/store/warnings.go:66`), in the collector sync path. When the carder or a sync holds the single connection for more than 1 s (for example `ApplyCardResult`), the lookup fails and `warningHook` (`internal/app/api.go:205`) drops the event without a log line. This breaks FR-030 ("send ... `format.warning` and `retention.warning` when they happen"). It also breaks the documented hook rule "The hook runs after the commit and must not block" (`internal/store/store.go:323`): the collector waits up to 1 s per warning.
- **Recommendation**: Read the source name inside the `upsertWarning` transaction and pass it to the hook (for example a `SourceName` field on the value the hook gets), so the hook does no I/O.

### [WARNING] Client stream treats a slow consumer as an idle server

- **Category**: Correctness
- **File**: `internal/apiclient/events.go:206`
- **Problem**: The idle timer (`run`, line 153) resets only in `idleReader.Read` (line 140). When the caller does not read `C()` and the 16-slot channel is full, `readFrames` blocks on `s.ch <- ev` and reads no bytes. After 45 s the timer cancels the stream and `Err()` returns `errStreamIdle`, although the server sent pings. The contract (`contracts/client.md`: "45 s without any frame") is about server silence, not about the caller. A UI that pauses reading (for example a hidden panel) loses the stream with a wrong reason. No goroutine or body leak: the cancel closes the body and `run` exits.
- **Recommendation**: Stop the timer before a blocking send and reset it after the send, or count idle time only while the reader waits for bytes.

### [INFO] `sendCardsCreated` reads the cards again after the batch transaction

- **Category**: Performance
- **File**: `internal/carder/batch.go:118`
- **Problem**: T035 asks for title, project slug and type "from the `CardInput`/stored row of the same transaction result". The code runs `ListProjects` (line 123) and one `GetCard` per card (line 132) after `ApplyCardResult` commits: 1 + N extra queries per batch on the single write connection. They run even when no `/events` client exists, because the log emitter is always set. Judgment: correctness is fine (the carder is the only writer of cards, and the stored row gives the project that the store resolved, which a `CardInput` alone does not). The cost is small next to one LLM call per batch (N is the card count of one batch). On a read error the event still goes out with empty `title`/`project`/`type`, which the contract does not define.
- **Recommendation**: Accept and note the deviation in tasks.md, or let `ApplyCardResult` return id, title, type and project slug from its transaction and drop the extra reads.

### [INFO] Later drops are reported at the position of the first gap

- **Category**: Correctness
- **File**: `internal/api/hub.go:98`
- **Problem**: `gapAt` is set only for the first drop (`!s.hasGap`). When the buffer drains a little, takes new events and then drops again before the client reaches the first gap, the second loss is added to the first `dropped` count. The marker then comes before events that were published before the second loss. The total count is right and event ids show the jump, so a client can still detect it. Possible problem only; FR-033 does not define the position for several gaps.
- **Recommendation**: Keep as is and document "count of all losses since the last marker" in `contracts/events.md`, or keep a queue of (position, count) gaps.

### [INFO] SC-002 is proven for sync and warning events, not for `card.created`

- **Category**: Test quality
- **File**: `internal/app/api_events_test.go:336`
- **Problem**: The T036 edit gates the first job run (`quietJob`, line 37) and the first provider call (`gatedProvider`, line 57) until the client is connected. This is a valid setup fix: before it, the first events could happen before `/events` was open. It does not weaken the checks: `sync.started`, `sync.finished` and `format.warning` still must arrive within `eventDeadline` (1 s) after the action, and that time includes the job run. But `card.created` uses a 10 s wait that covers the whole LLM pipeline, so the 1 s delivery limit is not checked for it. The test carries `@spec SC-002` anyway.
- **Recommendation**: Measure the delivery of `card.created` alone, for example from the moment `ApplyCardResult` commits (a hook or the store row time) to the client receive, or narrow the `@spec SC-002` tag to the first test.

### [INFO] No test for the `retention.warning` mapping

- **Category**: Test quality
- **File**: `internal/app/api.go:186`
- **Problem**: `warningEventName` maps `retention` → `retention.warning`, but no test raises a `retention` warning and checks the event. The integration test covers only `format` and `root_missing`.
- **Recommendation**: Add a table test for `warningEventName` (format, retention, root_missing, watch_failed) or raise a `retention` warning in `TestAPIEventsSyncAndWarnings`.

### [INFO] Possible flaky goroutine count in `TestIdleDaemonResources`

- **Category**: Test quality
- **File**: `internal/app/idle_test.go:72`
- **Problem**: In 1 of 3 full runs of `go test ./internal/app/` the test failed with `goroutines = 13 after 5 ticks, want <= 11 (baseline 9 + 2)`. Alone it passed 3 times, and the full package passed twice more. The test counts process-wide goroutines, so goroutines that start late in the daemon or from earlier tests can push it over the limit. Possible relation to this phase (more tests with streams and HTTP transports in the package); not proven.
- **Recommendation**: Run the package several times on the base branch to see whether the flake is older; if not, wait for transport and stream goroutines to end in the events test cleanup, or compare against a stable count after a short settle loop.

### [INFO] Wrong or foreign requirement IDs in `@spec` tags of the new code

- **Category**: Spec compliance
- **File**: `internal/apiclient/events.go:26`
- **Problem**: The client stream code carries `@spec FR-024` (lines 26, 32, 38, 51 and the others). In spec.md, FR-024 is "only the request methods of the contract"; the client library is FR-043 and the stream is FR-030. `WithWarningHook` and `upsertWarning` carry `@spec FR-023` (`internal/store/store.go:327`, `internal/store/warnings.go:75`), which is `/settings` in this spec. `logEmitter` cites `FR-026` (`internal/app/carder.go:167`), which does not exist in this spec. The `FR-024` pattern started in `internal/apiclient/client.go` in an earlier phase.
- **Recommendation**: Use FR-043 and FR-030 for the client stream, FR-030/FR-031 for the warning hook, and add the feature prefix when a tag cites another spec.

### [INFO] Dead field `Sub.created`

- **Category**: Maintainability
- **File**: `internal/api/hub.go:58`
- **Problem**: `created` is set in `Subscribe` (line 146) and never read.
- **Recommendation**: Remove it, or use it (for example in a debug log of stream age at unsubscribe).

### [INFO] Event names are not checked against the contract list in `publishEvent`

- **Category**: Spec compliance
- **File**: `internal/app/api.go:155`
- **Problem**: Any name that the carder emitter sends reaches the stream. Today the carder sends only `card.created` and `budget.exhausted`, but a new emitter call in the carder (for example a debug event) would go to every client without a contract change. Possible problem only.
- **Recommendation**: Publish only the names of `contracts/events.md` (a small allow-list next to `logSafeKeys`), or add a test that pins the set of carder event names.

## Points checked with care

- **Goroutine and body leaks**: `internal/api/sse.go` — the event goroutine (line 82) ends on `ErrStreamClosed` after the deferred `Unsubscribe` or on the request context, which net/http cancels when the handler returns; the ticker stops in a defer. `internal/apiclient/events.go` — `run` is the only goroutine; every exit path stops the timer, cancels the request and closes the body. No leak found.
- **Hub concurrency**: `Publish` holds `h.mu` and takes each `s.mu`; `Next` takes only `s.mu`; `Unsubscribe` takes `h.mu` and closes `done` once. No lock order inversion. The `dropped` marker comes after the events that were buffered before the loss and before the first event after it, and the counter resets (covered by `TestHubFullBufferDropsAndReportsCount`).
- **User text in logs and events**: `logEmitter` writes only `card_id`, `limit`, `resume_at` (allow-list, pinned by `TestLogEmitterLogsOnlyIDsCountsAndLimit`). The title, project and type go only to the hub, as the contract allows. Scheduler events hold the source name, trigger, status and counters. Warning messages hold counts and root paths, as the collectors write them.

## Positives

- `Publish` never blocks: non-blocking channel send per stream, and the 17th stream gets `503 too_many_streams`.
- The SSE handler clears the read deadline (tested by `TestSSEOutlivesReadTimeout`), sets a per-write deadline, and ends on the server base context, so `Shutdown` ends open streams fast.
- `RaiseWarning` checks new/changed and upserts in one transaction and calls the hook only after the commit; tests cover new, changed, same and failed inserts.
- `budget.exhausted` picks `limit` in the same order as `queue.Exceeded` (cards first), so the kind matches the reason in the carder state.
- The scheduler sends `sync.finished` also for a panicking job, and `segment.queued` only when `segments_new` > 0.

REVIEW_RESULT: critical=0 warning=2 info=8 report=specs/007-local-api/reviews/phase-5-workflow-kit-review.md

## Resolution

Both warnings were fixed in `6dbc4e7` (`fix(phase-5)`): the store passes the source name to the warning hook, and the client stream pauses the idle timer while it waits for a slow reader. The `retention.warning` mapping test and the listed `@spec` tags were also fixed.
