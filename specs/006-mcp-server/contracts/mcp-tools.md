# Contract: MCP Tools

Server name `memortex`, version = `memortex` version. Transport: STDIO. Protocol and
schemas: MCP Go SDK v1.8.0. Exactly four tools. All tools read namespace `personal` only.

Every result has one text block (format below) and structured content (shapes in
[../data-model.md](../data-model.md)). Every error is a tool result with `isError: true` and one
plain-words text line; the server keeps running.

## `search`

Description (for the agent): "Search the user's past work (decisions, fixed errors, how-tos, project
context) with plain words. Returns short cards, best first. Call get_card for full
details."

| Argument | Type | Required | Rule |
|---|---|---|---|
| `query` | string | yes | 1–1000 characters after trim |
| `project` | string | no | project slug |
| `type` | string | no | note, decision, task, error_fix, howto, person, idea, run |
| `limit` | integer | no | 1–50; default = store setting `search.top_k` (8) |

Text:

```text
Found 2 cards for "why SQLite":
#42 decision · memortex · 2026-11-03 · SQLite chosen over Postgres
   One-file database, no server, FTS5 for search.
#17 note · memortex · 2026-10-30 · FTS5 tokenizer for Russian
   unicode61 with remove_diacritics; no stemming, so keywords hold word forms.
```

Empty: `No cards found for "<query>".` A query with no searchable words gives the empty answer,
not an error.

## `get_card`

Description: "Get one card in full: exact facts (atoms), keywords, entities, related cards and the
source it came from."

| Argument | Type | Required | Rule |
|---|---|---|---|
| `id` | integer | yes | ≥ 1 |

Text:

```text
#42 decision · memortex · 2026-11-03 · SQLite chosen over Postgres
Importance 3 · pinned: no
<full summary>
Atoms:
- decision: Use SQLite with WAL; only the daemon writes.
- command: go test ./internal/store/...
Keywords: sqlite, postgres, database, ...
Entities: tech sqlite; tech postgres
Related:
#17 note · memortex · 2026-10-30 · FTS5 tokenizer for Russian
Source: claude-code · session 5f1c... · "Pick a database" · C:\Users\...\5f1c....jsonl
```

Sections with no data (`Atoms`, `Entities`, `Related`) are left out. Unknown id:
`card not found: <id>`.

## `recent`

Description: "List the user's newest cards, newest first, for questions like 'what did I do last
week in project X'."

| Argument | Type | Required | Rule |
|---|---|---|---|
| `project` | string | no | project slug |
| `days` | integer | no | 1–365, default 7 |
| `limit` | integer | no | 1–50, default 8 |

Text: `Newest 3 cards in the last 7 days[ in project <slug>]:` then short cards. Empty:
`No cards in the last <days> days[ in project <slug>].`

## `about_me`

Description: "Get who the user is (profile) and what they work on now (active projects of the last
30 days). Call this first in a new conversation."

No arguments.

Text:

```text
Profile:
## Who I am
<full section text>
## Tools
<full section text>

Active projects (last 30 days):
- memortex (memortex): 42 cards, last 2026-11-06
  #120 MCP server plan · #118 Card budget · #115 Collector fix
- scribe (Scribe): 5 cards, last 2026-10-28
  #98 ...
```

No profile cards: `Profile: none. Create <profile_path> with "## " sections; the daemon reads it
within 15 minutes.` No active projects: `Active projects (last 30 days): none.`

## Errors

| Case | Message |
|---|---|
| Bad argument | `invalid <name>: <rule>` (for example `invalid limit: must be 1–50`) |
| Bad type | `invalid type: must be one of note, decision, task, error_fix, howto, person, idea, run` |
| No database | `brain database not found at <path>; start the daemon: memortex run` |
| Schema mismatch | `brain database schema is version <found>, this memortex needs <want>; update memortex or start the daemon to migrate` |
| Other store error | `brain database error: <safe text>` (no card text, no SQL) |
| Unknown project slug | not an error: empty list with the empty text |
