# Quickstart: Validate the MCP Server

Prerequisites: `mise install`, `mise run build`. Paths below are for Windows; on Linux use the XDG
paths from [contracts/profile-file.md](contracts/profile-file.md).

## 1. Automated checks

1. Run `mise run check`. All gates must pass.
2. Run `mise run test`. The tests in `internal/mcpserver`, `internal/collector/profile` and the new
   store tests must pass. They cover acceptance scenarios of User Stories 1–6.

## 2. Server without a database (FR-005)

1. Run `bin/memortex --data-dir %TEMP%\brain-empty mcp` from an MCP inspector or a test client.
2. Call `search` with `{"query": "test"}`.
3. Expect a tool error: `brain database not found at ...; start the daemon: memortex run`.
4. Close stdin. Expect exit code 0 within 2 seconds.

## 3. Profile cards (User Stories 2 and 5)

1. Create `%APPDATA%\memortex\profile.md` with two `##` sections. Put a fake token
   `sk-ant-api03-...` in one section.
2. Run `bin/memortex run`. Wait for the first profile sync. It runs soon after the start.
3. Run `bin/memortex search --type person <a word from a section>`. Expect the profile card.
4. Expect `[REDACTED:` in the card summary and no token.
5. Edit one section. After the next sync, expect the same card id with the new text.
6. Delete the file. After the next sync, expect `profile_missing` in `memortex status` and the
   cards still in search.

## 4. Real agent (SC-002, SC-003)

1. Connect Claude Code: `claude mcp add --scope user brain -- "<abs path>\memortex.exe" mcp`.
2. Start a new Claude Code session and run `/mcp`. Expect `brain` connected with 4 tools.
3. Ask: "Who am I and what do I work on?". Expect the agent to call `about_me`.
4. Ask 5 control questions about past work (intent SC-4). Expect at least 4 correct answers.
5. Ask "show card <id>". Expect atoms and the session path from `get_card`.

## 5. Concurrency (SC-005)

1. Run the store concurrency test: `go test ./internal/app -run TestMCPReadsWhileDaemonWrites`.
2. Expect 0 failed tool calls and 0 failed writes.

## 6. Latency and startup (SC-001, SC-003)

1. Run `go test ./internal/mcpserver -run 'Startup|P95' -v`. Expect the p95 of `search` over 10,000
   cards at 100 ms or less, and the first `tools/list` answer within 1 second.
2. Run `go test ./internal/mcpserver -bench BenchmarkSearchTool10k -run '^$' -benchtime=200x`.
3. Measured on 2026-11-07, Windows 11 dev machine: `search` p95 = 53 ms in the test (200 calls) and
   55 ms in the benchmark; the first `tools/list` answered in 3 ms.
4. CI (`CI=true`) skips the p95 tests, because shared runner timing is not stable. Set `MEMORTEX_PERF=1`
   to run them in CI.
