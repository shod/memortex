# Quickstart: validate the local API

Prerequisites: `mise install`, `mise run build`, a test data folder. Commands use Git Bash; on
PowerShell use `curl.exe`.

## 1. Automated checks

1. Run `mise run check`. All gates must pass.
2. Run `mise run test`. The `internal/api`, `internal/apiclient` and `internal/store` tests must
   pass.
3. Optional: run the perf tests with `mise exec -- go test ./internal/api -run TestPerf -v`. They
   skip with `-short` and when `CI` is set. Set `MEMORTEX_PERF=1` to run them in CI.

### Measured numbers

Measured on 2026-11-08, Windows 11, the development laptop, `go test ./internal/api -run TestPerf`.

| Check | Budget | Measured |
| --- | --- | --- |
| `GET /search` round trip, 10 000 cards, 200 calls (SC-001) | p95 ≤ 150 ms | p50 46.0 ms, p95 53.2 ms, max 59.3 ms |
| Event delivery, 3 streams, 200 events each (SC-002) | p95 ≤ 1 s | p50 < 1 ms, p95 < 1 ms, max 0.65 ms |
| Idle daemon with 3 open streams, 10 minutes (SC-004) | Sys ≤ 100 MB, CPU < 1 % | Sys 13.8 MB at start, 18.1 MB at end; CPU 0.097 % of one core |

The event test reads the monotonic clock. "< 1 ms" means the value rounds to 0 ms at this precision.

## 2. Start the daemon with a test folder

1. Set `MEMORTEX_DATA_DIR` to a new temporary folder and `MEMORTEX_CONFIG` to `config.toml` in a second
   temporary folder (`CONFIG_DIR`).
2. Run `bin/memortex run`.
3. Run `bin/memortex status`. Expect `API: on 127.0.0.1:47821` and `Paused: no`.
4. Check that `api.token` exists next to the config file and `run.json` has `api_addr`.

## 3. Access checks (User Story 1)

1. Put the token in a shell variable: `T=$(cat "$CONFIG_DIR/api.token")`.
2. Run `curl -s -H "Authorization: Bearer $T" http://127.0.0.1:47821/status`. Expect a Status
   JSON ([contracts/http-api.md](contracts/http-api.md)).
3. Run the same call without the header. Expect 401 `unauthorized`.
4. Run it with `-H "Origin: http://evil.example"`. Expect 403 `forbidden_origin`.
5. Run it with `-H "Host: evil.example:47821"`. Expect 421 `misdirected_host`.
6. Run `netstat -ano | findstr 47821` (Windows). Expect only `127.0.0.1:47821` in `LISTENING`.

## 4. Read endpoints (User Stories 2, 4)

1. Call `/search?q=sqlite`. Expect at most 8 hits with `score`.
2. Call `/cards?limit=5`, then `/cards?limit=5&cursor=<next_cursor>`. Expect no repeated ids.
3. Call `/cards/<id>` and `/graph?card=<id>` for one id from step 2.
4. Call `/sources`, `/queue`, `/costs`. Compare the counts with `memortex status --json`.

## 5. Events (User Story 3)

1. Run `curl -N -H "Authorization: Bearer $T" http://127.0.0.1:47821/events` in a second shell.
2. Expect `event: hello` at once and `: ping` every 15 seconds.
3. Run `curl -X POST -H "Authorization: Bearer $T" -d '{}' http://127.0.0.1:47821/sync`.
4. Expect `sync.started` and `sync.finished` in the second shell within 1 second of each fact.

## 6. Control (User Story 5)

1. Call `POST /sync/pause`. Expect `"paused": true`; `status` shows `Paused: yes`.
2. Call `POST /sync`. Expect 409 `paused`.
3. Restart the daemon. Expect `Paused: yes` again.
4. Call `POST /sync/resume`. Expect `"paused": false`.
5. Call `PATCH /settings` with `{"budget.daily_usd": 2}`. Expect the new value in `GET /settings`.
6. Call `PATCH /settings` with `{"budget.daily_usd": 5000}`. Expect 422 and no change.

## 7. Failure modes

1. Start a second program on port 47821, then start the daemon. Expect the daemon to run,
   `API: failed (port_in_use)` in `status`, and collection to continue.
2. Stop the daemon with an open `/events` stream. Expect the stream to end and the daemon to exit
   within `shutdown_timeout`. This step needs SIGINT or SIGTERM. On Windows, use Ctrl+C in the
   terminal of the daemon. The automated tests also cover it. Checked on 2026-11-08 on Windows with
   Ctrl+Break: the stream ended at once, and the daemon logged `stopped` and exited with code 0
   within 4.2 s.
3. Search the log file for the token and for the query text of step 4.1. Expect 0 matches.
4. Run the idle resource check (SC-004). It starts the daemon with the API, opens 3 `/events`
   streams, makes no request, and waits 10 minutes:

   ```bash
   mise exec -- go test -tags apiidle ./internal/app -run TestAPIIdleResources -v -timeout 15m
   ```

   Expect the test to pass: memory at most 100 MB and average CPU below 1 % of one core. The test
   logs both numbers. Memory is the Go runtime `Sys` value, and CPU is the runtime CPU time minus
   idle time (the daemon, the 3 clients and the test run in one process). For a short smoke run set
   `MEMORTEX_IDLE_MINUTES=1`.
