# Quickstart: validate `memortex doctor`

## Prerequisites

1. Run `mise install`.
2. Run `mise run build`. The binary is `bin/memortex`.
3. Use a temporary data folder: set `MEMORTEX_DATA_DIR` to a new empty folder.

## Scenario 1: healthy setup (US1)

1. Start the daemon: `bin/memortex run` in a second terminal.
2. Add the MCP entry: `claude mcp add --scope user memortex -- <full path>/memortex mcp`.
3. Run `bin/memortex doctor`.
4. Expect: every line is `OK` or `SKIP`/`WARN` for optional items. Exit code 0.

## Scenario 2: daemon stopped (US1)

1. Stop the daemon.
2. Run `bin/memortex doctor`.
3. Expect: `FAIL daemon` with the hint to start it. `write probe` and `collector` do not say `OK`.
   Exit code 1.

## Scenario 3: write refused (US1)

1. Make the data folder read-only, then start the daemon (or use the test that fakes a failing store).
2. Run `bin/memortex doctor`.
3. Expect: config checks pass, `FAIL write probe`. Exit code 1.

## Scenario 4: wrong binary path (US1)

1. Change the path in the MCP entry to a file that does not exist.
2. Run `bin/memortex doctor`.
3. Expect: `FAIL ... MCP entry` that names the path. The handshake check is `SKIP`.

## Scenario 5: JSON and secrets (US2)

1. Run `bin/memortex doctor --json`.
2. Parse the output. Expect one entry per check and `exit_code` equal to the process exit code.
3. Search the output for the token (the content of `api.token`). Expect no match.

## Scenario 6: LLM check (US3)

1. Run `bin/memortex doctor`. Expect `SKIP llm provider` and no provider call (check the cost counter).
2. Run `bin/memortex doctor --llm`. Expect one provider call and `OK` or `FAIL llm provider`.

## Automated

- `mise run test` runs the unit tests and the integration test (built binary, temporary folder).
- `mise run check` must pass.

## Phase 3 validation (T019)

Result of the hand run on Windows. No scenario changed in meaning and no code needed a fix.

- Integration test (`go test ./cmd/memortex/ -run Doctor`): 3 of 3 pass.
- Setup used: a binary built into a temporary folder, a fake home (`HOME` and `USERPROFILE`) with its own
  `.claude.json` and `settings.json`, an empty `MEMORTEX_DATA_DIR`, and a free `api_port` in a temporary
  `config.toml` (set through `MEMORTEX_CONFIG`). The real Claude config was not used.
- Scenario 1 (healthy): pass. Exit 0. Optional items are `WARN` (session hook, collector with no session yet) or `SKIP` (llm provider).
- Scenario 2 (daemon stopped): pass. Exit 1. `FAIL daemon`, `FAIL write probe` and `FAIL collector` show the hint to start the daemon.
  Note: `MCP handshake` stays `OK` because the handshake starts its own `memortex mcp` process and does not need the daemon.
- Scenario 3 (write refused): covered by tests only (`internal/store/probe_test.go`, `internal/api/doctor_test.go`,
  `internal/doctor/report_test.go`). A read-only data folder is not reliable on Windows.
- Scenario 4 (wrong binary path): pass. Exit 1. `FAIL claude-code: MCP entry` names the path and the handshake is `SKIP`.
- Output notes: the line names are `claude-code: MCP entry`, `claude-code: MCP handshake`,
  `claude-code: session hook` and `claude-code: retention`.

## Validation result

Hand run of scenarios 1 to 6 on Windows with the final code of this phase (T031). No scenario changed in meaning
and no code was fixed in this task.

Setup: a fresh binary built into a temporary folder (not `bin/`), a fake home (`HOME` and `USERPROFILE`) with its
own `.claude.json` and `settings.json`, an empty `MEMORTEX_DATA_DIR`, and a free `api_port` (47933) in a temporary
`config.toml` (set through `MEMORTEX_CONFIG`). The real Claude config and the live daemon were not touched.
The scenario daemon was stopped after the run.

- Scenario 1 (healthy): pass. Exit 0, `6 ok, 2 warn, 0 fail, 1 skipped`. The warnings are the optional items
  `session hook` and `collector` (no session yet).
- Scenario 2 (daemon stopped): pass. Exit 1. `FAIL daemon`, `FAIL write probe` and `FAIL collector` show the hint to
  start the daemon. `MCP handshake` stays `OK` because it starts its own `memortex mcp` process.
- Scenario 3 (write refused): covered by tests only (`internal/store/probe_test.go`, `internal/api/doctor_test.go`,
  `internal/doctor/report_test.go`). A read-only data folder is not reliable on Windows.
- Scenario 4 (wrong binary path): pass. Exit 1. `FAIL claude-code: MCP entry` names the path. The handshake is `SKIP`.
- Scenario 5 (JSON and secrets): pass. `doctor --json` is valid JSON with 9 entries and `exit_code` 0, equal to the
  process exit code. The content of `api.token` does not appear in the output (0 matches).
- Scenario 6 (LLM check): partial.
  - Step 1 pass: `doctor` prints `SKIP llm provider  not checked; use --llm` and makes no provider call.
  - Step 2 with the fake home: FAIL. Output: `FAIL llm provider  the LLM provider call failed: provider claude-cli:
    provider: claude reported an error: success`. The `claude` CLI has no login in the fake home.
  - Step 2 with the real home (only for this one command; `doctor --llm` only reads config and makes one small call,
    and it writes nothing to `~/.claude.json`): pass. Output: `OK    llm provider  the provider answers`. Exit 0.
  - The default provider is `claude-cli`, so the open question about a missing `Schema` in `doctorLLM` did not show
    in this run. It would matter for the `anthropic-api` provider, which was not run.
  - Fixed after the review: `doctorLLM` now sends a small JSON schema, and the llm check has its own
    25 s limit (`doctor.LLMLimit`), longer than the 20 s call limit.
