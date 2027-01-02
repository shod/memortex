# PRD: agent context — skill, changes and known cards

> Status: approved · Version: 1.0 · Date: 2027-01-02 · Owner: Oleg Shmyk
> Layer: constitution → intent → [PRD](prd.md) → **this document** → specs.
> The IDs of this document start with `AC-`. After approval, the accepted requirements move to
> [`prd.md`](prd.md) and get its numbers.

## §1. Overview

An agent with the memortex server connected must do three things well: call the memory at the right
time, use the answer correctly, and not read the same text twice. The tiny spec
[`270101-mcp-server-instructions`](../specs/tiny/270101-mcp-server-instructions/spec.md) covers the
first step: a short text in the `initialize` answer. This document covers the next steps:

| Part | What | Priority |
|---|---|---|
| M | Measure how agents use the memory | First: parts B and C depend on it |
| A | A skill that the MCP server serves | Next |
| B | Answers with only the changes since a cursor | After M confirms the need |
| C | Short form of the cards that the agent already has | After M confirms the need |

The ideas of parts A, B and C come from a review of the browser [`brwsr`](https://github.com/MobilaName/brwsr): a skill inside the
MCP server, and page snapshots that return a difference since a revision. No code is copied: `brwsr`
uses the GPL-3.0 license.

## §2. Problems

1. **The rules are short.** The instructions have a limit of 2000 bytes. They cannot explain which
   tool fits each Spec Kit stage, or the difference between `record_note` and `record_outcome`.
2. **A long session does not see new decisions.** Several agents work in parallel. A decision that
   another session saved, or a new `supersedes` link, is not visible until the agent reads the full
   list again.
3. **Repeated cards cost tokens.** Each search returns the full short card, also when the agent
   got it from the previous query.
4. **There is no data about 1–3.** The table `card_usage` counts returns and opens for each card. It
   does not hold the tool, the session or the order of calls.

What we know about problem 3: in one manual check, three queries returned 34 cards and 5 of them
were repeats (15%). The size test of feature 006 measured 1409 tokens for 8 cards of the maximum
size, about 176 tokens for each card. So these 5 repeats cost less than 900 tokens. One check is not
enough to decide.

## §3. Goals and success criteria

Traceability: intent G-1 (the agent knows the context at once), SC-1, SC-8, SC-9; PRD US-1, FR-50,
FR-53, FR-94, FR-95, FR-97, NFR-01, NFR-05, NFR-09.

The target values are proposals. Confirm them after the baseline of part M.

- **AC-SC-1**: The share of sessions with at least one read call to memortex grows by 20 percentage
  points or more after the instructions and the skill, against the baseline.
- **AC-SC-2**: In a test with two parallel sessions, the first session gets a decision of the second
  session, and a decision that it replaced, with one call and without the full list.
- **AC-SC-3**: On a project with 50 decisions and 3 changes, an answer with a cursor has 30% or less
  of the size of the full answer.
- **AC-SC-4**: Calls without the new parameters give the same cards in the same order as before.
- **AC-SC-5**: With a profile with the ceiling `team`, no answer shows that a personal card exists,
  was changed or was deleted.

## §4. User stories

- **AC-US-1**: As a user of a client that supports MCP skills, I get the full memory rules with the
  server, and I copy no file.
- **AC-US-2**: As a user with several agents in parallel, I want a long session to learn what the
  other sessions decided, before it continues with an old decision.
- **AC-US-3**: As a user, I continue a session after a pause, and the agent asks only for what
  changed.
- **AC-US-4**: As a user, I want the agent to run several queries without paying for the same
  summary again.

## §5. Part M: measurement

The source is the local session files of Claude Code. They hold each tool call and each answer, also
for the time before the change. So the baseline is possible without a change of the database.

- **AC-FR-01**: A maintainer script reads the session files of a period and prints totals. It is not
  a command of the product. It is read-only and needs no network and no LLM.
- **AC-FR-02**: The output holds, for each period: sessions; sessions with at least one read call;
  calls by tool; the position of the first read call; repeated calls of `get_decisions` for the same
  project in one session; the share of repeated cards in search answers; empty search answers.
- **AC-FR-03**: The output holds numbers and tool names only. It holds no query, card text, project
  name or path.
- **AC-FR-04**: A subagent is counted as its own session, because it has its own context.
- **AC-FR-05**: The report compares 14 days before and 14 days after the release of the
  instructions. It names the limits: Claude Desktop and Codex are not in the data, and a change of
  the model or of `CLAUDE.md` can also change the result.

Decision rules after the report:

| Result | Decision |
|---|---|
| 10% or more of the sessions read decisions of one project two times or more | Start part B |
| 25% or more of the cards in search answers are repeats | Start part C |
| Below the limit | Do not build the part; record the decision with the numbers |

Part B can also start without the first result, when a real case shows that a parallel session used
a replaced decision. This is a quality problem, not a token problem.

## §6. Part A: a skill from the MCP server

### Requirements of part A

- **AC-FR-10**: The server serves one skill with the URI `skill://use-memory/SKILL.md`. The file is
  embedded in the program (`go:embed`). It has the frontmatter fields `name` (`use-memory`) and
  `description`.
- **AC-FR-11**: The server follows the MCP Skills extension
  ([SEP-2640](https://modelcontextprotocol.io/seps/2640-skills-extension)): it declares the extension
  `io.modelcontextprotocol/skills` and the `resources` capability, and answers `skills/list`,
  `skills/get` and `resources/read`. It does not declare `directoryRead`.
- **AC-FR-12**: The skill entry has the same frontmatter as the file, and for the file the `uri`, the
  SHA-256 `digest` and the `size` in bytes. The server computes them from the embedded bytes. An
  unknown URI gives the error `-32602`.
- **AC-FR-13**: The skill covers:
  - which tool to call at each Spec Kit stage (specify, plan, after implementation);
  - how to write a query, and when to stop;
  - what to do with `Superseded by`, `Conflicts with` and a stale card;
  - when to use `record_note`, `record_outcome` and `rate_card`;
  - what to do when the daemon does not run.
- **AC-FR-14**: The file has 6000 bytes or less. It has no script and asks for no tool permission.
- **AC-FR-15**: The skill names only core tools. It is a fixed text, the same for each client profile
  and for the team-only mode. It holds no user data. The server does not open the store to serve it.
- **AC-FR-16**: The instructions stay complete without the skill. A client without the extension
  works as before. The instructions can name the skill in one line, inside the 2000 byte limit.
- **AC-FR-17**: The docs say how to call the skill, which clients support it, and that the client can
  ask for approval. The block for `CLAUDE.md` stays as an option.

### Facts for the plan of part A

- Go SDK v1.8.0 has no helper for skills. It has `ServerCapabilities.AddExtension`, `AddResource` and
  `AddReceivingCustomMethod`, so `skills/list` and `skills/get` need no change of the SDK.
- Claude Code names a server skill `<server>:<skill>`, here `memortex:use-memory`. Its
  [docs](https://code.claude.com/docs/en/mcp) ask for version 2.1.331 or later.
- The failure and usage middleware of the server must ignore the new methods.

### Acceptance of part A

1. A test client gets the entry from `skills/list` and `skills/get`, reads the file, and the digest
   and the size match.
2. An end-to-end test does the same through the built `memortex mcp` command without a database.
3. A test fails when the skill names a tool that the server does not have.
4. Manual check in Claude Code: `/memortex:use-memory` loads the skill.

## §7. Part B: only the changes

### Behavior

The agent sends back the cursor of an earlier answer. The server returns only what changed:

```text
get_decisions(project: "acme", since: "<cursor>")

Changes in acme since 2027-01-01 10:20 UTC: 2 added, 1 superseded, 1 removed.
Added:
#120 decision · acme · 2027-01-01 · Use one queue for all exports
   <summary, reason, rejected options>
...
Superseded:
#98 by #120
Removed:
#77
Cursor: <new cursor>
```

**The cursor lives in the context of the agent.** The server does not remember what it showed. After
a compaction, or in a subagent, the earlier answer and its cursor are both absent, so the agent makes
a normal call and gets the full list. A memory on the server side would be wrong in these cases.

**A new session needs the full list.** It has no earlier decisions in its context, so changes alone
are not enough. The `SessionStart` hook for `startup` does not change. Part B helps inside a long
session and after a resume.

### Requirements of part B

- **AC-FR-20**: `get_decisions` and `recent` return a `cursor` in each answer, in the text and in the
  structured result. The cursor is an opaque string.
- **AC-FR-21**: Both tools take the optional parameter `since` with a cursor. The answer has the
  groups `added`, `changed`, `superseded`, `conflicts` and `removed`, and a new cursor. An answer
  without changes is one line with the cursor.
- **AC-FR-22**: `added` and `changed` hold the card in the usual form of the tool. `superseded` and
  `conflicts` hold the two card numbers. `removed` holds the card number only. Empty groups are left
  out.
- **AC-FR-23**: The daemon keeps a change journal. One entry holds the order number, the time, the
  kind of the change, the `uid` and the ID of the card, the second card of a link, the project, the
  scope before and after, and whether the card held a decision. The journal holds no card text.
- **AC-FR-24**: The entry is written in the same transaction as the change. It covers each path that
  adds, changes or deletes a card, adds or removes a `supersedes` or `conflicts` link, or changes the
  scope or the project of a card.
- **AC-FR-25**: Only a change that the agent can see counts: title, summary, type, atoms, project,
  scope and the two link kinds. Work on identities, ranking, feedback marks and `related` links gives
  no entry.
- **AC-FR-26**: Several changes of one card give one result, the final state. A card that was added
  and removed after the cursor does not appear. A card that was made again keeps its `uid` and gets a
  new ID: the answer shows it as `changed` with the old and the new ID.
- **AC-FR-27**: The scope rule applies to changes too. `removed` names a card only when the effective
  scope of the call covered its scope before the change. A card that moved from `team` to `personal`
  is `removed` for a client with the ceiling `team`. The cursor gives no access right. On a team-only
  instance without a valid allowlist, the answer holds no change.
- **AC-FR-28**: When the cursor is not usable (unknown text, another database, older than the
  journal), the tool returns the full answer with `delta_fallback` and a fixed reason. This is not an
  error.
- **AC-FR-29**: The journal keeps 90 days. The daemon deletes older entries.
- **AC-FR-30**: When the changes do not fit in the limit of the call, the answer holds the oldest
  ones, `has_more`, and a cursor after the last one. No change is lost.
- **AC-FR-31**: In `recent`, `since` replaces `days`. Both together give an argument error. In
  `get_decisions`, `since` works together with `module`.
- **AC-FR-32**: The instructions or the skill tell the agent when to use `since`: before a new phase
  of a long task and after a resume, if the cursor is still in the context.

### Facts for the plan of part B

- A new link does not change `cards.updated_at`, and `card_links` has no time. A filter by
  `updated_at` would miss a replaced decision, which is the most important change.
- Do not change `updated_at` when a link appears. The extension API reads cards in the order
  (`updated_at`, `id`), so a module would process these cards again.
- Cards and links are written in many places of `internal/store` (`cards.go`, `cardresult.go`,
  `docs.go`, `syncimport.go`, `scope.go`, `profile.go`, `derived.go`, `contradiction.go`, `graph.go`
  and others). Compare SQL triggers with explicit calls in the research. Triggers cover new write
  paths too, but they must handle the identity move in `storeCardsTx`.
- The journal needs a new core migration. Use the next free number, and not a reserved one
  (`AGENTS.md`, "Database migrations").
- The MCP server opens the database read-only. Only the daemon writes the journal (NFR-05).

### Acceptance of part B

1. End-to-end: session 1 reads the decisions. Session 2 records a decision that replaces an old one.
   Session 1 calls with `since` and gets one `added` and one `superseded`.
2. A test for each write path from AC-FR-24. It fails when the path writes no entry.
3. The scope tests cover AC-FR-27, with a personal card that is added, changed and deleted.
4. Old, foreign and broken cursors give the full answer with a reason.
5. An upgrade of a database with cards works: the first call with a cursor gives no false changes.
6. The answer time stays inside NFR-01 on 10,000 cards.

## §8. Part C: known cards

- **AC-FR-40**: `search`, `search_context` and `find_similar_features` take the optional parameter
  `known_ids`: up to 50 card IDs that the agent already has in its context.
- **AC-FR-41**: A known card keeps its place in the result. It is returned as one header line with
  `known: true`, without the summary and the file line.
- **AC-FR-42**: The marks `Superseded by`, `Conflicts with`, stale and "Marked wrong" are always
  shown, also for a known card.
- **AC-FR-43**: `known_ids` does not change the search, the order or the count of the cards. An ID
  that does not exist or that the client must not see is ignored without a message.
- **AC-FR-44**: A known card does not count as a new return in `card_usage`.
- **AC-FR-45**: The server does not fill `known_ids` itself and keeps no list of shown cards.

A card that was made again gets a new ID, so the agent gets its new text in full. The plan must check
if another path can change the text under the same ID. If it can, the header line shows the change.

Acceptance: a test with two queries and a shared card shows the short form, the same order and the
marks. A test with a hidden ID shows that the answer is the same as without it.

## §9. Common requirements

- **AC-NFR-01**: The new parameters are optional. Without them, the cards, their order and the scope
  rules do not change. The only addition is the `cursor` of AC-FR-20.
- **AC-NFR-02**: The descriptions of the new parameters are short. Each client pays for them in each
  session, also when it does not use them. The spec states the added size in bytes.
- **AC-NFR-03**: No new text from a card, a query or a path gets into the logs or the failure reports.
- **AC-NFR-04**: The parts add no LLM call and no network request.
- **AC-NFR-05**: Each part can be released alone.

## §10. Split into features

| Order | Feature | Form | Depends on |
|---|---|---|---|
| 1 | Measurement script and baseline (part M) | Tiny spec | The release date of the instructions |
| 2 | Skill from the MCP server (part A) | Tiny spec | The tiny spec of the instructions |
| 3 | Change journal and `since` (part B) | Full Spec Kit feature | The report of part M, or a real case of problem 2 |
| 4 | `known_ids` in the search tools (part C) | Tiny spec | The report of part M |

The feature numbers come from [`prd.md`](prd.md) §5 when a feature starts.

Input for `/speckit-specify` of part B: "Answers with only the changes for memortex. The MCP tools
`get_decisions` and `recent` return an opaque cursor and take it back in `since`; the answer then
holds only added, changed, superseded, conflicting and removed cards. The daemon writes a change
journal without card text in the same transaction as each change of a card, its links or its scope.
The cursor lives in the context of the agent; the server keeps no list of shown cards. Scope rules
apply to changes and to removed cards. An unusable cursor gives the full answer. Covers
docs/agent-context-prd.md AC-FR-20 to AC-FR-32, AC-SC-2, AC-SC-3, AC-SC-5; intent G-1."

## §11. Out of scope

- The `memortex init` command and a `Stop` or `SessionEnd` hook.
- A cursor stored for the user between sessions, and a change of the `SessionStart` hook.
- Skills with scripts, skills from a settings bundle and skills of modules.
- A push message from the server to the agent when a decision changes.
- Semantic search and duplicate cards in one answer (see [`add-search-prd.md`](add-search-prd.md)
  for search).
- The change journal in the panel, the TUI or the local API.

## §12. Risks

| Risk | Answer |
|---|---|
| The agent ignores `since` and `known_ids` | Measure after the release. Remove a parameter that agents do not use |
| The journal misses a write path, and the agent trusts an old decision | One test for each path (acceptance 2 of part B) |
| `removed` shows that a hidden card existed | AC-FR-27 and scope tests |
| The skill repeats the instructions and uses more tokens | The client loads the skill on demand; the size limit of AC-FR-14 |
| Support for MCP skills differs between clients | AC-FR-16: the instructions are enough alone |
| The comparison before and after has other causes | AC-FR-05 names them; the report is a guide, not a proof |

## §13. Open questions

Decided on 2027-01-02: the limits of §5 stay at 10% and 25%, and the skill name is `use-memory`.

1. Are the targets of §3 right for this project? Confirm them after the baseline of part M.
2. Is 90 days enough for the journal?
3. Must `get_project_summary` also take `since`? The proposal is no, until somebody needs it.

## Changelog

- 2027-01-02 1.0 — approved; the limits of §5 and the skill name are decided
- 2027-01-01 0.1 — first draft
