# Plan: Show the daemon version and edition in the UIs

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go daemon, Bubble Tea TUI, systray, html/template panel
- **Tests**: `go test` next to the code; end-to-end daemon tests in `internal/app/`
- **Constraints**: AGENTS.md — one end-to-end test per story, no real external programs,
  no fixed ports, status text in UIs goes through the existing one-line and escape helpers

## Approach

The daemon knows its built-in module names (`cmdEnv.ModuleNames`). One helper maps them to
`community` or `enterprise`. The status source puts the value into GET /status. The three UIs
read it from the status they already fetch, and use the shared display helpers in `apiproto`.

## Files

| File | Change |
|------|--------|
| `pkg/apiproto/types.go` | `Status.Edition`, constants, `EditionShort`, `EditionLabel` |
| `internal/app/version.go`, `internal/app/api.go`, `internal/app/run.go` | edition helper and wiring |
| `internal/tui/status.go` | edition in the state line |
| `internal/tray/state.go`, `internal/tray/view.go`, `internal/tray/types.go` | version menu line |
| `internal/panel/page_settings.go` | `daemon` info line |
| docs (6 files) | wording and contract |
