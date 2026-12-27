# Quickstart: validate the tray app (memortex-tray)

Spec: [spec.md](spec.md) · Contracts: [contracts/](contracts/) · Data model: [data-model.md](data-model.md)

## Prerequisites

1. Run `mise install` and `mise run setup` once.
2. Use Windows 11 for the manual checks. Linux is for the build and the tests only.
3. Use a test profile, so that the checks do not touch your real data:
   `$env:MEMORTEX_DATA_DIR = "$env:TEMP\memortex-tray-test"`.

## 1. Automated checks

1. Run `mise run check`. It must pass.
2. Run `mise run test`. The tests of `internal/tray`, `internal/api` (shutdown route, `log_dir`),
   `internal/apiclient` and `internal/platform` must pass.
3. Run `mise run build:cross`. The tray must build for Windows and Linux with `CGO_ENABLED=0`.

Expected: the acceptance scenarios of User Stories 1, 2 and 4 run as tests without a notification
area (SC-006).

## 2. Build

1. Run `mise run build`.
2. Make sure that `bin/` has `memortex.exe`, `memortex-tui.exe` and `memortex-tray.exe`.
3. Run `bin\memortex-tray.exe --version`. Expected: version line, exit code 0.

## 3. Daemon state on the icon (User Story 1)

1. Start the tray: `bin\memortex-tray.exe`. Expected: no console window; the icon shows "daemon not
   available"; the tooltip says "daemon is not running".
2. Start the daemon: `bin\memortex.exe run`. Expected: within 20 s the icon shows "idle"; the
   tooltip shows cards, queue and today's spend.
3. Choose "Sync now". Expected: "syncing" within 2 s, then "idle" with new counts.
4. Stop the daemon with Ctrl+C. Expected: "daemon not available" within 5 s.

## 4. Menu actions (User Story 2)

1. Start the daemon again and wait for "idle".
2. Choose "Pause". Expected: the tooltip shows "(paused)"; the item text is "Resume"; "Sync now" is
   disabled.
3. Choose "Resume". Expected: the item text is "Pause".
4. Choose "Open logs". Expected: Explorer opens the log folder of the test profile.
5. Choose "Restart daemon". Expected: the icon shows "daemon not available" for a short time, then
   "idle" within 20 s; `bin\memortex.exe status` shows one running daemon with a new PID.
6. Stop the daemon. Open the menu. Expected: "Start daemon" in place of "Restart daemon". Choose
   it. Expected: the daemon runs without a console window.

## 5. Open interface (User Story 3)

1. Make sure that `memortex-panel.exe` is not in `bin\` and not on `PATH`.
2. Choose "Open interface". Expected: a new terminal window with `memortex-tui`.
3. Rename `bin\memortex-tui.exe` for a moment and choose "Open interface" again. Expected: a message
   with the program names and the searched folders. Rename the file back.

## 6. Single instance, exit and autostart (User Story 4)

1. Start a second `bin\memortex-tray.exe`. Expected: it exits at once; there is still one icon.
2. Choose "Exit". Expected: the icon disappears; `bin\memortex.exe status` still shows "running".
3. Run `bin\memortex-tray.exe install-autostart`. Expected: success, no elevation prompt.
4. Sign out and sign in. Expected: the tray icon appears without a console window.
5. Run `bin\memortex-tray.exe uninstall-autostart`. Expected: the record is removed.

## 7. Secrets

1. Search the tray log of the test profile and the visible messages for the API token value.
   Expected: 0 matches (SC-005).

## 8. Cleanup

1. Stop the daemon and the tray.
2. Remove the test folder `$env:TEMP\memortex-tray-test`.
3. Remove the variable: `Remove-Item Env:MEMORTEX_DATA_DIR`.
