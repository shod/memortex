# Research: Tray App (memortex-tray)

**Feature**: `specs/008-tray-app/spec.md` · **Date**: 2026-11-08

Each item records a decision, the reason, and the alternatives that the plan rejected.

## R1. Tray library (PRD §7 open question, NFR-04)

- **Decision**: `fyne.io/systray` v1.12.2.
- **Rationale**: A probe program (`systray.Run`, `SetTooltip`, `AddMenuItem`) built with
  `CGO_ENABLED=0` for `GOOS=windows` and `GOOS=linux` on 2026-11-08 with Go 1.27.3. Both builds
  passed. On Windows the library uses the Win32 shell API through `golang.org/x/sys/windows`. On
  Linux it uses the StatusNotifierItem D-Bus protocol through `github.com/godbus/dbus/v5`; both are
  pure Go. Only the macOS file needs cgo, and macOS is out of scope (intent OOS-6). License:
  Apache-2.0. The project is maintained by the Fyne organization and has regular releases.
  New modules: `fyne.io/systray`, `github.com/godbus/dbus/v5` (indirect). `golang.org/x/sys` is in
  `go.mod` already.
- **Alternatives considered**:
  - `github.com/getlantern/systray`: needs cgo and GTK on Linux. Breaks NFR-04.
  - `github.com/energye/systray`: a fork of the same code with fewer users; no gain.
  - Direct Win32 calls (`Shell_NotifyIconW`) in `internal/platform`: no new module, but a large
    amount of window-message code to write and test, and Linux needs a second implementation.
    Rejected by constitution VIII (no abstraction or code without need).
- **Note**: `systray.Run` must own the main OS thread and blocks until `systray.Quit`. All UI calls
  go through one adapter (R3), so the rest of the code does not depend on that rule.

## R2. Clean daemon stop for "Restart daemon" (spec FR-025, clarification 2026-11-08)

- **Decision**: New route `POST /shutdown` in `internal/api`, a new optional dependency
  `api.Deps.Stopper` (interface `RequestStop(reason string)`), and `apiclient.Client.Shutdown`.
  The handler checks the token like every route, answers `202 Accepted` with
  `{"stopping": true}`, flushes the answer, and then calls `RequestStop`. The daemon (`internal/app`)
  implements `RequestStop` with the same cancel function as the first stop signal, with a new cause
  `errStopRequest`. The normal clean stop then runs within the existing shutdown timeout
  (002 FR-018, 007 FR-044). Without a `Stopper` the route answers `503 unavailable`.
- **Rationale**: The token already protects every route (PRD FR-62). The answer before the stop lets
  the client tell "accepted" from "connection lost". The clean-stop path is the one the daemon
  already tests.
- **Alternatives considered**: `memortex stop` command (needs its own IPC, which would be this
  same call); end the process by PID (not a clean stop on Windows, queue work can break).

## R3. Testable design without a real notification area (spec FR-051)

- **Decision**: Split the tray into:
  1. a pure state core (`internal/tray`): `State` + `Reduce(state, input) State`, where an input is
     a status answer, a sources answer, an event, a connection change or a clock tick;
     `View(state) (IconState, Tooltip, Menu)`;
  2. a controller that runs the connection loop and the menu actions against small interfaces
     (`DaemonAPI`, `Launcher`, `Shell`);
  3. one adapter `systrayShell` (file `internal/tray/shell_systray.go`) that implements `Shell` with
     `fyne.io/systray`.
  Tests use a fake `Shell`, a fake `Launcher` and an `httptest` daemon built from `internal/api`
  test helpers or a fake `DaemonAPI`.
- **Rationale**: Same pattern as `internal/tui` (Update logic without a terminal). The adapter is
  thin and is checked by hand in quickstart.
- **Alternatives considered**: test through the real tray (no headless tray host in CI).

## R4. Syncing state after a (re)connect (spec FR-011, FR-013)

- **Decision**: On every (re)connect the tray reads `GET /status` and `GET /sources`. A source whose
  `last_sync` has no `finished_at` counts as running. After that, `sync.started` adds the source to
  the running set and `sync.finished` removes it. The icon shows "syncing" when the set is not
  empty.
- **Rationale**: `/status` has no "running syncs" field; `/sources` has it. No API change is needed.
- **Alternatives considered**: add a running-sync list to `/status` (a second contract change for no
  gain).

## R5. Warning state (spec FR-011, FR-012)

- **Decision**: "Warning" is on when `status.warnings` is not empty, or the carder state is
  `paused_budget` or `paused_limit`. `format.warning` and `retention.warning` events add a warning;
  `budget.exhausted` sets the carder state; `sync.finished` and `card.created` trigger a throttled
  re-read of `/status` (at most one read per second) that also clears old warnings. The tooltip
  names the newest warning and "+N more".
- **Rationale**: Warnings clear only in the daemon; a re-read is the simple source of truth.

## R6. Log folder (spec FR-024)

- **Decision**: Add `log_dir` (string, absolute path) to the `/status` answer
  (`apiproto.Status.LogDir`, `omitempty`). The daemon fills it with `filepath.Dir(config.LogPath(dataDir))`.
  When the daemon does not answer, the tray resolves the folder with `config.Resolve` and
  `config.LogPath` from its own flags and environment (the same rules as the daemon). "Open logs"
  opens the nearest existing folder of that path.
- **Rationale**: The daemon can run with `--data-dir`; only the daemon knows its real folder.
  The field is additive; old clients ignore it.
- **Alternatives considered**: always compute it in the tray (wrong when the daemon runs with other
  overrides).

## R7. Start the daemon without a console window (spec FR-025, FR-026, FR-027)

- **Decision**: Windows: start the same command line as the daemon autostart
  (`platform.Command(systemRoot, exe, overrides)` →
  `conhost.exe --headless "<memortex>" run [...]`) with `CREATE_NO_WINDOW`, detached from the
  tray process. Linux: start `memortex run` with `Setsid` and stdio to `/dev/null`. The tray
  finds `memortex` in its own folder first, then on `PATH` (`exec.LookPath`).
  Before a start, the tray checks `platform.ProbeLock(config.LockPath(dataDir))`; when the lock is
  held, it does not start a second daemon (spec FR-028).
- **Rationale**: Reuses the tested autostart command and lock; the daemon itself already refuses a
  second instance (002 FR-005), the probe only avoids a useless start.

## R8. Restart sequence and timeouts (spec FR-025, SC-004)

- **Decision**: `Shutdown` → wait until `/status` fails with a transport error **and**
  `ProbeLock` reports the lock is free, polling every 250 ms, at most 15 s → start (R7) → the normal
  connection loop shows the state. When the wait times out, the tray shows an error and does not
  start a daemon. A restart in progress disables the "Restart daemon" item.
- **Rationale**: The daemon shutdown timeout is 10 s (feature 002); 15 s leaves a margin and keeps
  SC-004 (20 s).

## R9. Open interface (spec FR-040…FR-043)

- **Decision**: Look for `memortex-panel` and `memortex-tui` in the tray folder, then on `PATH`.
  - Panel found: run `memortex-panel open` with the same `--config`/`--data-dir` overrides as the tray,
    detached, no window. The command contract is in `contracts/panel-open.md`; feature 009
    implements it.
  - Else TUI found: Windows: start `memortex-tui.exe` with `CREATE_NEW_CONSOLE`; Windows 11 then opens
    the default terminal application (Windows Terminal or the console host, as the user set it).
    Linux: `x-terminal-emulator -e memortex-tui`, else `$TERMINAL -e memortex-tui`; when none exists,
    show the "no terminal" message.
  - None found: show the message with names and searched folders.
- **Rationale**: `CREATE_NEW_CONSOLE` respects the user's default terminal setting without code for
  each terminal.

## R10. Messages to the user (spec FR-030, FR-043)

- **Decision**: `platform.ShowMessage(title, text)`: Windows `MessageBoxW` (user32, through
  `golang.org/x/sys/windows` lazy DLL) on its own goroutine, so the tray loop never blocks; Linux:
  write to stderr and the tray log. Messages never contain the token (tests check it).
- **Alternatives considered**: toast notifications (spec Assumptions: not in this feature).

## R11. Single instance (spec FR-007)

- **Decision**: `platform.AcquireLock(config.TrayLockPath(dataDir))` with a new helper
  `config.TrayLockPath` → `<dataDir>\tray.lock`. A held lock: print "memortex-tray is already running"
  to stderr (and the tray log) and exit 0.
- **Rationale**: Reuses the daemon lock code; per data folder, so a test profile with another
  `--data-dir` can run its own tray.

## R12. Tray autostart (spec FR-054, clarification 2026-11-08)

- **Decision**: Reuse `platform.Autostart`. Value name: `platform.ValueName(...)` with the base
  `memortex-tray` (new helper `platform.TrayValueName`), so it never collides with the daemon
  record. Command: `"<memortex-tray.exe>" [--config "<p>"] [--data-dir "<p>"]` (new helper
  `platform.TrayCommand`); no `conhost` because the tray is a GUI-subsystem program (R13).
  Non-Windows: `ErrUnsupported` → "autostart: not supported on this platform", exit code 1, as
  the daemon does.

## R13. No console window for memortex-tray (spec FR-001)

- **Decision**: Build `memortex-tray` for Windows with `-ldflags -H=windowsgui`. `mise.toml`: the
  `build` task builds `./cmd/memortex` and `./cmd/memortex-tui` as now and `./cmd/memortex-tray` with
  the extra flag on Windows; new `build:cross:tray:windows` / `build:cross:tray:linux` tasks join
  `build:cross`. A plain `go build ./cmd/...` still builds a working tray (with a console window),
  so NFR-04 holds.
  `--version` and the autostart commands print to stdout; in a GUI-subsystem program the tray
  attaches to the parent console (`AttachConsole(ATTACH_PARENT_PROCESS)`) before it prints, so the
  output is visible in a terminal.

## R14. Icons (spec FR-010)

- **Decision**: Draw four 32×32 icons in Go at start with `image` and `image/png` (no binary files
  in the repo): idle = filled circle, syncing = circle with an arrow ring, warning = triangle with
  "!", not available = circle with a cross. Each has a different shape, so color is not needed to
  tell them apart. Windows needs ICO bytes: wrap the PNG in a one-image ICO header (ICO supports PNG
  entries since Vista). Linux takes the PNG bytes.
- **Rationale**: Standard library only; the shapes are testable (pixel checks and distinct hashes).

## R15. Tooltip limit (spec edge case)

- **Decision**: Windows limits the tooltip to 127 UTF-16 units. `View` builds the tooltip as lines
  in priority order (state word and cause first) and drops lines from the end to fit; a long cause
  is cut with "…". Test with Cyrillic warning text.

## R16. Connection loop

- **Decision**: Same behavior as the TUI (014): `apiclient.Discover` → `/status` + `/sources` →
  `Events`; on failure retry with 1 s, 2 s, 4 s, 8 s, 15 s (max); on `unauthorized` discover again
  before the next try; on `dropped` or stream end, read again and reopen. The loop is a small type
  inside `internal/tray` with an injected clock; the TUI code is not shared because it is a Bubble
  Tea model (no second real use of a shared helper yet, constitution VIII).
