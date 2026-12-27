# Quickstart: Card Contradiction Detection

Validation guide. Contracts: [cli.md](contracts/cli.md), [mcp-tools.md](contracts/mcp-tools.md),
[http-api.md](contracts/http-api.md), [llm-io.md](contracts/llm-io.md).

## Prerequisites

1. Run `mise run build`.
2. Make sure that the LLM provider of the carder works (`memortex status` shows no provider
   error).
3. Start the daemon: `bin/memortex run`.
4. Open a second terminal in a project folder (for example this repository).

## 1. Detection finds a stale decision (US1)

1. Record an old decision: `bin/memortex note --decision "We keep the card cache in memory"`.
2. Record the opposite: `bin/memortex note --decision "We moved the card cache to Redis, the in-memory cache is gone"`.
3. Wait up to 15 minutes, or restart the daemon to start a scan at once.
4. Run `bin/memortex card <id of the first note>`. Expect `Superseded by #<id of the second note>`
   (or `Conflicts with ...`).
5. Record an unrelated decision. Expect no mark on it after the next scan.

## 2. Agents see the mark (US2)

1. Run `bin/memortex decisions`. Expect the mark under the old decision.
2. Call `get_decisions` from an MCP client. Expect `superseded_by` on the same card.
3. Run `bin/memortex search card cache`. Expect the same mark in the results.

## 3. Reject a wrong link (US3)

1. Run `bin/memortex reject-link <old id> <new id>`. Expect `Removed ... The pair will not be
   linked again.`
2. Run the same command again. Expect `no automatic link between ...` and exit 1.
3. After the next scan, run `bin/memortex card <old id>`. Expect no mark.

## 4. Panel and TUI (US4)

1. Open the old card in the panel. Expect the mark with a link to the new card.
2. Open the same card in `memortex-tui`. Expect the same mark; open the new card from it.

## 5. Cost (SC-003)

1. Open `/costs` in the panel or run the cost view of the TUI.
2. Expect the detection cost inside the day total, and not above `contradict.daily_usd`.

## 6. Quality on the evaluation set (SC-001, manual)

1. Run `go test -tags llmeval ./internal/app/ -run TestContradictEvalPairs -v`. The test is in
   `internal/app`, because `internal/contradict` may not import the provider packages.
2. Expect at least 8 of 10 contradictions found and at most 1 of 10 other pairs linked.

## Automated checks

- `mise run test` — store, detection (fake provider), runner, API, MCP, CLI, panel and TUI tests.
- `mise run check` — all quality gates.
