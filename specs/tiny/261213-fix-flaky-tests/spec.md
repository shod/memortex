# Tiny Fix: Fix three flaky tests

**Date**: 2026-12-13
**Type**: test
**Branch**: test/fix-flaky-tests
**Scope**: small

## What

Three tests fail from time to time in CI or in the pre-push run: #78, #84 and #99. A new
contributor sees a red CI and thinks that their change broke it. Fix the tests so that they
do not depend on the speed of the machine. Production code does not change.

## Root Cause

### #78 `TestQualityRunnerBuildsEveryHour` (`internal/app/quality_test.go`)

`qualityRunner.Run` (`internal/app/quality.go`) publishes the event in `buildOnce` and only
then arms the next timer with `clock.After(qualityInterval)`. The test receives the second
event and at once calls `h.clock.advance(qualityInterval)` (line 185). When the runner has not
armed the new timer yet, the advance hits no timer. The new timer then waits for a time that
never comes, and `expectEvent` fails after `exportWait` (2 s). The step before (line 179) has
`h.waitPending(t, 1)` for this reason; line 185 does not.

### #84 `TestIntegrationIdleSyncingNotAvailable` (`internal/tray/integration_test.go`)

`closeServer` in `startAPIController` calls `srv.CloseClientConnections()` and then
`srv.Close()`. The tray controller can open a new `GET /events` stream between the two calls.
`httptest.Server.Close` waits for this active handler. The SSE handler
(`internal/api/sse.go`) ends only when the request context or the server base context ends.
The test never cancels the base context, so `Close` waits until the package timeout. The real
daemon calls `api.Server.Shutdown`, which cancels the base context first, so it has no hang.

### #99 `TestWatcherDebouncesRepeatedWrites` (`internal/collector/markdown/watcher_test.go`)

The test writes a file 5 times with a 10 ms pause and expects one `onDirty` call with a 50 ms
debounce. On a loaded runner one pause can be longer than 50 ms. The watcher then correctly
reports the file twice, and the test fails.

## Context

| File | Role |
|------|------|
| `internal/app/quality_test.go` | Change — wait for the armed timer |
| `internal/app/quality.go` | Context — order of publish and timer |
| `internal/tray/integration_test.go` | Change — shut the API server down like the daemon |
| `internal/api/server.go` | Context — `Shutdown` cancels the base context first |
| `internal/collector/markdown/watcher_test.go` | Change — debounce test that does not depend on speed |

## Requirements

1. Each test checks the same behavior as before.
2. Each test passes under load: `go test -count=50 -run <name>` with `-cpu 1` passes, also
   when other packages run in parallel.
3. Do not only raise a time limit or the debounce value.
4. Production code does not change.

## Plan

1. #78: call `h.waitPending(t, 1)` before each `h.clock.advance` that follows an event.
   Check the other quality runner tests for the same pattern and fix them too.
2. #84: in `closeServer`, call `apiSrv.Shutdown` with a short context first. It cancels the
   base context, so every SSE handler returns. Then close the client connections and the
   test server.
3. #99: use a longer debounce for this test only, and measure the real time between the
   writes. Allow one extra call for each pause that was longer than the debounce. Every call
   must hold only the written path. So the test checks exactly what the debounce promises.

## Out of Scope

- A fake clock inside the markdown watcher.
- Other flaky tests.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
- The PR closes #78, #84 and #99.
