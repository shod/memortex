# Contract: MCP Agent Tools

Extends [006 mcp-tools](../../006-mcp-server/contracts/mcp-tools.md). Server name, transport, the
four tools of 006 and the shared rules (one text block + structured content, errors as `isError`
results, namespace `personal`) stay. This contract replaces "exactly four tools" with nine tools
(FR-001). Structured shapes: [../data-model.md](../data-model.md).

`ShortCard` line format is the one of 006 `search`:
`#<id> <type> · <project> · <YYYY-MM-DD> · <title>` and an indented short text line.

## Tool list (FR-001)

`about_me`, `find_similar_features`, `get_card`, `get_decisions`, `get_project_summary`, `recent`,
`record_outcome`, `search`, `search_context`. Each description starts with the work stage.

## `get_project_summary` (FR-010…FR-012)

Description: "Spec Kit specify stage: get one project in depth — path, active period, main
technologies, agreements (pinned and decision cards) and the latest work. Call it first for the
current project; use about_me for all projects."

| Argument | Type | Required | Rule |
|---|---|---|---|
| `project` | string | yes | project slug, case-insensitive |

Text:

```text
Project stargazer (Stargazer) · C:\Projects\stargazer
Active 2026-08-02 … 2026-11-10 · 214 cards
Technologies: flutter, dart, firebase, riverpod
Agreements:
#311 decision · stargazer · 2026-10-21 · Riverpod for state
   ...
Latest work (30 days):
#402 outcome · stargazer · 2026-11-10 · Feature 031 daily card done
   ...
```

- No card in 30 days: the header `Latest work (last known):` and the newest card.
- Unknown project → error: `unknown project "<input>"; known projects: stargazer, scribe, ...`
  (up to 5 closest slugs; "no projects yet" when there are none).

## `search_context` (FR-002)

Description: "Spec Kit specify stage: the same as search — ranked search over past work. Use 2-3
short queries about the feature."

Arguments, rules, text, structured content and errors: exactly as `search` (006), with `outcome`
added to the `type` list. Implementation: the same handler.

## `find_similar_features` (FR-030…FR-033)

Description: "Spec Kit specify stage: find similar features or fixes in OTHER projects (tasks, error
fixes, decisions, runs, outcomes), grouped by project. The current project is excluded by default."

| Argument | Type | Required | Rule |
|---|---|---|---|
| `query` | string | yes | 1–1000 characters after trim |
| `exclude_project` | string | no | project slug; default = project of the server's working folder (R11) |
| `limit` | integer | no | 1–20, default 7 (total cards) |

Text:

```text
Similar work in other projects for "login" (excluded: stargazer):
scribe:
#88 task · scribe · 2026-09-14 · Google sign-in with Firebase
   ...
tripbot:
#12 error_fix · tripbot · 2026-07-02 · OAuth redirect loop
   ...
```

- Empty: `No similar work in other projects for "<query>".`
- An unknown `exclude_project` is not an error: nothing matches it, so nothing is excluded.

## `get_decisions` (FR-020…FR-022)

Description: "Spec Kit plan stage: list the past decisions of a project (or one module) with the
reason and the rejected options, newest first. Do not propose a rejected option again without a new
reason."

| Argument | Type | Required | Rule |
|---|---|---|---|
| `project` | string | yes | project slug, case-insensitive |
| `module` | string | no | 1–100 characters; whole-word match (R12) |
| `limit` | integer | no | 1–50, default 7 |

Text:

```text
Decisions of stargazer (module auth), newest first:
#405 outcome · 2026-11-10 · Use Firebase Auth emulator in tests
   Reason: no network in CI
   Rejected: mock the SDK by hand (too much code)
#311 session · 2026-10-21 · Riverpod for state
```

- Unknown project → the error of `get_project_summary`.
- No items: `no recorded decisions for <project>` (with module: `… for <project>, module <module>`);
  not an error.

## `record_outcome` (FR-040…FR-047)

Description: "Spec Kit after implementation: record the outcome of a feature in the brain — summary,
decisions with reasons, rejected options, problems with fixes, tags. Call once per finished feature.
The same content twice is stored once."

| Argument | Type | Required | Rule |
|---|---|---|---|
| `project` | string | yes | project slug; an unknown slug creates the project |
| `summary` | string | yes | 1–2 000 characters |
| `decisions` | array of `{text, reason?}` or string | no | ≤ 20 items |
| `rejected` | array of `{option, reason?}` or string | no | ≤ 20 items |
| `problems` | array of `{problem, fix?}` or string | no | ≤ 20 items |
| `tags` | array of string | no | ≤ 20 items, 1–50 chars, no spaces |

Field limits: [../data-model.md](../data-model.md#input-entity-outcome-api-and-mcp-not-stored-as-one-row).

Text (new):

```text
Outcome recorded for stargazer: outcome card #402, decision cards #403, #404.
```

Text (duplicate):

```text
This outcome is already recorded for stargazer: outcome card #402, decision cards #403, #404.
```

Structured content: `{ "outcome_card_id": 402, "decision_card_ids": [403, 404], "duplicate": false }`.

Errors:

| Case | Text |
|---|---|
| daemon not running (no run.json, no API address, connection refused) | `the brain daemon does not run; start it. The outcome was not saved` |
| daemon API failed or rejects the token | `the brain daemon API is not available (<reason>); check memortex status. The outcome was not saved` |
| invalid fields (API 400) | `outcome not saved: <field>: <problem>; <field>: <problem>` |
| other API error | `outcome not saved: the brain daemon answered <code>; check memortex status` |

## Unknown tool (FR-050)

A `tools/call` with an unknown name gets a tool result with `isError: true`:
`unknown tool "<name>"; available tools: about_me, find_similar_features, get_card, get_decisions,
get_project_summary, recent, record_outcome, search, search_context`.

## Failure reports (FR-052)

After every `tools/call` that ends with `isError: true` or a JSON-RPC error, the server sends
`{tool, at, error}` to `POST /mcp/failures` (see [http-api.md](http-api.md)) in the background,
timeout 2 s. Never the arguments. When the daemon does not run or the report fails, one stderr line:
`mcp tool failed tool=<name> error=<text>`.
