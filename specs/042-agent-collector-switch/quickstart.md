# Quickstart: Check the Collector Switch

Formats: [`contracts/config.md`](contracts/config.md), [`contracts/outputs.md`](contracts/outputs.md).

## Prerequisites

1. Run `mise install` and `mise run setup`.
2. Run `mise run build`.

## Automated checks

1. Run `mise exec -- go test -p 2 ./internal/config/ ./internal/store/ ./internal/carder/`.
2. Run `mise exec -- go test -p 2 ./internal/app/... ./internal/api/ ./internal/tui/`.
3. Run `mise exec -- go test -p 2 ./internal/panel/ ./internal/tray/ ./internal/doctor/`.
4. Run `mise run check`.

Each User Story has one end-to-end test through config and daemon to the API or the status.

## Manual check

> **Warning**: do not use the data folder or the config of the live daemon. The live daemon holds
> port 47821.

1. Make an empty temporary folder for the data and the config.
2. Write a `config.toml` there with `api_port = 0` and `collectors.claude_code = false`.
3. Run `bin/memortex run --config <file> --data-dir <folder>`.
4. Run `bin/memortex status --config <file> --data-dir <folder>` in a second terminal.

Expected result:

- The status shows `claude_code` as `disabled (config)` with `no source yet`.
- The log has no sync run and no watcher for Claude Code.

## Scenario checks

| Story | Action | Expected result |
|---|---|---|
| US1 | Claude Code off, new session files present, one Markdown source | no new session or segment; Markdown syncs |
| US1 | Codex off, waiting Codex segments in the queue | no LLM call for them; Claude Code cards are made |
| US1 | `POST /sync` for the off source | `202`, the name is in `off` |
| US2 | Sync, turn off, restart, search | all old cards are found |
| US2 | Add a session file, turn on, restart | only the new session is added; no duplicate |
| US3 | Off source with an old warning and a failed last run | `disabled (config)`, counts, no warning, no failed state |
