---

description: "Task list for feature 002 Daemon Runtime"
---

# Tasks: Daemon Runtime

**Input**: Design documents from `specs/002-daemon-runtime/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/

**Tests**: Required. Constitution VI makes queue and scheduling logic test-first. Write each test
task first and make sure it fails before the implementation task. Subprocess tests build the binary
once per test run (`go build` into `t.TempDir()` in `TestMain`).

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US8)

## Path Conventions

- Entry point: `cmd/memortex/`
- Runtime: `internal/app/`, scheduler `internal/app/scheduler/`
- Config and paths: `internal/config/` (fixtures in `internal/config/testdata/`)
- Logging: `internal/logging/`
- OS-specific code: `internal/platform/` (build tags `windows` / `!windows`)
- Store additions: `internal/store/`

---

## Phase 1: Setup

**Purpose**: Dependencies, architecture rules, package skeleton

- [x] T001 Add `github.com/pelletier/go-toml/v2@v2.4.3` and promote `golang.org/x/sys` to a direct dependency in `go.mod` (`mise exec -- go get ...`, then `go mod tidy`) (research R2, R4)
- [x] T002 Add components to `.go-arch-lint.yml`: `logging: { in: internal/logging/** }` (add to `commonComponents`), `platform: { in: internal/platform/** }` with `deps.platform.anyVendorDeps: true` (leaf); keep `cmd` → `app` only; run `mise exec -- go-arch-lint check`
- [x] T003 [P] Create package docs `internal/config/doc.go`, `internal/logging/doc.go`, `internal/platform/doc.go`, `internal/app/doc.go`, `internal/app/scheduler/doc.go` (one-paragraph package comment each; reference `specs/002-daemon-runtime/contracts/`)
- [x] T004 [P] Add `BuildDate` to `internal/version/version.go` and update `String()` to `memortex <version> (<commit>, <build date>)`; update `internal/version/version_test.go`; pass `-X ...Version`, `-X ...Commit`, `-X ...BuildDate` in the `build` task of `mise.toml` (research R13, spec FR-007)

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: Configuration, paths, logging base, store methods and the command dispatcher. All
stories need this.

**⚠️ CRITICAL**: No user story work starts before this phase is complete.

- [x] T005 Write tests `internal/config/paths_test.go` for `DefaultPaths(goos string, env func(string) string, home string) (configPath, dataDir string, err error)`: Windows uses `APPDATA\memortex\config.toml` and `LOCALAPPDATA\memortex`; Linux uses `XDG_CONFIG_HOME` / `XDG_DATA_HOME` with fallbacks `~/.config` and `~/.local/share`; missing `APPDATA` on Windows → error; paths with spaces and Cyrillic stay intact (research R3, spec FR-008)
- [x] T006 Implement `internal/config/paths.go`: `DefaultPaths` as tested in T005; derived paths `StorePath = DataDir/memortex.db`, `LogPath = DataDir/logs/memortex.log`, `LockPath = DataDir/run.lock`, `RunInfoPath = DataDir/run.json` (data-model.md Config)
- [x] T007 Create fixtures `internal/config/testdata/`: `valid.toml` (all keys), `empty.toml`, `unknown-key.toml` (`log_format = "xml"` on line 1), `syntax-error.toml`, `bad-type.toml` (`log_max_files = "five"`), `out-of-range.toml` (`log_max_size_mb = 0`, `shutdown_timeout = "500ms"`), `bad-level.toml` (`log_level = "verbose"`)
- [x] T008 Write tests `internal/config/config_test.go` for `Load(path string) (File, error)` and `Resolve(flags Overrides, env func(string) string, goos, home string) (Config, error)`: missing file → defaults; each bad fixture → `*config.Error` with path, line and column (when known) and a message; ranges "LogMaxSizeMB 1…1024", "LogMaxFiles 1…100", "ShutdownTimeout 1s…120s", "LogLevel one of debug, info, warn, error"; priority flag > env (`MEMORTEX_CONFIG`, `MEMORTEX_DATA_DIR`, `MEMORTEX_LOG_LEVEL`) > file (`data_dir`, `log_level`) > default; empty env values are ignored (contracts/config.md, spec FR-009, FR-010)
- [x] T009 Implement `internal/config/config.go`: `File`, `Overrides`, `Config`, `Error` (type `config.Error`, no `nolint`; `Error()` = `config error: <path>:<line>:<column>: <problem>`), `Load` with go-toml v2 `DisallowUnknownFields()` mapping `DecodeError` / `StrictMissingError` positions, `Resolve`, defaults (10 MB, 5 files, 10 s, info) (research R2); delete the placeholder `internal/config/deps.go` (go-toml is now imported for real)
- [x] T010 Write tests `internal/logging/guard_test.go`: a logger built by `New(w io.Writer, level slog.Level)` writes JSON; attributes with keys `text`, `content`, `prompt`, `query`, `summary`, `token`, `api_key`, `password`, `secret`, `authorization` (any case, also inside groups) are written as `[REDACTED]`; a `Secret("abc")` value is written as `***`; records below the level are dropped (research R9, spec FR-025, FR-026)
- [x] T011 Implement `internal/logging/logging.go` and `internal/logging/secret.go`: `New`, the `ReplaceAttr` deny-list guard, `Secret` type with `LogValue() slog.Value` = `***`, `ParseLevel(string) (slog.Level, error)`; `Tee(handlers ...slog.Handler)` for file + console output
- [x] T012 Write tests `internal/store/runtime_test.go`: `RequeueProcessing` moves only `processing` segments to `pending` and keeps `attempts`, `next_attempt_at`, `last_error`, returns the count, and returns `ErrReadOnly` in ReadOnly mode; `Status` returns `v_status` values (`queue_pending`, `queue_failed`, `cards_total`, `last_sync_at`); `ListSources` returns all sources with `enabled` and `sync_interval_s`; `LastSyncs` returns per source the last finished run time and status (data-model.md Segment recovery, Status report; research R10)
- [x] T013 Implement `internal/store/runtime.go`: `RequeueProcessing(ctx) (int64, error)`, `Status(ctx) (StatusCounts, error)`, `ListSources(ctx) ([]Source, error)`, `LastSyncs(ctx) (map[int64]LastSync, error)`; each write method returns `ErrReadOnly` in ReadOnly mode (contracts/scheduler.md "Store methods used")
- [x] T014 Write tests `internal/app/cli_test.go` for `app.Main(args []string, stdout, stderr io.Writer, env func(string) string) int`: unknown command → usage on stderr and exit 2; unknown flag → exit 2; `-h` → help, exit 0; global flags `--config`, `--data-dir`, `--log-level` accepted before and after the command; `version` prints the version line and exits 0; a bad config → `config error: ...` and exit 3 (contracts/cli.md, research R1, R12, spec FR-001, FR-002, FR-007)
- [x] T015 Implement `internal/app/cli.go` (dispatcher, `flag.FlagSet` per command, exit-code constants 0/1/2/3/4/5/130, help text per command) and `internal/app/version.go`; replace `cmd/memortex/main.go` with `os.Exit(app.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))`; commands not yet built return exit 1 with `not implemented`
- [x] T016 Create subprocess test harness `cmd/memortex/main_test.go`: `TestMain` builds the binary into a temp folder with `CGO_ENABLED=0`; helper `runBin(t, env, args...)` and `startBin(t, env, args...)` (returns process, stdout/stderr buffers, `waitForLog(msg)` reading the log file); every test sets `MEMORTEX_DATA_DIR` and `MEMORTEX_CONFIG` to temp paths; add `TestVersion` (exit 0, version line)

**Checkpoint**: configuration resolves, logs are guarded, the binary dispatches commands.

---

## Phase 3: User Story 1 - Start the daemon and see that it works (Priority: P1) 🎯 MVP

**Goal**: `run` starts, creates the data folder and store, logs `ready`; `status` reports state.

**Independent Test**: Start `run`, call `status` from another process, stop, call `status` again.

### Tests for User Story 1

- [x] T017 [P] [US1] Write tests `internal/app/status_test.go` for `BuildStatus(ctx, cfg, probe) (StatusReport, error)` and its text/JSON rendering: no store → `store_present=false`, counters omitted, data folder not created; store with fixture rows → counters and per-source `last_sync_at`/`last_status`; running (fake probe + `run.json`) vs not running; JSON field names exactly as in data-model.md "Status report"
- [x] T018 [P] [US1] Write subprocess tests in `cmd/memortex/run_test.go`: `run` on an empty temp data folder creates the folder, `memortex.db` and `logs/memortex.log`, and logs `msg="ready"` within 3 s (SC-001); `status` while running → exit 0, `running: true`, pid; after stop → exit 5, `running: false` (spec US1 scenarios 1–3)

### Implementation for User Story 1

- [x] T019 [US1] Implement `internal/app/runinfo.go`: `RunInfo` (`pid`, `started_at` RFC 3339 UTC, `version`, `exe`, `data_dir`), `WriteRunInfo` (temp file + rename), `ReadRunInfo`, `RemoveRunInfo` (data-model.md RunInfo)
- [x] T020 [US1] Implement `internal/app/run.go` first slice: resolve config → create data folder and `logs/` (spec FR-012) → open log file (plain append writer for now) → `store.Open(ReadWrite)` → write `run.json` → log `ready` → wait for context cancel → close store → remove `run.json` → log `stopped` with `reason`; disk or permission errors → message on stderr and exit 1 (spec FR-003, edge case "disk full or read-only")
- [x] T021 [US1] Implement `internal/app/status.go`: `BuildStatus`, text renderer (aligned `key: value`), `--json`; opens the store ReadOnly only when the file exists; exit 0 running / 5 not running / 1 error; autostart field filled through a small `AutostartStatus` interface defined in `internal/app/status.go` (a stub returns `supported=false`; T041 replaces it with the `internal/platform` implementation) (spec FR-004, research R10)
- [x] T022 [US1] Handle a store with a newer schema version: `run` and `status` report `store schema version N is newer than this program` and exit 1 (`store.ErrSchemaTooNew`) (spec edge case); add a case to `cmd/memortex/run_test.go`

**Checkpoint**: MVP — the daemon starts, `status` shows it, Ctrl+C stops it.

---

## Phase 4: User Story 2 - Only one daemon writes to the store (Priority: P1)

**Goal**: An OS lock per data folder; a second `run` reports "already running".

**Independent Test**: Start `run` two times on one data folder; kill the first; start again.

### Tests for User Story 2

- [x] T023 [P] [US2] Write tests `internal/platform/lock_test.go` (both platforms): `AcquireLock(path)` succeeds on a free file; a second `AcquireLock` from a child process on the same path fails with `ErrLocked`; `ProbeLock` returns held/free and does not keep the lock; after `Release` (and after the child process is killed) the lock is free; deleting the file while held does not free the lock for a new `AcquireLock` (research R4, spec FR-013, edge case "user deletes the lock file")
- [x] T024 [P] [US2] Write subprocess tests `cmd/memortex/lock_test.go`: second `run` → stderr `memortex is already running (pid <n>, since <t>, data <dir>)`, exit 4, in under 2 s (SC-002, loop 20 times); after killing the first process, `run` starts; `status`, `search`, `mcp` while `run` is active do not report "already running"; two `run` with different `MEMORTEX_DATA_DIR` both start (spec US2, US6 scenario 5)

### Implementation for User Story 2

- [x] T025 [P] [US2] Implement `internal/platform/lock.go` (API, `ErrLocked`), `internal/platform/lock_windows.go` (`LockFileEx` with `LOCKFILE_EXCLUSIVE_LOCK|LOCKFILE_FAIL_IMMEDIATELY`, `UnlockFileEx`) and `internal/platform/lock_unix.go` (`flock(LOCK_EX|LOCK_NB)`); move the `x/sys` imports here and delete the placeholders `internal/config/deps_windows.go` and `internal/config/deps_unix.go`
- [x] T026 [US2] Wire the lock into `internal/app/run.go`: acquire before the store opens, retry for up to 1 s, on `ErrLocked` read `run.json` and print the "already running" message, exit 4; release after the store closes. Wire `ProbeLock` into `internal/app/status.go` (running = lock held; `run.json` is only for details) (spec FR-014, FR-015)

**Checkpoint**: one writer per data folder, no stale-lock blocks.

---

## Phase 5: User Story 3 - Clean stop without lost or stuck work (Priority: P1)

**Goal**: Stop sequence and start-up recovery of `processing` segments.

**Independent Test**: A test job holds segments in `processing` and an open transaction; send a
stop signal; check the store.

### Tests for User Story 3

- [x] T027 [P] [US3] Write tests `internal/app/lifecycle_test.go` for `Lifecycle` with an injected scheduler stub: stop order "stop scheduler → cancel jobs → wait ≤ ShutdownTimeout → RequeueProcessing (2 s timeout) → close store"; jobs that ignore cancel are abandoned after the timeout and requeue still runs; recovery at start runs `RequeueProcessing` before the scheduler starts and logs the count; an uncommitted transaction of a job leaves no rows after stop (research R7, spec FR-016, FR-017)
- [x] T028 [P] [US3] Write subprocess tests `cmd/memortex/stop_test.go`: seed segments with status `processing` and `attempts=2`, start `run`, check they are `pending` with `attempts=2` after `ready`; send a stop signal (Linux: SIGTERM, Windows: `CTRL_BREAK_EVENT` to a child started with `CREATE_NEW_PROCESS_GROUP`) → exit 0 within `shutdown_timeout + 2 s`, last log record `stopped` with `reason=signal` (SC-004); a second signal during a slow stop → exit 130; kill (no clean stop) then restart → 0 segments in `processing` (SC-003, loop 20 times)

### Implementation for User Story 3

- [x] T029 [US3] Implement `internal/app/lifecycle.go`: start-up recovery, stop sequence, `ShutdownTimeout` from config; `runDaemon` keeps lock, `run.json`, log and store opening and calls `Lifecycle.Start` / `Lifecycle.Stop(reason)` (as built)
- [x] T030 [US3] Implement signal handling in `internal/app/run.go`: `signal.Notify` on one channel for `os.Interrupt` and `syscall.SIGTERM` (as built; needed to see the second signal); a second signal → log `forced stop` and `os.Exit(130)`; a signal before the store is open → clean exit with no store changes (research R6, spec FR-018, edge cases)

**Checkpoint**: no stuck `processing` segments after any stop.

---

## Phase 6: User Story 4 - Sync runs by itself on a schedule (Priority: P1)

**Goal**: The scheduler and the job contract from contracts/scheduler.md.

**Independent Test**: Fake source with a short interval and a fake clock; check runs, overlap,
sleep, triggers.

### Tests for User Story 4

- [x] T031 [P] [US4] Write tests `internal/app/scheduler/scheduler_test.go` with a fake clock (monotonic and wall readings separately) and a fake job kind: first run within one tick after `Run`; next run after the interval; a run longer than the interval is not started twice and the missed start is skipped (FR-029); wall jump of 3 h with no monotonic change → exactly one run per source (FR-030); wall jump backwards → no extra run; disabled source → no run; interval change in the store → used on the next tick; source added while running → picked up on the next tick; interval below 60 s → raised to 60 s with one warning (data-model.md "minimum 60 s") (spec US4 scenarios 1–3, 5–7)
- [x] T032 [P] [US4] Write tests `internal/app/scheduler/runs_test.go`: each run writes one `sync_runs` row with `trigger` `timer` or `manual`; a `*scheduler.JobError{Kind, SafeMsg}` → status `failed` and `error = "<Kind>: <SafeMsg>"`; any other error (also one that wraps planted session text) → `error = "job failed: <Go type name>"` and the planted text is in no row and no log record (constitution II); job panic → `failed`, the scheduler keeps running and other sources still run; `Result.Partial` → `partial`; unknown kind → one warning per daemon life, no row (FR-031, contracts/scheduler.md)
- [x] T033 [P] [US4] Write tests `internal/app/scheduler/trigger_test.go`: `Trigger(id)` on an idle source starts a run at once with trigger `manual`; on a busy source it merges (no second run, no queued run); `TriggerAll()` starts every idle enabled source; `Run` returns after context cancel and `Wait(timeout)` reports whether all jobs ended (FR-033, spec US4 scenario 8)

### Implementation for User Story 4

- [x] T034 [US4] Implement `internal/app/scheduler/job.go` (`Trigger`, `Result`, `Job`, `JobError`, `Factory`, `Registry`, `safeErrorText(err) string`) and `internal/app/scheduler/clock.go` (`Clock` interface as built: `Mono() time.Duration`, `Wall()` with `Round(0)`, `NewTicker(d)`; real and fake implementations; fake in `scheduler/schedtest`) (contracts/scheduler.md, research R8)
- [x] T035 [US4] Implement `internal/app/scheduler/scheduler.go`: `New`, options `WithClock`, `WithLogger`, `WithTick` (default 30 s), planning loop, due rule (monotonic OR wall ≥ interval), per-source busy state, run wrapper with `StartSyncRun` / `FinishSyncRun` and `recover()`, `Trigger`, `TriggerAll`, `Wait`; no goroutine per idle source (research R8, R14)
- [x] T036 [US4] Wire the scheduler into `internal/app/lifecycle.go` as its `Runner` (replaces `idleRunner`): start after recovery; a scheduler `Run` error other than cancel must stop the daemon with exit 1 (phase-5 review), stop first in the stop sequence; an empty `Registry` in this feature (sources of unknown kind are skipped with a warning); expose `Lifecycle.Scheduler()` for features 007/008 (spec FR-034)
- [x] T037 [US4] Add subprocess test `cmd/memortex/scheduler_test.go`: with no sources the daemon stays healthy for 3 ticks (`WithTick` overridden by the hidden env `MEMORTEX_TEST_TICK=200ms`, documented in `internal/app/run.go` as test-only) and logs no errors (spec US4 scenario 7)

**Checkpoint**: P1 stories done; the runtime is ready for the Claude Code collector (feature 004).

---

## Phase 7: User Story 5 - Daemon starts by itself at Windows login (Priority: P2)

**Goal**: `install-autostart` / `uninstall-autostart` through HKCU Run with a headless console.

**Independent Test**: Install, check the registry value, install again, uninstall two times.

### Tests for User Story 5

- [x] T038 [P] [US5] Write tests `internal/platform/autostart_test.go`: `ValueName(dataDir, isDefault)` → `memortex` or `memortex-<first 8 hex of sha256(DataDir)>`; `Command(exe, overrides)` → `"<SystemRoot>\System32\conhost.exe" --headless "<exe>" run [--config "<p>"] [--data-dir "<p>"]` with quoting for spaces (contracts/cli.md)
- [x] T039 [P] [US5] Write tests `internal/platform/autostart_windows_test.go` (build tag `windows`): with a unique test value name, `Install` writes one value, a second `Install` keeps one value with the new command, `Status` returns installed + command + `target_exists`, `Uninstall` removes it, a second `Uninstall` returns `ErrNotInstalled`; cleanup in `t.Cleanup`. `internal/platform/autostart_other_test.go` (build tag `!windows`): every call returns `ErrUnsupported` (spec US5 scenarios 1, 3–6)

### Implementation for User Story 5

- [x] T040 [US5] Implement `internal/platform/autostart.go` (`Autostart` interface, `ValueName`, `Command`, `ErrNotInstalled`, `ErrUnsupported`), `internal/platform/autostart_windows.go` (`golang.org/x/sys/windows/registry`, key `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`), `internal/platform/autostart_other.go` (research R5, spec FR-019–FR-022)
- [x] T041 [US5] Implement `internal/app/autostart.go`: commands `install-autostart` and `uninstall-autostart` with the outputs and exit codes from contracts/cli.md; the absolute program path from `os.Executable()`; fill the autostart field of `status` (replace the T021 stub)

**Checkpoint**: autostart works for a normal user; manual check in quickstart Scenario 5.

---

## Phase 8: User Story 6 - Configuration and data paths (Priority: P2)

**Goal**: End-to-end proof of the config contract on the real binary.

**Independent Test**: Run `status --json` with defaults, env and flags; check paths and errors.

- [x] T042 [P] [US6] Write subprocess tests `cmd/memortex/config_test.go`: `status --json` shows `config_path` and `data_dir` from env; a flag wins over env; `data_dir` from the file is used when no flag and no env; `unknown-key.toml` → stderr `config error: <path>:1:1: ...`, exit 3, `run` does not start; missing config file → defaults, no error (spec US6 scenarios 2–4, FR-009, FR-010)
- [x] T043 [US6] Ensure the configuration file is read only once at start and never written: add a test in `internal/app/run_test.go` (as built: the running config is visible through `runDaemonWith`) that changes the file after start and checks that the running config does not change (spec edge case "configuration file is saved while the daemon runs", FR-011)

**Checkpoint**: configuration behaves as in contracts/config.md.

---

## Phase 9: User Story 7 - Logs that help and never leak secrets (Priority: P2)

**Goal**: Size rotation and a proven "no secrets, no collected text" rule.

**Independent Test**: Small rotation size, many records; scan all log files for planted secrets.

### Tests for User Story 7

- [x] T044 [P] [US7] Write tests `internal/logging/rotate_test.go` for `NewRotatingWriter(path string, maxBytes int64, maxFiles int)`: writing past `maxBytes` creates `.1`, shifts `.1` → `.2`, deletes files above `maxFiles`; total size never exceeds `(maxFiles + 1) × maxBytes` (SC-009); concurrent writes from 8 goroutines lose no line; a folder that cannot be written → error from the constructor (spec FR-024, edge case "log folder cannot be written")
- [x] T045 [P] [US7] Write test `internal/app/logsafety_test.go`: run `Lifecycle` with a config that holds a `Secret` value, a fake scheduler job that returns an error whose cause wraps collected text, and logging at debug level; then scan every file in `logs/` for the planted secrets (`sk-ant-api03-TESTSECRET`, `ghp_TESTSECRET0000`) and the planted session text → 0 hits; also check `sync_runs.error` in the store → 0 hits (SC-008, spec FR-026, constitution II)

### Implementation for User Story 7

- [x] T046 [US7] Implement `internal/logging/rotate.go`: the rotating writer (mutex, close before rename for Windows, research R9)
- [x] T047 [US7] Wire logging into `internal/app/run.go`: rotating file writer with `LogMaxSizeMB` / `LogMaxFiles` from config; text handler to stderr when stderr is a terminal (`run`) or always to stderr (`mcp`); if the log folder cannot be written, print one warning to stderr and continue with stderr only; job errors are logged with the same safe text as `sync_runs.error` (T032 rule: `JobError` kind + safe message, else the Go type name only) (spec FR-023, FR-027)

**Checkpoint**: logs rotate and stay clean.

---

## Phase 10: User Story 8 - Debug search from the command line (Priority: P3)

**Goal**: `search` command on top of feature 001.

**Independent Test**: Fixture store; run `search` with filters; compare with expected top cards.

- [x] T048 [P] [US8] Write tests `internal/app/search_test.go` with `storetest.SeedCards` and `internal/search/testdata/cards.json`: text rows `rank score #id type project date title`; `--json` list with fields `rank, score, card_id, title, summary, type, project, occurred_at`; filters `--project`, `--type`, `--namespace`, `--since`, `--until`, `--limit` map to `search.Query`; empty query → exit 2; missing store → `store not found: <path>`, exit 1, no file created; store opened ReadOnly (contracts/cli.md `search`, spec FR-005)
- [x] T049 [US8] Implement `internal/app/search.go` (`search` command); add a subprocess case in `cmd/memortex/lock_test.go` that `search` works while `run` is active (spec US8 scenario 3)
- [x] T050 [P] [US8] Implement `internal/app/mcp.go` (`mcp` stub): no stdout output, stderr `mcp: no tools available yet (feature 006)`, exit 1; logging goes to stderr only (phase-9 decision: only `run` owns the log file); test in `internal/app/cli_test.go` asserts empty stdout (research R11, spec FR-006, FR-027)

**Checkpoint**: all user stories done.

---

## Phase 11: Polish & Cross-Cutting Concerns

- [x] T051 [P] Write test `internal/app/idle_test.go`: start `Lifecycle` with no sources and `MEMORTEX_TEST_TICK`, wait 5 ticks, check goroutine count is stable (≤ start + 2) and `runtime.MemStats.HeapAlloc` < 32 MiB; set `debug.SetMemoryLimit(64 << 20)` in `run` (research R14, NFR-03, SC-007)
- [x] T052 [P] Add a `mise` task `build:cross` in `mise.toml` that runs `CGO_ENABLED=0 go build -o /dev/null ./cmd/memortex` (use a temp output path that works on Windows) for `GOOS=windows` and `GOOS=linux`; add `build:cross` to the `check` task dependencies (NFR-04, SC-010)
- [x] T053 [P] Update `docs/design/architecture.md` "State" and the components table (`internal/config`, `internal/logging`, `internal/platform`, `internal/app/scheduler`); update `README.md` (if present) with the commands from contracts/cli.md
- [x] T054 Run quickstart.md Scenarios 1–4 and 7 by hand on Windows; record results in `specs/002-daemon-runtime/quickstart.md` "Results" section; Scenario 5 (autostart after login, SC-005) and Scenario 6 (10-minute idle, SC-007 on the real binary) need a human: mark them "manual, after merge — owner check" in the Results section
- [x] T055 Run `graphify update .` and `mise run check`; fix every finding

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories.
- **US1 (Phase 3)**: depends on Foundational. MVP.
- **US2 (Phase 4)**: depends on US1 (`run.go`, `status.go`, `runinfo.go`).
- **US3 (Phase 5)**: depends on US2 (lock release order in the stop sequence).
- **US4 (Phase 6)**: scheduler package (T031–T035) depends only on Foundational; wiring (T036,
  T037) depends on US3 (`lifecycle.go`).
- **US5 (Phase 7)**: depends on US1 (`status` autostart field).
- **US6 (Phase 8)**: depends on US1.
- **US7 (Phase 9)**: depends on US3 (`Lifecycle`) and US4 (scheduler error logging).
- **US8 (Phase 10)**: depends on Foundational only (and US2 for the T049 subprocess case).
- **Polish (Phase 11)**: depends on all stories.

### Within Each Story

- Tests first, and they fail; then implementation.
- `internal/platform` before `internal/app` wiring.

### Parallel Opportunities

- T003, T004 in Setup.
- T005–T009 (config), T010–T011 (logging), T012–T013 (store) are independent groups in Phase 2.
- Test tasks marked [P] inside each story.
- The scheduler package (T031–T035) can be built in parallel with US2/US3.
- US5 and US8 can run in parallel with US4 after US1.

## Parallel Example: User Story 4

```text
Task: "T031 scheduler_test.go (due rule, overlap, sleep)"
Task: "T032 runs_test.go (sync_runs rows, errors, panics)"
Task: "T033 trigger_test.go (manual trigger, merge)"
```

## Implementation Strategy

### MVP First

1. Phase 1 Setup, Phase 2 Foundational.
2. Phase 3 (US1): the daemon starts and `status` works.
3. Stop and validate with quickstart Scenario 1.

### Incremental Delivery

1. US2 + US3: safe single writer with clean stops.
2. US4: scheduler; the runtime is ready for feature 004.
3. US5–US7: autostart, config proof, logs.
4. US8: debug search.
5. Polish.
