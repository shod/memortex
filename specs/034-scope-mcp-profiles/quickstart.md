# Quickstart: Scope in MCP and Client Profiles

**Feature**: `034-scope-mcp-profiles` | **Spec**: [spec.md](spec.md) | **Contracts**:
[contracts/mcp-tools.md](contracts/mcp-tools.md), [contracts/config-cli-api.md](contracts/config-cli-api.md)

This guide proves the feature end to end. Each scenario names the test that covers it.

## Prerequisites

1. Run `mise install`.
2. Run `mise run build`.
3. Use the control set of feature 030 (`testdata/` fixtures with personal and team sources that
   share words) and a bundle with a valid `sources.yaml`.

## Scenario 1: team scope in MCP (User Story 1)

1. Start an MCP server with the default profile: `memortex mcp`.
2. Call `search` with `{"query": "<shared word>", "scope": "team"}`.
3. Expect only cards with `scope: team` and `effective_scope: team`.
4. Call `get_card` with a personal card id and `scope: team`.
5. Expect the same "not found" reply as for a missing id.

Test: the MCP end-to-end test over the control set calls every data tool with `scope: team` and
counts 0 personal items (SC-001).

## Scenario 2: a profile ceiling (User Story 2)

1. Add a profile to `config.toml`:

   ```toml
   [mcp.profiles.docs-writer]
   max_scope = "team"
   default_scope = "team"
   ```

2. Start `memortex mcp --profile docs-writer`.
3. Call `search` with `scope: all`. Expect `effective_scope: team` and 0 personal cards.
4. Call `search` with `scope: personal`. Expect the error `scope_outside_ceiling`.
5. Start `memortex mcp --profile missing`. Expect exit code 2 and no tool list.

Test: the ceiling table test runs every data tool with every scope value under `max_scope: team`
(SC-002). A second test starts a real MCP session from the config (config → app → mcpserver).

## Scenario 3: no new keys (SC-004)

1. Use a config without `[mcp]` and `[instance] mode`.
2. Run the fixed MCP call set of feature 006 and 018.
3. Expect the same results as before, plus the new `scope` and `effective_scope: all` fields.

Test: the golden replies of the MCP tests stay equal except the new fields.

## Scenario 4: a team-only instance (User Story 3)

1. Set `[instance] mode = "team-only"` and a new `--data-dir`.
2. Start the daemon and let it collect the control set.
3. Open the database read-only and count personal rows in `items`, `segments`, `cards`, `entities`
   and `card_links`. Expect 0 in each table.
4. Check the LLM meter: 0 calls for personal sessions.
5. Call `record_note`. Expect the `team_only` error and no new row.
6. Remove the team rule from `sources.yaml`. Wait up to 5 minutes.
7. Expect the items of that source deleted and one `scope_deletions` row.
8. Break `sources.yaml` (bad YAML). Expect no deletion, all items hidden, a warning in `status`.
9. Start the same daemon in `team-only` mode on a normal database with personal items. Expect exit
   code 2 and the "new data folder" message.

Tests: the daemon end-to-end test in `team-only` mode (SC-003), the purge test (SC-006), the
broken-allowlist test and the start check test.

Note: a source that is added to the allowlist later gets only the sessions that the collector reads
after the change (research R6).

## Scenario 5: explain and list (User Story 4)

1. Call `explain_scope` with `{"path": "<team clone>"}`. Expect `scope: team`, the origin and
   `pattern <p>`.
2. Call `explain_scope` with a personal clone under the default profile. Expect `scope: personal`
   and `no match`.
3. Repeat step 2 with `--profile docs-writer`. Expect only `kind: hidden`, `not in team scope`.
4. Call `list_sources` with `--profile docs-writer`. Expect only team sources; `total` counts team
   sources only.

Test: the leak test searches all replies of the team-ceiling client for the names, paths and
counts of personal sources and expects 0 hits (SC-005).

## Scenario 6: tray (User Story 5)

1. Start the daemon with a valid bundle and the tray.
2. Expect the tooltip line `Scope: team N · personal M · allowlist ok (read HH:MM)`.
3. Break `sources.yaml`. Expect the warning icon and `allowlist invalid` within one tray update.
4. Remove the bundle from the config. Expect no scope line.

Test: the tray view table test over status values, and the tray integration test with the API test
server (SC-008).

## Scenario 7: speed

Run `mise run test` with the search benchmark with `scope: team` on 10,000 cards. Expect top 8 in
100 ms or less (SC-007), scaled by `MEMORTEX_PERF_SLACK`.
