---

description: "Task list for feature 008 Tray App (memortex-tray)"
---

# Tasks: Tray App (memortex-tray)

**Input**: Design documents from `specs/008-tray-app/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (shutdown-api.md,
status-delta.md, cli.md, tray-ui.md, panel-open.md), quickstart.md

**Tests**: Required. Spec FR-051 and SC-006 ask for the acceptance scenarios of US1, US2 and US4 as
tests without a real notification area; constitution VI makes the state core, the connection loop
and the restart sequence test-first. Write each test task first and make sure it fails before its
implementation task. When a test task needs exported or package API that does not exist yet, add a
compiling stub in the same task (bodies return zero values or `errors.New("not implemented")`), so
the pre-commit lint passes with red tests.

**Test style (research R3)**: Drive `Reduce` and `View` directly with table inputs. Drive the
controller with `fakeShell`, `fakeLauncher`, a fake `DaemonAPI` and a fake clock. Use an
`httptest` server built with `internal/api.New` and fake deps for the integration tests. Never
start the real `fyne.io/systray` in tests.

**Secret scanner rule**: Never write a sample token as one string literal in a Go, JSON or Markdown
file. Build it at run time from parts; copy the builder pattern of
`internal/collector/claudecode/secrets_test.go` (`secretToken`). `betterleaks` runs in the
pre-commit hook and in CI.

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US4)

## Path Conventions

- Command: `cmd/memortex-tray/main.go` (component `cmd`, may depend on `app`, `tui`, `tray`)
- Tray: `internal/tray/` (new component `tray`, may depend on `apiclient`, `apiproto`, `platform`;
  `config`, `logging` and `version` are common). Only `internal/tray/shell_systray.go` imports
  `fyne.io/systray`.
- Test helpers: `internal/tray/helpers_test.go`; canned API answers: `internal/tray/testdata/api/`
- OS code: `internal/platform/` (leaf)
- API change: `internal/api/`, `internal/apiproto/`, `internal/apiclient/`, `internal/app/`
- Build: `mise.toml`, `.go-arch-lint.yml`, `go.mod`, `go.sum`

---

## Phase 1: Setup

**Purpose**: Architecture component, module, command skeleton and builds

- [x] T001 Add the `tray` component to `.go-arch-lint.yml`: `tray: { in: internal/tray/** }` with `mayDependOn: [apiclient, apiproto, platform]`, and change `cmd` to `mayDependOn: [app, tui, tray]`; create `internal/tray/doc.go` (package comment: pure Go tray client of the local API for `memortex-tray`, no database access, link to `specs/008-tray-app/contracts/tray-ui.md`); confirm `mise run check` passes
- [x] T002 Add the module of research R1 with `mise exec -- go get fyne.io/systray@v1.12.2`; add a compiling stub `internal/tray/main.go` with `func Main(args []string, stdout, stderr io.Writer, getenv func(string) string) int` that returns 0, and a stub `internal/tray/shell_systray.go` with `func newSystrayShell() Shell` that references `systray.Run` only inside a function body (so the import has a real user); create `cmd/memortex-tray/main.go` (`os.Exit(tray.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))`, package comment "Command memortex-tray is the tray app of the second brain"); run `mise exec -- go mod tidy`; confirm `govulncheck` in `mise run check` passes
- [x] T003 [P] Change `mise.toml` per research R13: the `build` task builds `./cmd/memortex` and `./cmd/memortex-tui` as now and builds `./cmd/memortex-tray` with the same `-X` version flags plus `-H=windowsgui` when the host is Windows; add `build:cross:tray:windows` (`env = { GOOS = "windows", CGO_ENABLED = "0" }`, `go build -ldflags=-H=windowsgui -o bin/.cross/memortex-tray-windows.exe ./cmd/memortex-tray`) and `build:cross:tray:linux` (`bin/.cross/memortex-tray-linux`), and add both to `depends` of `build:cross`; confirm `mise run check` builds them

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Paths, seams (Shell, DaemonAPI, Launcher), fakes, command line and single instance.
All user stories need these.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T004 [P] Write tests in `internal/config/paths_test.go` for `TrayLockPath(dataDir)` → `<dataDir>/tray.lock` and `TrayLogPath(dataDir)` → `<dataDir>/logs/memortex-tray.log` (research R11, plan "Logging"), with Windows paths that have spaces; add compiling stubs in `internal/config/paths.go`
- [x] T005 Implement `TrayLockPath` and `TrayLogPath` in `internal/config/paths.go`; make T004 green
- [x] T006 Define the seams in `internal/tray/shell.go` (`Shell`: `SetIcon(IconState)`, `SetTooltip(string)`, `SetMenu(Menu)`, `Clicks() <-chan MenuItemID`, `ShowMessage(text string)`, `Quit()`), `internal/tray/daemon.go` (`DaemonAPI`: `Status`, `Sources`, `Events`, `Sync`, `Pause`, `Resume`, `Shutdown`, `Rediscover`; an `apiDaemon` adapter over a mutex-guarded `*apiclient.Client` built by `apiclient.Discover` + `apiclient.New`, `Rediscover` swaps it; `Shutdown` returns "not implemented" until T024) and `internal/tray/launcher.go` (`Launcher`: `FindProgram(name) (path string, searched []string)`, `StartDaemon(path)`, `DaemonLockHeld() bool`, `OpenFolder(dir)`, `OpenPanel(path) error`, `OpenTUI(path) error`); types `IconState` (`idle`, `syncing`, `warning`, `not_available`), `MenuItemID` (`sync`, `pause`, `open_ui`, `logs`, `daemon`, `exit`) and `Menu` per `data-model.md` §Menu
- [x] T007 Create the test helpers in `internal/tray/helpers_test.go`: `fakeShell` (records the last icon, tooltip, menu, every message; a click channel the test writes to), `fakeDaemon` (scripted answers and errors per method, call log, a controllable stream with `Send(apiproto.Event)` and `End(err)`, `Rediscover` counter, a test token from the secret builder that never appears in an answer), `fakeLauncher` (scripted program paths, lock flag, call log), `fakeClock` (`Now`, `After(d)` that the test advances), canned answers in `internal/tray/testdata/api/status_idle.json`, `status_warning.json`, `sources_running.json`
- [x] T008 [P] Write tests in `internal/tray/main_test.go` per `contracts/cli.md`: `--version` prints `memortex-tray <version> (<commit>, <build date>)` from `internal/version` and returns 0; `--help` lists `--config` and `--data-dir` and returns 0; an unknown flag or command returns 2 with a stderr line; a held `tray.lock` (take it in the test with `platform.AcquireLock(config.TrayLockPath(dir))`) → stderr "memortex-tray is already running" and return 0 without a shell start; the shell start is behind a package variable `runShell func(ctx context.Context, c *Controller) error` that the test replaces, so no tray starts; a missing daemon does not make `Main` return non-zero before the shell runs
- [x] T009 Implement `Main` in `internal/tray/main.go`: `flag.NewFlagSet("memortex-tray", flag.ContinueOnError)` with `--config`, `--data-dir` into `config.Overrides`, `--version`; on Windows call `platform.AttachParentConsole()` (stub in `internal/platform/console.go` for now, real in T037) before any print; resolve the data folder with `config.Resolve`; take `tray.lock`; open the tray log with `logging.NewRotatingWriter(config.TrayLogPath(dataDir), ...)`; build `apiDaemon` and the controller; call `runShell`; make T008 green

**Checkpoint**: `bin/memortex-tray --version` works; a second copy exits 0; all seams have fakes.

---

## Phase 3: User Story 1 - See the daemon state at a glance (Priority: P1) 🎯 MVP

**Goal**: The icon and tooltip show idle, syncing, warning or not available, with counts, and
follow daemon events and connection changes by themselves.

**Independent Test**: With the fakes (and in quickstart §3 with a real daemon): start without a
daemon, connect, send sync, card, warning and budget events, stop the daemon; check icon, tooltip
and reconnect.

### Tests for User Story 1

- [x] T010 [P] [US1] Write table tests in `internal/tray/state_test.go` for `Reduce(State, Input) (State, []Cmd)` per `data-model.md` §State and §Input: `StatusRead` fills cards, queue (`pending` + `processing`), today USD, carder state, paused, warnings, log dir; `SourcesRead` puts sources whose `last_sync` has no `finished_at` into `Running` (R4); `sync.started`/`sync.finished` add/remove a source; `card.created` adds 1 to cards and asks for a throttled `ReadStatus`; `segment.queued` asks for `ReadStatus`; `budget.exhausted` sets the carder state from the event; `format.warning` and `retention.warning` add a warning; `dropped` → `[ReadStatus, ReadSources]`; unknown event names and unknown fields change nothing (FR-006); `ConnChanged{connected}` → `[ReadStatus, ReadSources]`; counts never go below 0; add a compiling stub `internal/tray/state.go`
- [x] T011 [P] [US1] Write table tests in `internal/tray/view_test.go` for `View(State) (IconState, string, Menu)` per `data-model.md` §IconState, §Tooltip, §Menu and `contracts/tray-ui.md`: the priority not_available > warning > syncing > idle (FR-011); `paused_budget` and `paused_limit` count as warning; tooltip line 1 `memortex: <state word>` with `(paused)`; the cause line for warning (newest warning `source: message` and `+N more`) and for each not-available reason ("daemon is not running", "access refused, check the token file", "connecting…"); line 3 `cards <n> · queue <n> · today $<0.00>`; the tooltip is at most 127 UTF-16 units with a long Cyrillic warning, keeps line 1 and cuts with "…" (R15); the tooltip never contains the test token even when `LastError` was built around it (FR-014); add a compiling stub `internal/tray/view.go`
- [x] T012 [P] [US1] Write tests in `internal/tray/icons_test.go` per research R14: `iconBytes(state, goos)` returns valid PNG bytes for `linux` (decode with `image/png`, 32×32) and an ICO for `windows` (header `00 00 01 00`, one entry, embedded PNG decodes); the four states give four different byte hashes; each icon has a different count of opaque pixels in the center 16×16 (shape, not only color); add a compiling stub `internal/tray/icons.go`
- [x] T013 [P] [US1] Write tests in `internal/tray/conn_test.go` for the connection loop per research R16 and `data-model.md` §Conn with `fakeDaemon` and `fakeClock`: start → `connecting` → `Status` ok → `connected` and one `Events` call; `ErrNotRunning` → `not_running` with retries after 1, 2, 4, 8, 15, 15 s (FR-004); `ErrUnauthorized` → `Rediscover` before the next try, still refused → `refused` (FR-005); stream end → re-read status and open a new stream, at most one open stream at any time (FR-006); a `dropped` event → re-read; `Stop()` cancels all and returns within 1 s; add a compiling stub `internal/tray/conn.go`

### Implementation for User Story 1

- [x] T014 [US1] Implement `internal/tray/state.go` (`State`, `Input` types, `Cmd` types, `Reduce`); make T010 green
- [x] T015 [US1] Implement `internal/tray/view.go` (`View`, tooltip builder with UTF-16 length check, menu builder with enabled rules of `data-model.md` §Menu); make T011 green
- [x] T016 [P] [US1] Implement `internal/tray/icons.go`: draw the four shapes with `image.NewNRGBA` at 32×32 (filled circle, circle with arrow ring, triangle with "!", circle with a cross), encode with `image/png`, wrap in a one-image ICO header for `windows`; cache the bytes per state; make T012 green
- [x] T017 [US1] Implement `internal/tray/conn.go` (loop with injected clock and `DaemonAPI`, sends `Input` values on a channel); make T013 green
- [x] T018 [US1] Write tests in `internal/tray/controller_test.go` for the render loop, then implement `internal/tray/controller.go` (`Controller` owns `State`, reads inputs from the connection loop, runs `Reduce`, executes `Cmd` values with a 1 s throttle for `ReadStatus` (R5), and after each change calls `Shell.SetIcon`/`SetTooltip`/`SetMenu` only when the value changed): spec US1 scenarios 1–6 with `fakeShell` and `fakeDaemon` — idle tooltip with counts; `sync.started` → syncing and `sync.finished` → idle with new counts; warning event and `budget.exhausted` → warning with the cause; paused → "(paused)"; daemon stop → not_available; daemon back → real state without a user action
- [x] T019 [US1] Write an integration test in `internal/tray/integration_test.go`: an `httptest` server from `internal/api.New` with fake `StatusSource`, `Syncer`, `Pauser` and the hub, a temp data folder with `run.json` and `api.token`; the controller with `apiDaemon` and `fakeShell` reaches `idle`, then shows `syncing` within 2 s after the hub publishes `sync.started` (SC-001), then `not_available` after the server closes (SC-002 with the fake clock)
- [x] T020 [US1] Implement `internal/tray/shell_systray.go`: `systrayShell` implements `Shell`; one goroutine reads an update channel and makes every `systray` call; menu items per `contracts/tray-ui.md` §Menu with separators; `SetMenu` changes titles and `Enable`/`Disable`; clicks go to `Clicks()`; `ShowMessage` calls `platform.ShowMessage` (stub until T037); set `runShell` in `internal/tray/main.go` to `systray.Run` with the controller start in `onReady` and the controller stop in `onExit`; exclude this file from the coverage target (plan "Coverage"); check by hand with quickstart §3

**Checkpoint**: the icon and tooltip follow a real daemon. This is the MVP.

---

## Phase 4: User Story 2 - Control the daemon from the tray menu (Priority: P1)

**Goal**: Sync now, pause/resume, open logs, restart and start the daemon from the menu, with a
clean stop through the new `POST /shutdown`.

**Independent Test**: With the fakes and an `httptest` API (and in quickstart §4 with a real
daemon): use each menu item; check the daemon calls, the restart sequence and the messages.

### Tests for User Story 2

- [x] T021 [P] [US2] Write tests in `internal/api/shutdown_test.go` per `contracts/shutdown-api.md`: `POST /shutdown` with the token → 202 `{"stopping":true}` and `RequestStop("api")` called once **after** the answer is written (a fake `Stopper` records the order with the response recorder flush); without a token → 401 and no call; `GET /shutdown` → 405 with `Allow: POST`; no `Deps.Stopper` → 503 `unavailable`; two requests → 202 twice; add compiling stubs `Stopper` and `Deps.Stopper` in `internal/api/deps.go`, `apiproto.ShutdownAnswer` in `internal/apiproto/types.go`
- [x] T022 [P] [US2] Write tests in `internal/apiclient/control_test.go` for `Client.Shutdown(ctx)`: sends `POST /shutdown` with the bearer token, decodes `ShutdownAnswer`; 503 → `*apiproto.Error` with code `unavailable`; a transport error → `ErrNotRunning`; add a compiling stub in `internal/apiclient/client.go`
- [x] T023 [P] [US2] Write tests per `contracts/status-delta.md`: in `internal/apiproto/types_test.go` `Status.LogDir` round-trips as `log_dir` and is left out when empty; in `internal/app/status_test.go` the API status source fills `LogDir` with `filepath.Dir(config.LogPath(dataDir))` for a temp data folder; add the field `LogDir string \`json:"log_dir,omitempty"\`` to `apiproto.Status`
- [x] T024 [US2] Write tests in `internal/app/api_test.go` for the daemon wiring per research R2: a running test daemon (existing `run` test harness) answers `POST /shutdown` with 202, then ends with exit code 0 within `shutdown_timeout`, the log has `stop requested` with `reason=api`, `run.lock` is free and `run.json` is removed; a second request during the stop does not force the stop (exit code stays 0, not 130)
- [x] T025 [P] [US2] Write tests in `internal/platform/process_test.go` per research R7: `DaemonStartCommand(goos, systemRoot, exe, overrides)` gives the `platform.Command` line for `windows` and `["<exe>", "run", ...overrides]` for `linux`; `StartDetached` on the current OS starts a helper test binary (`os.Args[0]` with `-test.run=TestHelperProcess`) that writes a marker file and does not inherit the test stdout; add compiling stubs in `internal/platform/process.go`, `process_windows.go`, `process_other.go`
- [x] T026 [P] [US2] Write tests in `internal/platform/open_test.go`: `NearestExistingDir(path)` returns the path when it exists, else the nearest existing parent, else "" (spec edge case "log folder does not exist yet"); `OpenFolderCommand(goos, dir)` gives `explorer.exe <dir>` for `windows` and `xdg-open <dir>` for `linux`; add compiling stubs in `internal/platform/open.go`, `open_windows.go`, `open_other.go`
- [x] T027 [P] [US2] Write tests in `internal/tray/actions_test.go` per `contracts/tray-ui.md` §Actions and spec US2 scenarios 1–4, 6, 7: "Sync now" → `Sync(ctx, "")`; the API answer 409 `paused` → message "The daemon is paused. Choose Resume first."; "Pause" → `Pause` and the menu text becomes "Resume" at once; "Resume" → `Resume`; not connected → "Sync now" and "Pause" disabled and their clicks do nothing (FR-023); "Open logs" → `OpenFolder(NearestExistingDir(State.LogDir))`, and when not connected the folder from `config.Resolve` + `config.LogPath` (R6); every failed action → one `ShowMessage` with the cause and the tray keeps running (FR-030); no message contains the test token
- [x] T028 [P] [US2] Write tests in `internal/tray/restart_test.go` per research R7, R8 and spec US2 scenarios 5, 6 and edge cases: "Restart daemon" → `Shutdown`, then polls every 250 ms until `Status` fails with a transport error **and** `DaemonLockHeld()` is false, then `StartDaemon` once; the wait times out after 15 s → message and no `StartDaemon` (FR-028); a second "Restart daemon" during a restart does nothing (Busy = `restarting`, item disabled); "Start daemon" with the lock held → no start and a message; `memortex` is found in the tray folder first, then on `PATH` (FR-027), not found → message with the searched folders; after the start the connection loop reconnects (fake clock) and the icon is `idle` again within 20 s (SC-004)

### Implementation for User Story 2

- [x] T029 [US2] Implement the route in `internal/api/handlers_control.go` (`handleShutdown`: write 202, flush, then `RequestStop("api")`) and register `{"POST /shutdown", s.handleShutdown}` in `internal/api/server.go`; make T021 green
- [x] T030 [US2] Implement `Client.Shutdown` in `internal/apiclient/client.go`; make T022 green
- [x] T031 [US2] Fill `Status.LogDir` in the daemon status source in `internal/app/status.go` (or `internal/app/api.go`, where the `api.StatusSource` lives); make T023 green
- [x] T032 [US2] Implement the daemon `Stopper` in `internal/app/run.go` and `internal/app/api.go`: a new cancel cause `errStopRequest`, `RequestStop` logs `stop requested reason=<r>` and calls the same cancel as the first stop signal; pass it as `api.Deps.Stopper`; make T024 green
- [x] T033 [P] [US2] Implement `internal/platform/process.go`, `process_windows.go` (`exec.Cmd` with `SysProcAttr{CreationFlags: CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP | DETACHED_PROCESS}`, stdio to `NUL`), `process_other.go` (`Setsid: true`, stdio to `/dev/null`); make T025 green
- [x] T034 [P] [US2] Implement `internal/platform/open.go`, `open_windows.go`, `open_other.go` (`NearestExistingDir`, `OpenFolderCommand`, `OpenFolder` that starts the command detached); make T026 green
- [x] T035 [US2] Implement the menu actions in `internal/tray/controller.go` (click dispatch to `sync`, `pause`, `logs`, `daemon`) and the `Launcher` methods `StartDaemon`, `DaemonLockHeld`, `OpenFolder`, `FindProgram` in `internal/tray/launcher.go` over `internal/platform` (`DaemonStartCommand`, `StartDetached`, `ProbeLock(config.LockPath(dataDir))`, `OpenFolder`; `FindProgram` looks in `filepath.Dir(os.Executable())` then `exec.LookPath`); make T027 green
- [x] T036 [US2] Implement `internal/tray/restart.go` (restart and start sequences with the fake-clock-friendly poll, Busy changes through `Input`) and finish `apiDaemon.Shutdown` in `internal/tray/daemon.go`; make T028 green
- [x] T037 [US2] Implement `internal/platform/console.go` with `console_windows.go` (`AttachParentConsole` via `kernel32.AttachConsole(ATTACH_PARENT_PROCESS)` and reopen `os.Stdout`/`os.Stderr` on `CONOUT$`; `ShowMessage(title, text)` via `user32.MessageBoxW` on a new goroutine) and `console_other.go` (`AttachParentConsole` no-op; `ShowMessage` writes one line to stderr); add a test in `internal/platform/console_test.go` that `ShowMessage` returns at once (non-blocking) on both OS (on Windows replace the `MessageBoxW` call with a package variable in the test)

**Checkpoint**: all menu actions work against a real daemon; restart leaves exactly one daemon.

---

## Phase 5: User Story 3 - Open the interface from the tray (Priority: P2)

**Goal**: "Open interface" opens the panel when it is installed, else `memortex-tui` in a new terminal
window, else a clear message.

**Independent Test**: With `fakeLauncher` (and in quickstart §5): no panel → TUI start; panel →
`memortex-panel open`; none → message with names and folders.

### Tests for User Story 3

- [x] T038 [P] [US3] Write tests in `internal/platform/terminal_test.go` (extend) for `NewConsoleCommand(goos, exe, args, getenv, lookPath)`: `windows` → the program itself with `CREATE_NEW_CONSOLE` (research R9); `linux` → `x-terminal-emulator -e <exe> <args>` when found, else `$TERMINAL -e ...`, else `ErrNoTerminal`; add compiling stubs in `internal/platform/terminal.go`, `terminal_windows.go`, `terminal_other.go`
- [x] T039 [P] [US3] Write tests in `internal/tray/openui_test.go` per `contracts/panel-open.md` and spec US3 scenarios 1–4: panel found → `OpenPanel` runs `memortex-panel open` with the tray `--config`/`--data-dir` overrides and the TUI is not started; panel exit code ≠ 0 → message "The panel did not open: <first stderr line>"; the panel open waits at most 10 s; no panel and `memortex-tui` found → `OpenTUI` with the same overrides; none found → message that names `memortex-panel` and `memortex-tui` and the searched folders (FR-043); the daemon not connected does not block the open (scenario 4); the tray never passes or logs a panel token

### Implementation for User Story 3

- [x] T040 [US3] Implement `NewConsoleCommand` and `StartInNewConsole` in `internal/platform/terminal.go`, `terminal_windows.go` (`CREATE_NEW_CONSOLE`), `terminal_other.go`; make T038 green
- [x] T041 [US3] Implement `OpenPanel` and `OpenTUI` in `internal/tray/launcher.go` and the `open_ui` click in `internal/tray/controller.go` (choice per `data-model.md` §Interface choice); make T039 green

**Checkpoint**: "Open interface" opens `memortex-tui` today and is ready for `memortex-panel open` (009).

---

## Phase 6: User Story 4 - Quit the tray app (Priority: P3)

**Goal**: "Exit" ends only the tray; `install-autostart` / `uninstall-autostart` manage the tray
autostart record.

**Independent Test**: With fakes: "Exit" quits the shell and keeps the daemon; autostart commands
with a fake `platform.Autostart` (and in quickstart §6 on Windows).

### Tests for User Story 4

- [x] T042 [P] [US4] Write tests in `internal/platform/autostart_test.go` (extend) per research R12 and `contracts/cli.md` §Autostart record: `TrayValueName(dataDir, isDefault)` → `memortex-tray` or `memortex-tray-<8 hex>` with the same hash rule as `ValueName`, never equal to the daemon value name; `TrayCommand(exe, overrides)` → `"<exe>"` plus `--config "<p>"` / `--data-dir "<p>"`, quoted like `Command`, with no `conhost`; add compiling stubs in `internal/platform/autostart.go`
- [x] T043 [P] [US4] Write tests in `internal/tray/autostart_test.go` with a fake `platform.Autostart` behind a package variable: `install-autostart` → `Install(TrayValueName, TrayCommand)` and exit 0; twice → one record with the current path; `uninstall-autostart` → `Uninstall`, and `ErrNotInstalled` → "not installed" and exit 0; `ErrUnsupported` → "autostart: not supported on this platform" and exit 1; the flags `--config` / `--data-dir` go into the command
- [x] T044 [P] [US4] Write tests in `internal/tray/exit_test.go` per spec US4 scenarios 1–2: the `exit` click stops the connection loop, closes the event stream, calls `Shell.Quit` once, releases `tray.lock`, and makes no `Shutdown` call; `Main` returns 0 after the shell ends

### Implementation for User Story 4

- [x] T045 [US4] Implement `TrayValueName` and `TrayCommand` in `internal/platform/autostart.go`; make T042 green
- [x] T046 [US4] Implement the `install-autostart` and `uninstall-autostart` commands in `internal/tray/main.go` (use `platform.NewAutostart()`, `os.Executable()`, the given overrides, the data-folder default check like `internal/app/autostart.go`); make T043 green
- [x] T047 [US4] Implement the `exit` click and the clean stop in `internal/tray/controller.go` and `internal/tray/main.go`; make T044 green

**Checkpoint**: all four stories work; the tray starts at login when the user turns it on.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [x] T048 [P] Add a secret test in `internal/tray/secrets_test.go` (SC-005, FR-014, FR-053): run the flows of US1–US4 with `fakeDaemon` whose errors are built around a test token from the secret builder; collect every tooltip, message and the tray log written to a temp file; expect 0 matches of the token and of a sample card text
- [x] T049 [P] Add a test in `internal/tray/arch_test.go` that runs `go list -deps ./cmd/memortex-tray` (skip if `go` is not on `PATH`) and fails if the list contains `modernc.org/sqlite`, `internal/store`, `internal/app`, `internal/redact` or `charm.land/bubbletea/v2` (FR-002); and that only `internal/tray/shell_systray.go` imports `fyne.io/systray` (parse the imports with `go/parser`)
- [x] T050 [P] Update docs: add the `POST /shutdown` row and the `log_dir` field to `specs/007-local-api/contracts/http-api.md` with a link to `specs/008-tray-app/contracts/`; in `docs/design/architecture.md` describe `memortex-tray`, its package `internal/tray`, its only path through `apiclient`, and §State: feature 008 done, next 009; in `docs/prd.md` §7 mark the tray library question as decided (`fyne.io/systray` v1.12.2, research R1 of 008) and add a Changelog line
- [ ] T051 [P] Add the measurement of SC-007 to `specs/008-tray-app/quickstart.md` as a filled-in result after a manual run on Windows: memory and CPU of `memortex-tray` over 10 idle minutes
- [ ] T052 Run `graphify update .`, run `mise run check`, and walk through `specs/008-tray-app/quickstart.md` sections 1–8 on Windows 11; record the results in the task commit message

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies; T003 in parallel with T002 after T001
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories
- **US1 (Phase 3)**: depends on Phase 2 — the MVP
- **US2 (Phase 4)**: depends on Phase 2 and on T018 (controller); the API tasks T021–T024 and
  T029–T032 can start right after Phase 2
- **US3 (Phase 5)**: depends on Phase 2 and T035 (`FindProgram`)
- **US4 (Phase 6)**: depends on Phase 2 and T018
- **Polish (Phase 7)**: depends on all stories

### Within Each User Story

- Test task first (red, with a compiling stub), then the implementation task (green)
- `internal/tray/controller.go` is shared by T018, T035, T041, T047; `internal/tray/launcher.go` by
  T035 and T041; `internal/tray/main.go` by T009, T020, T046, T047: run them in sequence
- T007 (helpers) runs after T006 and before every test task in `internal/tray`

### Parallel Opportunities

- Setup: T003
- Foundational: T004, T008 (T008 after T007)
- US1: T010, T011, T012, T013; then T016 with T014/T015
- US2: T021, T022, T023, T025, T026, T027, T028; then T033, T034
- US3: T038, T039
- US4: T042, T043, T044
- Polish: T048–T051

## Parallel Example: User Story 2

```text
Task: "T021 Shutdown route tests in internal/api/shutdown_test.go"
Task: "T022 Client.Shutdown tests in internal/apiclient/control_test.go"
Task: "T025 Process start tests in internal/platform/process_test.go"
Task: "T028 Restart sequence tests in internal/tray/restart_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (icon and tooltip).
3. Stop and validate: quickstart §1–§3 with a running daemon.

### Incremental Delivery

1. US1 → the user sees the daemon state at a glance (the main value).
2. US2 → control without a terminal; the API gets `POST /shutdown` and `log_dir`.
3. US3 → open `memortex-tui` (and later the panel of 009).
4. US4 → exit and tray autostart; then Polish.
