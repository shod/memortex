# Data Model: Daemon Runtime

No store schema change. This feature uses tables from feature 001 (`sources`, `sync_runs`,
`segments`, views `v_status`, `v_source_stats`) and adds runtime entities that live in memory or
in small files in the data folder.

## Config (in memory, read once at start)

| Field | Type | Default | Rule |
|---|---|---|---|
| ConfigPath | path | see [contracts/config.md](contracts/config.md) | flag > env > default |
| DataDir | path | per-user local data folder | flag > env > `data_dir` key > default |
| LogLevel | enum | `info` | one of `debug`, `info`, `warn`, `error` |
| LogMaxSizeMB | int | 10 | 1…1024 |
| LogMaxFiles | int | 5 | 1…100 |
| ShutdownTimeout | duration | 10s | 1s…120s |

Derived paths: `StorePath = DataDir/memortex.db`, `LogPath = DataDir/logs/memortex.log`,
`LockPath = DataDir/run.lock`, `RunInfoPath = DataDir/run.json`.

Validation: unknown key, syntax error or out-of-range value → `config.Error{Path, Line, Column, Msg}`
(exit code 3).

## RunInfo (`run.json`)

`run` writes this file after the lock succeeds and removes it on a clean stop.

| Field | Type |
|---|---|
| pid | int |
| started_at | RFC 3339 UTC |
| version | string |
| exe | absolute path |
| data_dir | absolute path |

The file is written by atomic replace (temp file + rename). A stale file with a free lock means
"not running".

## Lock (`run.lock`)

States: **free** → **held** (by `run`) → **free** (on exit or crash; the OS releases it).
`Probe()` returns held or free and does not keep the lock.

## Source schedule (in memory, scheduler)

| Field | Source |
|---|---|
| SourceID, Name, Kind | `sources` |
| Enabled | `sources.enabled` |
| Interval | `sources.sync_interval_s` (minimum 60 s; lower values are raised to 60 s with a warning) |
| LastStartMono, LastStartWall | in memory; zero at daemon start, so the first run is due at once |
| Busy | in memory |
| PendingTrigger | in memory: a `manual` request that waits until the source is idle |

State per source: **idle** → (due or triggered) → **running** → **idle**. A trigger while
**running** is merged (dropped). A source that is removed or disabled while **running** finishes
its run and is then dropped.

## Sync run (store, `sync_runs`)

Each scheduler run creates one row: `trigger` = `timer` or `manual`. The final `status` is `ok`,
`partial` (the job reports partial work) or `failed` (error or panic). `error` holds
`<Kind>: <SafeMsg>` of a `scheduler.JobError`, `job failed: <Go type name>` for any other error,
or `job panicked`. It never holds collected text (constitution II).

## Segment recovery (store, `segments`)

`RequeueProcessing` changes `status = 'processing'` to `'pending'`. It keeps `attempts`,
`next_attempt_at` and `last_error`. It runs at start (before the scheduler) and at stop (after the
jobs end).

## Status report (output of `status`)

Fields: `running`, `pid`, `started_at`, `version`, `config_path`, `data_dir`, `store_path`,
`log_path`, `store_present`, `schema_version`, `cards_total`, `queue_pending`, `queue_failed`,
`last_sync_at`, `sources[] {id, name, kind, enabled, interval_s, last_sync_at, last_status}`,
`autostart {supported, installed, command, target_exists}`. JSON field names are as listed. When
`store_present` is false, the store counters are omitted.

## Autostart record (Windows registry)

Key `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`. Value name: `memortex` for the default
data folder, `memortex-<first 8 hex of sha256(DataDir)>` otherwise. Value data: see
[contracts/cli.md](contracts/cli.md).
