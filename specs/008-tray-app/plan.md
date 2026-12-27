# Implementation Plan: Tray App (memortex-tray)

**Branch**: `008-tray-app` | **Date**: 2026-11-08 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/008-tray-app/spec.md`

## Summary

Add `memortex-tray`, a pure Go program with an icon in the notification area. It shows the daemon state
(idle, syncing, warning, not available) and a tooltip with counts, and has a menu: sync now,
pause/resume, open interface (panel or `memortex-tui`), open logs, restart/start daemon, exit. It also
has its own per-user autostart. All daemon data and actions go through the local API of feature 007
and the shared client `internal/apiclient`. The tray library is `fyne.io/systray` (research R1:
builds with `CGO_ENABLED=0` for Windows and Linux). The feature adds one small API change: a token-
protected `POST /shutdown` for a clean restart (R2), and a `log_dir` field in `/status` (R6).
The tray logic is a pure state core plus a controller behind small interfaces, so all acceptance
scenarios except the real icon run as tests without a notification area (R3).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: `fyne.io/systray` v1.12.2 (new; indirect `github.com/godbus/dbus/v5`
v5.1.0), `golang.org/x/sys` (present), standard library (`image`, `image/png`, `os/exec`,
`net/http`). Internal: `internal/apiclient`, `internal/apiproto`, `internal/platform`,
`internal/config`, `internal/logging`, `internal/version`.

**Storage**: None. The tray opens no database file. It only reads the API address and token through
`apiclient.Discover`, probes `run.lock` (R7) and holds its own `tray.lock` (R11).

**Testing**: `go test` (unit tests of the state core, view and controller with fakes;
`httptest` contract tests for `POST /shutdown` and `log_dir`; an integration test of the
controller against a real `internal/api` server with fake deps). `mise run check`.

**Target Platform**: Windows 11 (target), Linux (build and CI only, intent OOS-6).

**Project Type**: Desktop tray client (separate binary) + a small change in the daemon local API.

**Performance Goals**: State change visible ≤ 2 s (SC-001); "not available" ≤ 5 s and back ≤ 20 s
(SC-002); restart ≤ 20 s (SC-004).

**Constraints**: `CGO_ENABLED=0` (NFR-04); no console window on Windows (R13); idle ≤ 30 MB RAM,
< 1% CPU (SC-007); no token, card text or session text in tooltips, messages or logs (FR-014,
FR-053); Windows tooltip ≤ 127 UTF-16 units (R15).

**Scale/Scope**: One user, one tray per data folder, one daemon. About 10 new Go files in
`internal/tray`, 4–6 small additions in `internal/platform`, one route in `internal/api`, one method
in `internal/apiclient`.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| # | Principle | Status | Notes |
|---|-----------|--------|-------|
| I | Local-first | PASS | Only loopback calls to the daemon; no network otherwise. |
| II | Secrets never cross the boundary | PASS | The tray shows counts, states and warning text from the API (already redacted in the DB, feature 007). It never prints the token; tests check tooltips, messages and the tray log (FR-014, FR-053). `POST /shutdown` adds no text output. |
| III | Cheap by design | PASS | No LLM call. |
| IV | Single writer | PASS | The tray never opens the DB. `POST /shutdown` writes nothing; the daemon's normal clean stop does the writes. |
| V | Quality gates | PASS | New component `tray` in `.go-arch-lint.yml` before code; `cmd` may depend on `tray`; no rule disabled. |
| VI | Test-first | PASS | State core (`Reduce`, `View`), restart sequence, connection loop and shutdown route are written test-first. |
| VII | Spec-driven, traceable | PASS | Spec has Traceability; contract changes to 007 are recorded in `contracts/` of this feature. |
| VIII | Simplicity, few dependencies | PASS (justified) | One new module `fyne.io/systray` (R1: why, alternatives, Apache-2.0, maintained). Icons drawn with the standard library (R14). No shared connection helper with the TUI yet (R16). |
| IX | Tolerant to input drift | PASS | Unknown events and fields are ignored (FR-006). |
| X | Windows-first | PASS | Process start, console, message box, autostart and folder open sit in `internal/platform` behind small functions with `_windows.go` / `_other.go` files and tests on both. |

**Post-design re-check (after Phase 1)**: PASS. The design adds no new principle risk. The API change
is additive (new route, new optional field) and keeps the token check and the clean-stop path.

## Project Structure

### Documentation (this feature)

```text
specs/008-tray-app/
├── plan.md              # This file
├── research.md          # Phase 0: R1–R16
├── data-model.md        # Phase 1: tray state, view, menu, inputs
├── quickstart.md        # Phase 1: validation guide
├── contracts/
│   ├── shutdown-api.md  # POST /shutdown + client method (change to 007)
│   ├── status-delta.md  # log_dir in GET /status (change to 007)
│   ├── cli.md           # memortex-tray commands, flags, exit codes
│   ├── tray-ui.md       # icon states, tooltip, menu, messages
│   └── panel-open.md    # `memortex-panel open` command that feature 009 implements
├── checklists/requirements.md
└── tasks.md             # Phase 2 (/speckit-tasks)
```

### Source Code (repository root)

```text
cmd/memortex-tray/
└── main.go                    # os.Exit(tray.Main(os.Args[1:], ...))

internal/tray/                 # new component "tray": depends on apiclient, apiproto, platform (+ common)
├── doc.go
├── main.go                    # Main: flags, --version, install/uninstall-autostart, lock, Run
├── state.go                   # State, Input types, Reduce (pure)
├── view.go                    # View(State) -> IconState, tooltip text, Menu (pure)
├── icons.go                   # draw 4 icons, PNG + ICO wrap
├── conn.go                    # connection loop: discover, read, events, backoff (injected clock)
├── controller.go              # menu actions: sync, pause/resume, logs, open UI, start/restart, exit
├── restart.go                 # restart sequence: shutdown, wait, start (R8)
├── launcher.go                # Launcher interface + platform-backed implementation (find programs)
├── shell.go                   # Shell interface (icon, tooltip, menu items, clicks, quit)
├── shell_systray.go           # Shell with fyne.io/systray (only file that imports it)
└── *_test.go, testdata/

internal/platform/             # additions (leaf, OS-specific)
├── process.go / process_windows.go / process_other.go   # StartDetached, StartInNewConsole
├── open.go / open_windows.go / open_other.go            # OpenFolder, ShowMessage, AttachParentConsole
└── autostart.go                                          # + TrayValueName, TrayCommand

internal/config/paths.go       # + TrayLockPath(dataDir)

internal/api/                  # change of feature 007 surface
├── deps.go                    # + Stopper interface, Deps.Stopper
├── handlers_control.go        # + handleShutdown
└── server.go                  # + route "POST /shutdown"

internal/apiproto/types.go     # + Status.LogDir, ShutdownAnswer
internal/apiclient/client.go   # + Client.Shutdown
internal/app/                  # Stopper implementation (cancel with errStopRequest); fill LogDir

.go-arch-lint.yml              # + component tray; cmd mayDependOn tray
mise.toml                      # build memortex-tray with -H=windowsgui on Windows; cross tasks for tray
```

**Structure Decision**: Same layout as `memortex-tui` (014): a thin `cmd/memortex-tray` and a library
package `internal/tray` with all logic. OS-specific code goes into the existing leaf package
`internal/platform`. The only file that imports `fyne.io/systray` is `internal/tray/shell_systray.go`.
The daemon side changes stay inside `internal/api`, `internal/apiproto`, `internal/apiclient` and
`internal/app`, with the contracts in `contracts/shutdown-api.md` and `contracts/status-delta.md`.

## Implementation Notes

- **Order**: (1) arch-lint component and module; (2) API change: `POST /shutdown`, `log_dir`,
  client method, daemon wiring; (3) pure state core and view (US1); (4) connection loop (US1);
  (5) menu actions and restart (US2); (6) open interface (US3); (7) exit and autostart (US4);
  (8) systray adapter, icons, build flags, quickstart run.
- **Threading**: `systray.Run` owns the main goroutine. The controller runs on its own goroutines
  and sends UI updates to the `Shell`; `systrayShell` makes all `systray` calls from one goroutine
  that reads an update channel.
- **Logging**: the tray writes a small log (`<dataDir>\logs\tray.log` through `internal/logging`,
  same rotation) with states, actions and error codes only; never the token or card text.
- **Coverage**: `internal/tray` is not in the NFR-08 list, but the state core and controller target
  ≥ 80% lines; `shell_systray.go` is excluded from the target and checked by hand (quickstart).

## Complexity Tracking

No constitution violations. The one new module is justified in research R1.
