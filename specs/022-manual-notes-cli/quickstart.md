# Quickstart: Manual Notes and Memory CLI

Validation guide. Commands and outputs: [contracts/cli.md](contracts/cli.md),
[contracts/mcp-tools.md](contracts/mcp-tools.md).

## Prerequisites

1. Run `mise run build`.
2. Start the daemon: `bin/memortex run`.
3. Open a second terminal in a project folder (for example this repository).

## 1. Record a decision (US1)

1. Run `bin/memortex note --decision --reason "out of scope" "We keep FTS5 only"`.
2. Expect `Saved decision #<id> in project memortex.` and exit 0.
3. Run the same command again. Expect `Already saved: decision #<id> ...` with the same id.
4. Run `bin/memortex search FTS5 only`. Expect the card in the results.

## 2. Secrets are masked (US1, SC-004)

1. Run `bin/memortex note "token ghp_<36 fake characters>"`.
2. Run `bin/memortex card <id>`. Expect `[REDACTED:github_token]` and no token text.

## 3. Daemon stopped (US1)

1. Stop the daemon.
2. Run `bin/memortex note "test"`. Expect the "daemon does not run" message and exit 1.
3. Run `bin/memortex decisions`. Expect the decisions (reads do not need the daemon).

## 4. CLI equals MCP (US2, SC-002)

1. Run `bin/memortex decisions --json`.
2. Call `get_decisions` with the same project from an MCP client.
3. Compare the card ids and their order. Expect the same.

## 5. SessionStart hook (US3)

1. Follow `docs/session-start-hook.md`.
2. Start a Claude Code session in the project folder.
3. Ask the agent "which decisions do you see for this project?". Expect the recorded decision.

## Automated checks

- `mise run test` — unit, API, MCP and CLI tests, including the CLI-vs-MCP equality test.
- `mise run check` — all quality gates.
