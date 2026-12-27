# Quickstart: Card Quality and Card Feedback

Validation guide. Contracts: [http-api.md](contracts/http-api.md), [mcp-tools.md](contracts/mcp-tools.md),
[cli.md](contracts/cli.md), [ui.md](contracts/ui.md). Data: [data-model.md](data-model.md).

## Prerequisites

- `mise run build` is green; the daemon runs (`bin/memortex run`) with some cards.
- The MCP server is connected to Claude Code (`docs/mcp-setup.md`).

## Automated checks

1. Run `mise run check`. Expect green.
2. Run `mise exec -- go test ./internal/quality/... -run Fixture -v`. Expect the SC-001 fixture test
   to pass (≥ 90% found, ≤ 5% false flags).
3. Run `mise exec -- go test ./internal/search/... -run Benchmark -bench Feedback -p 1`. Expect top 8
   ≤ 100 ms on 10 000 cards with 5 000 marks (SC-005).

## Manual scenarios

1. **Report (US1).** Run `bin/memortex status`. Expect a `Quality:` line ("not built yet" during
   the first minute, then counts).
2. Open the panel, go to "Quality". Expect tiles, a by-origin table, the worst list and duplicate
   groups. Press "Rebuild now"; expect "Built just now".
3. **Mark by agent (US2).** In Claude Code ask: "search the brain for X and mark the first card wrong
   with reason 'test token sk-ant-api03-AAAA…'". Expect a confirmation. Open the card in the panel:
   the reason shows `[REDACTED:…]` (SC-004).
4. Repeat the same mark within 10 minutes. Expect "Already saved".
5. **Rank (US3).** Search the same query again. Expect the card lower and flagged "Marked wrong" (SC-003).
6. **Mark by user.** Run `bin/memortex rate <id> useful`. Expect `Card <id> marked useful (…)`.
7. **Usage (US4).** Run a few agent searches. In the panel quality page, check that the returned cards
   are no longer counted as unused (when older than the window).
8. **Daemon down.** Stop the daemon. Call `rate_card` from the agent. Expect the "daemon is not
   running" error. Run an agent search: it still answers.
9. **TUI.** Open `memortex-tui`, status screen. Expect the `quality` row.
