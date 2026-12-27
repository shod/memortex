# Quickstart: Daemon Runtime

Validation guide. Commands: [contracts/cli.md](contracts/cli.md). Configuration:
[contracts/config.md](contracts/config.md).

## Prerequisites

1. Run `mise install`.
2. Run `mise run build`. The binary is `bin/memortex` (`.exe` on Windows).
3. Set a test data folder, so the real data stays untouched. PowerShell:
   `$env:MEMORTEX_DATA_DIR = "$env:TEMP\brain-qs"`.

## Automated checks

1. Run `mise run test`. All tests pass, including the subprocess tests in `cmd/memortex`.
2. Run `mise run check`. All gates pass.

## Scenario 1 — start, status, stop (US-1, US-3)

1. Run `bin/memortex run` in terminal A. Expect a `ready` log line in less than 3 s.
2. Run `bin/memortex status` in terminal B. Expect `running: true`, a pid and the paths, exit 0.
3. Press Ctrl+C in terminal A. Expect a `stopped` log line with `reason=signal`, exit 0.
4. Run `status` again. Expect `running: false`, exit 5.

## Scenario 2 — single instance (US-2)

1. Start `run` in terminal A.
2. Run `run` in terminal B. Expect the "already running" message with the pid, exit 4.
3. Stop the process of terminal A with Task Manager.
4. Run `run` again. Expect a normal start.

## Scenario 3 — configuration and paths (US-6)

1. Run `status --json` with no overrides. Check `config_path` and `data_dir` (Windows: under
   `%APPDATA%\memortex` and `%LOCALAPPDATA%\memortex`).
2. Write `log_format = "xml"` (an unknown key) into a test configuration file.
3. Run `status --config <file>`. Expect `config error: <file>:1:1: unknown key log_format`, exit 3.
4. Write `log_level = "xml"` (a bad value of a real key). Run `status --config <file>` again. Expect a config error, exit 3.

## Scenario 4 — logs (US-7)

1. Set `log_max_size_mb = 1` and `log_max_files = 2` in a test configuration file.
2. Run `run --log-level debug` and let it write for some time.
3. Check that `logs/` holds at most 3 files.

## Scenario 5 — autostart (US-5, Windows, manual)

1. Run `install-autostart` as a normal user. Expect no elevation prompt.
2. Log off and log on. Expect no console window.
3. Run `status`. Expect `running: true` and `autostart.installed: true`.
4. Run `uninstall-autostart` two times. Expect `autostart not installed` the second time, exit 0.

`uninstall-autostart` needs a valid configuration file; fix a broken file first (known limit).

## Scenario 6 — idle budget (NFR-03, manual)

1. Leave `run` idle for 10 minutes.
2. Check Task Manager. Expect memory ≤ 100 MB and CPU near 0%.

## Scenario 7 — debug search (US-8)

1. Use a store with cards (feature 001 fixtures).
2. Run `search --limit 3 sqlite migration`. Expect 3 ranked rows.
3. Run the same command with `--json`. Expect a JSON list.

## Results

Date: 2026-11-05. Platform: Windows 11. Binary: `memortex 7cd2385 (7cd2385, 2026-11-05T00:54:01Z)`,
built with `mise run build`. All runs used a test folder under `%TEMP%` (`MEMORTEX_DATA_DIR`,
`MEMORTEX_CONFIG`). The real `%APPDATA%` and `%LOCALAPPDATA%` folders were not written. The test
folder was deleted at the end.

| Scenario | Result | Evidence |
|---|---|---|
| 1 Start, status, stop | PASS (step 3 by automated test) | manual CLI + automated test |
| 2 Single instance | PASS | manual CLI |
| 3 Configuration and paths | PASS | manual CLI |
| 4 Logs | PASS (rotation by automated test) | manual CLI + automated test |
| 5 Autostart (SC-005) | manual, after merge - owner check | not run |
| 6 Idle budget (SC-007) | manual, after merge - owner check | not run |
| 7 Debug search | PASS (ranked rows by automated test) | manual CLI + automated test |

### Scenario 1

- Step 1: ran `run` in the background. The `ready` record is in `logs/memortex.log`.
  The record is less than 0.1 s after `started_at`. PASS.
- Step 2: `status` printed `running: true`, the pid, the paths and `store_present: true`.
  Exit 0. `status --json` printed the same data. PASS.
- Step 3: not done by hand. A background process in this shell has no console to send Ctrl+C to.
  I tried `AttachConsole` and `GenerateConsoleCtrlEvent(CTRL_C)` from PowerShell. The daemon did
  not stop, so I killed it. This is a limit of the shell, not a daemon result. Evidence instead:
  `go test -count=1 ./cmd/memortex/ -run TestStopCleanSignal -v` passed. It checks exit 0
  and the last log record `stopped` with `reason=signal`. The owner can repeat this step by
  hand in a real terminal.
- Step 4: after the process was stopped, `status` printed `running: false`. Exit 5. PASS.

### Scenario 2

- Step 2: a second `run` printed
  `memortex is already running (pid 23976, since 2026-11-05T00:54:11Z, data <path>)`. Exit 4. PASS.
- Step 3: stopped the first process with `Stop-Process -Force` (same as Task Manager).
  `status` printed `running: false`, exit 5. PASS.
- Step 4: `run` started normally (new pid, new `ready` record). PASS.

### Scenario 3

- Step 1: `status --json` with no overrides and no env variables. `config_path` is
  `%APPDATA%\memortex\config.toml`. `data_dir` is `%LOCALAPPDATA%\memortex`. `status` did not
  create the folder. PASS.
- Steps 2 and 3: the key `log_format` does not exist in the config contract, so I tested two files.
  `log_format = "xml"` gave `config error: <file>:1:1: unknown key log_format`, exit 3.
  `log_level = "xml"` gave
  `config error: <file>:1:1: log_level: must be debug, info, warn or error, got "xml"`, exit 3. PASS.

### Scenario 4

- Steps 1 and 2: config with `log_max_size_mb = 1` and `log_max_files = 2`. Ran
  `run --log-level debug` for 20 s.
- Step 3: `logs/` held 1 file (277 bytes). An idle daemon writes very little, so it did not reach
  1 MB. I did not create fake load. The live check shows at most 3 files, but it does not prove
  rotation. Rotation is proven by the automated tests in `internal/logging`:
  `TestRotatingWriterRotatesAndShifts`, `TestRotatingWriterDeletesFilesAboveMax`,
  `TestRotatingWriterTotalSizeBound` and others (all PASS, `go test -count=1 ./internal/logging/`).
  PASS.

### Scenario 5

Manual, after merge - owner check. `install-autostart` was not run in this check.

### Scenario 6

Manual, after merge - owner check. The 10-minute idle check on the real binary needs a human.
The automated idle test (T051) covers goroutines and heap only.

### Scenario 7

- Steps 2 and 3 on an empty store: `search --limit 3 sqlite migration` printed nothing, exit 0.
  `search --limit 3 --json sqlite migration` printed `[]`, exit 0. A missing store printed
  `store not found: <path>\memortex.db`, exit 1. PASS.
- Ranked rows were not checked by hand, because the test store has no cards. Evidence instead:
  `go test -count=1 ./internal/app/ -run Search -v` passed 8 tests, including
  `TestSearchCommandTextRows` and `TestSearchCommandJSON`.
