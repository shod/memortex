# Tasks: Fix three flaky tests

**Spec**: [spec.md](spec.md)

## Phase 1: Fix three flaky tests

- [x] T001 Fix #78: call `h.waitPending(t, 1)` before each `h.clock.advance` that follows a received event in `TestQualityRunnerBuildsEveryHour` and in the other quality runner tests with the same pattern, in `internal/app/quality_test.go`; check with `go test -count=50 -cpu 1 -run TestQualityRunner ./internal/app/`
- [x] T002 Fix #84: in `closeServer` of `startAPIController`, call `apiSrv.Shutdown` with a short timeout context before `srv.CloseClientConnections()` and `srv.Close()`, so that every SSE handler returns, in `internal/tray/integration_test.go`; check with `go test -count=20 -run TestIntegration ./internal/tray/`
- [x] T003 Fix #99: give `TestWatcherDebouncesRepeatedWrites` its own longer debounce, measure the real pause between writes, allow one extra `onDirty` call per pause longer than the debounce, and require that every call holds only the written path, in `internal/collector/markdown/watcher_test.go`; check with `go test -count=50 -run TestWatcherDebounces ./internal/collector/markdown/`
