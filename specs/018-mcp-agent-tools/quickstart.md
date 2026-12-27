# Quickstart: MCP Agent Tools

Validation guide for feature 018. Contracts: [contracts/](contracts/). Data: [data-model.md](data-model.md).

## Prerequisites

1. Run `mise install`.
2. Run `mise run build`. The binary is `bin/memortex`.
3. Use a test data folder. Do not use your real brain data for steps 3-5 of scenario B.

## A. Automated checks

1. Run `mise run test`.
2. Run `mise run check`. It must pass.

Expected test groups (names are a guide):

| Area | What it proves |
|---|---|
| `internal/mcpserver` tool list test | nine tools, each with a description and a schema (FR-001, SC-001) |
| `internal/mcpserver` read tool tests on the two-project fixture | US1 and US2 acceptance scenarios, edge cases |
| `internal/mcpserver` bench test, 10 000 cards | `search_context` < 100 ms, other read tools < 200 ms (SC-002) |
| `internal/outcome` table tests | limits, masking, hash, card build (FR-040, FR-042, FR-043) |
| `internal/outcome` secret test set | 0 secrets in stored rows (SC-004) |
| `internal/store` `RecordOutcome` tests | duplicate → 0 new cards (SC-005), parallel calls, links (FR-045) |
| `internal/search` rank test | outcome card ranks above a session card with the same text (US3-4) |
| `internal/api` route tests | `POST /outcomes`, `POST /mcp/failures`, `GET /status` field |
| `internal/app` e2e test | MCP client → `record_outcome` → daemon → `search_context` finds it in < 5 s (SC-003) |
| `internal/app` status test | failures visible in `status` text and JSON (SC-006) |

## B. Manual check with a real agent

1. Set `MEMORTEX_DATA_DIR=<test-folder>` and start the daemon: `bin/memortex run`.
2. Register the MCP server in Claude Code (see `docs/mcp-setup.md`) with the same `MEMORTEX_DATA_DIR`
   in its `env`.
3. Open Claude Code in a project folder, for example `C:\Projects\stargazer`.
4. Ask the agent: "Call get_project_summary for stargazer, then find_similar_features for login."
   - Expected: a summary with card ids; similar cards only from other projects.
5. Ask the agent to call `record_outcome` with a summary, two decisions, one rejected option and the
   fake GitHub token from the secret test set in `internal/redact/testdata`.
   - Expected: the answer names one outcome card and two decision cards.
6. Ask the agent to call `search_context` with a word from the summary.
   - Expected: the outcome card is in the result. `get_card` shows `[REDACTED:` and no token.
7. Ask the agent to call `record_outcome` again with the same content.
   - Expected: "already recorded", the same card ids.
8. Ask the agent to call the tool `get_context` (a name the server does not have).
   - Expected: an error that lists the nine tools.
9. Run `bin/memortex status` with the same `MEMORTEX_DATA_DIR`.
   - Expected: `MCP failures (24 h): 1` and the last error names `get_context`.
10. Stop the daemon. Ask the agent to call `record_outcome` again.
    - Expected: `the brain daemon does not run; start it. The outcome was not saved`.

## C. Rules file check (SC-001)

1. Open `stargazer/memortex.md`.
2. List every tool name in it.
3. Check that each name is in the tool list of `contracts/mcp-tools.md`.
