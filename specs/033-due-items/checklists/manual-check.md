# Manual check: due items (T031)

Date: 2026-11-29. Platform: Windows 11. Build: `0136bd9` (`bin/memortex.exe`).
Setup: a test config with its own `data_dir`, ports 47921 and 47922, one markdown source, and the
`claude_code` source disabled in the test database, so that only markdown work reached the LLM.
Scenarios: `specs/033-due-items/quickstart.md`, sections 1–6. Today in the check: 2026-11-29.

## Results

| # | Step | Expected | Actual | Result |
| --- | --- | --- | --- | --- |
| 1 | Prepare the notes | 7 files; `bad.md` changed 20 days ago | 7 files created; `bad.md` modification time set to 2026-11-09 | Pass |
| 2 | Index the notes | the source shows 7 files | `status`: `7 files  0 skipped  0 errors  0 stale` | Pass |
| 3.1 | `due` | `late.md`, `today.md`, `soon.md`, `bad.md` (stalled, no date); `Total 4: 1 overdue, 1 due today, 1 upcoming, 1 stalled, 1 bad date.` | the same order and the same counts line; `bad.md` is `STALLED 20d \| no date` | Pass |
| 3.2 | `due --days 30` | `later.md` after `soon.md` | `UPCOMING 30d \| 2026-12-29 \| Later` after `soon.md`; `Total 5` | Pass |
| 3.3 | `due --owner ANNA` | only the notes of `anna` | `late.md`, `soon.md`, `bad.md` | Pass |
| 3.4 | `due --days 400` | exit 1 and `invalid days: must be 0–365` | exit 1 and the same text | Pass |
| 3.5 | `due --json` | one JSON line with the fields of the contract | one line with `today`, `days`, `scope`, `total`, `counts`, `items` | Pass |
| 4.1 | `status` | `due: 1 overdue` after the markdown block | the line follows the `Markdown sources:` block; `GET /status` has `"due": {"overdue": 1}` | Pass |
| 4.2 | No markdown source | no `due:` line | no `due:` line; `GET /status` has no `due` field | Pass |
| 5.1 | MCP server | `list_due` is listed | `tools/list` has `list_due` with the contract description | Pass |
| 5.2 | Agent question | the agent calls `list_due` and lists the same items | `claude -p "What is due this week?"` (haiku) called `list_due` and listed the same 4 items | Pass |
| 5.3 | `scope: "team"` without a bundle | an empty list | `items: []`, `Nothing is due in the next 7 days.` | Pass |
| 6 | Automated checks | `mise run test` and `mise run check` pass | `go test -p 2 ./...` and `mise run check` passed | Pass |

## Notes

- The MCP answer and the CLI answer had the same items in the same order.
- After the markdown source came back to the config, the first sync ran about 20 seconds after the
  restart. Until then the source showed `0 files` and `due` returned no items. Tracked in issue #54.
- `memortex due` ends its output with an extra empty line. Tracked in issue #52.
- A bad date is only a counter; the answer does not name the note. This follows the spec (data-model
  rule 4). Improvement tracked in issue #53.
- Speed on synthetic stores (the time of `memortex due`, with about 73 ms of process start):
  1 year (184,500 cards, 2,000 notes) about 100 ms; 3 years (560,000 cards, 10,000 notes) about
  175 ms; 50,000 notes about 395 ms.
- Ideas for a type filter on notes: issues #55 and #56.
