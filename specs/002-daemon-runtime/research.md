# Research: Daemon Runtime

Feature: [spec.md](spec.md) · Plan: [plan.md](plan.md) · Date: 2026-11-04

Each entry: Decision, Rationale, Alternatives considered.

## R1. Command-line parsing

- **Decision**: Standard library `flag`, one `flag.FlagSet` per command, and a small dispatcher in
  `cmd/memortex`. Global flags `--config` and `--data-dir` are accepted by every command.
- **Rationale**: Seven commands with few flags. The standard library is enough (constitution VIII).
- **Alternatives**: `spf13/cobra` (large dependency tree, generated help we do not need);
  `urfave/cli` (same reason).

## R2. Configuration file format and parser

- **Decision**: TOML (`config.toml`, PRD FR-11), parsed with `github.com/pelletier/go-toml/v2`
  v2.4.3 with `DisallowUnknownFields()`. A `DecodeError` and a `StrictMissingError` give the line
  and the column for the message in spec FR-010.
- **Rationale**: The PRD fixes TOML. The standard library has no TOML parser. go-toml v2 gives
  strict mode and positions in errors, so it covers FR-010 without extra code.
- **Alternatives**: `BurntSushi/toml` v1.6.0 (good, but unknown keys come back as a list with no
  line numbers; strict mode needs extra code); own parser (too much code for a full TOML grammar);
  JSON (breaks the PRD contract and is not comfortable to edit by hand).

## R3. Default paths

- **Decision**: Own function `config.DefaultPaths(goos, env)`:
  - Windows: config `%APPDATA%\memortex\config.toml`; data `%LOCALAPPDATA%\memortex\`.
  - Linux: config `$XDG_CONFIG_HOME/memortex/config.toml` (default `~/.config`); data
    `$XDG_DATA_HOME/memortex/` (default `~/.local/share`).
  - Overrides: flag > environment (`MEMORTEX_CONFIG`, `MEMORTEX_DATA_DIR`) > `data_dir` key in the
    configuration file > default.
  - Inside the data folder: `memortex.db`, `logs/memortex.log`, `run.lock`, `run.json`.
- **Rationale**: `os.UserConfigDir` is right for the configuration file on both systems, but
  `os.UserCacheDir` on Linux points to `~/.cache`, which is wrong for a store. A pure function
  with the environment as input is easy to test on both platforms (constitution X).
- **Alternatives**: `adrg/xdg` (extra dependency for ten lines of code).

## R4. Single instance

- **Decision**: An OS lock on `run.lock` in the data folder, held for the life of `run`:
  - Windows: `LockFileEx` with `LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY` through
    `golang.org/x/sys/windows` (already an indirect dependency, promoted to direct).
  - Linux: `flock(LOCK_EX|LOCK_NB)` through `golang.org/x/sys/unix`.
  - Linux: `flock` on the data folder; the file lock alone does not survive deletion of `run.lock`.
    `run.lock` is still created as a marker file.
  - After the lock succeeds, `run` writes `run.json` (process identifier, start time, program
    version, program path) with an atomic replace. `status` reads `run.json` and probes the lock.
  - The probe in `status` tries the lock without waiting and releases it at once. To make a race
    with a starting `run` harmless, `run` retries the lock for up to 1 second before it reports
    "already running".
  - ProbeLock never creates the lock file; a missing file or folder means not held.
- **Rationale**: The OS frees the lock when the process dies, so a crash never blocks the next
  start (spec FR-013). A deleted lock file does not matter on Windows: an open handle keeps the
  file, and on Linux the lock is on the data folder, whose inode does not change (edge case "user deletes the lock file").
- **Alternatives**: PID file plus "is the process alive" check (PID reuse gives false "already
  running"); named mutex on Windows (no Linux twin, harder to test; also not tied to the data
  folder without name hashing); a local TCP port (conflicts with feature 007 and firewalls).

## R5. Autostart without administrator rights and without a window

- **Decision**: Per-user registry value in `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`,
  name `memortex` (plus a short hash of the data folder when a non-default data folder is used,
  so a test copy does not overwrite the real one). The value is
  `"%SystemRoot%\System32\conhost.exe" --headless "<program path>" run [--config ...] [--data-dir ...]`.
  Access through `golang.org/x/sys/windows/registry`.
- **Rationale**: HKCU Run needs no elevation (spec FR-019). A console program started from the
  Run key opens a terminal window on Windows 11; `conhost.exe --headless` starts the console host
  with no window and is present on Windows 10 1809+ and Windows 11. The program stays one console
  binary, so `status` and `search` still print to the terminal.
- **Risk**: `--headless` is not formally documented. Mitigation: the quickstart has a manual check
  after login; if it fails, fallback F1 is to start `run --detach`, which re-starts the program
  with `CREATE_NO_WINDOW | DETACHED_PROCESS` (a short flash is possible). F1 is not built now.
- **Alternatives**: Task Scheduler "at logon" task (creation usually needs elevation; COM API is
  heavy); shortcut in the Startup folder (needs a `.lnk` writer through COM, same window problem);
  build with `-H windowsgui` (breaks console output of the debug commands); a Windows service
  (needs admin, runs in another session, cannot see the user's folders well).

## R6. Stop signals

- **Decision**: `signal.NotifyContext` for `os.Interrupt` and `syscall.SIGTERM`. On Windows the Go
  runtime maps `CTRL_C`/`CTRL_BREAK` to `os.Interrupt` and `CTRL_CLOSE`/`CTRL_LOGOFF`/
  `CTRL_SHUTDOWN` to `SIGTERM`. A second signal ends the process at once with code 130
  (spec FR-018).
- **Rationale**: Covers every stop path from the spec with the standard library.
- **Note**: Windows gives a console process about 5 seconds after `CTRL_CLOSE` and less on
  shutdown. The daemon may be killed before the 10-second limit; recovery at the next start
  (spec FR-016) covers this case, so no store state depends on a clean stop.

## R7. Stop sequence and recovery

- **Decision**: Order of a stop: (1) the scheduler stops starting jobs; (2) the root context of
  the jobs is cancelled; (3) wait for jobs up to `shutdown_timeout` (default 10 s); (4) requeue
  every segment in status `processing` to `pending` with a 2-second store timeout; (5) close the
  store; (6) remove `run.json`, release the lock, log "stopped" with the reason.
  At start, step (4) also runs before the scheduler starts (spec FR-016).
- **Rationale**: Only this daemon writes the store (constitution IV), so every `processing`
  segment belongs to its own jobs; the requeue does not need job ownership data. SQLite rolls back
  any transaction that is not committed when the connection closes, which gives spec FR-017 "no
  partial change". The requeue keeps `attempts` unchanged (spec US-3 scenario 1).
- **Edge**: The ReadWrite store has one connection. A job stuck inside a transaction blocks the
  requeue; the 2-second timeout lets the daemon exit anyway, and the next start requeues.
- **Alternatives**: Ownership column on segments (schema change for no gain in a single-writer
  design).

## R8. Scheduler

- **Decision**: Package `internal/app/scheduler`:
  - A `Job` contract: `Run(ctx, trigger) (Result, error)`. A `Registry` maps a source kind to a
    job factory. Later features (004 and up) register their kinds; feature 002 registers none.
  - A planning loop with a 30-second tick (spec FR-032 asks for at most 1 minute). On each tick it
    reloads the enabled sources from the store, so added, removed, disabled and re-timed sources
    take effect without a restart.
  - Due rule: a source is due when it is idle and either the monotonic time or the wall time since
    its last start is at least its interval. The monotonic clock does not jump with clock changes;
    the wall clock catches computer sleep (the monotonic clock may not count sleep). Both readings
    give at most one run per source, so a long sleep gives exactly one run (FR-030).
  - The first run of each source is due within the first tick after start (≤ 30 s + start-up).
  - `Trigger(sourceID)` / `TriggerAll()` put a request on a buffered channel; a request for a busy
    source is merged (no second run, FR-033).
  - Each run: `StartSyncRun`, job, `FinishSyncRun` with `ok` / `partial` / `failed` and the error
    kind; a panic is recovered and recorded as `failed` (FR-031). Error text in the store and log
    is the error kind and message from our code, never collected text.
  - A source whose kind has no registered job is logged once per daemon life at "warn" and skipped.
  - Time and tick come through an injected clock, so tests run with a fake clock.
- **Rationale**: Small, testable, no dependency. One goroutine per running job, none when idle,
  which fits NFR-03.
- **Alternatives**: `robfig/cron` (cron expressions are not needed; no "skip if busy" and no
  sleep handling out of the box); one timer per source (harder to reload settings and to test).

## R9. Logging and rotation

- **Decision**: `log/slog` JSON handler to a file, plus a text handler to standard error when a
  console is attached in `run` mode. Own size-based rotating writer in `internal/logging`
  (≈ 100 lines): on reaching `log_max_size_mb` (default 10) it closes the file, shifts
  `memortex.log.N` → `.N+1`, renames the current file to `.1`, deletes files above
  `log_max_files` (default 5) and opens a new file. Writes are serialized with a mutex.
- **Secret safety** (spec FR-026, constitution II):
  - Rule: components log identifiers, counts, durations, error kinds and paths only.
  - Guard: a `ReplaceAttr` hook replaces the value of any attribute whose key is in a deny list
    (`text`, `content`, `prompt`, `query`, `summary`, `token`, `api_key`, `password`, `secret`,
    `authorization`) with `[REDACTED]`.
  - Secret configuration values use a `logging.Secret` type whose `LogValue` is `***`.
  - A test sends known secrets and text through the daemon start, a fake job and an error path and
    then scans every log file (SC-008).
- **Windows note**: The writer closes the file before rename (Windows cannot rename an open file
  that another handle holds; we hold the only handle).
- **One writer**: `mcp` does not write the daemon log file, so only the `run` daemon rotates it.
- **Alternatives**: `natefinch/lumberjack` v2 (no release since 2023, more features than needed:
  time rotation, compression); `log/syslog` (no Windows).

## R10. `status` data

- **Decision**: `status` opens the store in `ReadOnly` mode and reads the `v_status` view and the
  last finished sync per source from `sync_runs`. Running state comes from `run.json` plus the lock
  probe. Autostart state comes from the registry value (Windows) or "not supported". Output:
  aligned text or JSON (`--json`). Exit 0 when running, 5 when not running.
- **New store methods**: `Status(ctx)`, `ListSources(ctx)`, `LastSyncs(ctx)`,
  `RequeueProcessing(ctx) (int64, error)`. No schema change.

## R11. `mcp` until feature 006

- **Decision**: `mcp` sets up logging to standard error only, opens nothing on standard output,
  prints "mcp: no tools available yet (feature 006)" to standard error and exits with code 1.
  `mcp` does not write the daemon log file, so only one process rotates it.
- **Rationale**: Spec FR-006 and FR-027. Feature 006 replaces the body; the entry point, the
  logging mode and the read-only store opening stay.

## R12. Exit codes

| Code | Meaning |
|---|---|
| 0 | success; `status`: daemon running |
| 1 | general failure |
| 2 | usage error (unknown command or flag) |
| 3 | configuration error |
| 4 | `run`: already running |
| 5 | `status`: not running |
| 130 | ended by a second stop signal |

## R13. Version and build data

- **Decision**: Add `BuildDate` to `internal/version` (set through `-ldflags -X`); `mise run build`
  passes version, commit and date. `version` prints all three.

## R14. Idle resource budget (NFR-03)

- **Decision**: No goroutine wakes more often than every 30 seconds when idle; the ReadWrite store
  keeps one connection; `debug.SetMemoryLimit(64 MiB)` as a soft limit for the Go heap. A test
  runs the daemon loop with no sources and checks the number of goroutines and the heap after
  start; the quickstart has a 10-minute manual check with Task Manager.
