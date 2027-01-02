# Tiny Fix: Add a report of how agents use the MCP tools

**Date**: 2027-01-02
**Type**: feat
**Branch**: feat/mcp-usage-report
**Scope**: small

## What

Add a maintainer script that reads the local session files of Claude Code and prints how agents use
the memortex MCP tools, before and after a date. The numbers decide if parts B and C of
`docs/agent-context-prd.md` are built. Covers AC-FR-01 to AC-FR-05; intent G-1.

## Context

| File | Role |
|------|------|
| `scripts/mcp-usage-report/scan.go` | New — find and read the session files |
| `scripts/mcp-usage-report/main.go` | New — flags, totals, output |
| `scripts/mcp-usage-report/main_test.go` | New — tests with session files built in the test |
| `.go-arch-lint.yml` | Change — a component for the new package |
| `internal/mcpserver/types.go` | Context — the JSON of the answers |

## Facts from real session files

- A session is `<root>/<project>/<id>.jsonl`. A subagent has its own file below a folder
  `subagents`. Other folders can be between them, so walk the whole tree.
- A call is a `tool_use` block in `message.content` of an entry with `"type":"assistant"`; its name
  starts with `mcp__memortex__`. Entries of other types (`api-request-blob`) repeat the same calls
  and have no `timestamp`. Do not count them.
- An answer is a `tool_result` block with the `tool_use_id` of the call. Its `content` is a string
  with JSON, or a list of blocks with `text`. A failed call has `is_error: true`.
- `search` and `search_context` return `cards[].id`. `find_similar_features` returns
  `groups[].cards[].id`. `get_decisions` returns `project` and `items`.
- 30 days hold 2300 files and 3.4 GB. A prototype with 4 workers read them in 11 seconds.

## Requirements

1. `go run ./scripts/mcp-usage-report -date 2027-01-20 -days 14 [-root <folder>]` prints two
   columns: the 14 days before the date, and the 14 days that start at the date. Days are in UTC.
   The default root is `.claude/projects` in the home folder, the default of `-days` is 14, and
   `-date` is required.
2. A session counts in a period when it has an `assistant` entry with a `timestamp` in the period.
   Each call counts in the period of its own timestamp. A `tool_use` ID counts once in a file.
3. Each subagent file is its own session (AC-FR-04). The output shows the sessions and the sessions
   with a read call, with the share, for main sessions, subagents and all.
4. Read tools: `search`, `search_context`, `find_similar_features`, `get_decisions`, `get_card`,
   `recent`, `about_me`, `get_project_summary`, `list_due`.
5. For each period the output also holds (AC-FR-02):
   - the calls and the failed calls for each tool, sorted by name;
   - the median position of the first read call among all tool calls of the session in the period;
   - the sessions with two or more successful `get_decisions` answers for the same project, with the
     share of main sessions and of all sessions;
   - the cards in the answers of the three search tools, and the repeated cards with the share. A
     card is a repeat when an earlier search answer of the same session and period held its ID;
   - the search answers and the empty search answers;
   - the answers of search tools and `get_decisions` that the script could not read.
6. The output holds numbers and tool names only (AC-FR-03). A tool name that does not match
   `^[a-z][a-z0-9_]{0,63}$` is printed as `other`. Errors hold no path, project, query or card text.
7. A bad line, a line over 64 MiB or an unreadable file is skipped and counted. It does not stop the
   report. The output shows both counts.
8. The script is read-only, uses the standard library only and has no network and no LLM call. It
   opens files through `os.Root`. It skips a file that was last changed before the first period.
9. It reads files with at most 4 workers and line by line, not a whole file into memory. It decodes
   JSON only for the lines it needs.
10. The output names the limits (AC-FR-05): no data of Claude Desktop chats and Codex; a change of
    the model or of `CLAUDE.md` can change the result; a compaction is not detected. It prints a
    warning when the second period is not complete. A share with no base is printed as `n/a`.

## Plan

1. Add the component, the reader and its tests.
2. Add the totals, the output and a test of the whole path.

## Out of Scope

- A command of the product, a release file, a change of the database.
- The report with real numbers. The maintainer runs the script; no result is committed.
- Codex session files.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
