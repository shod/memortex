# Use cases

These are real ways to use memortex in daily work with AI agents. Each case names the MCP tool
that the agent calls. The agent calls the tools itself; you ask in plain words.

To make the agent search the memory without a reminder, add the rule from
[`agent-install.md`](agent-install.md#8-tell-the-agent-when-to-use-the-memory) to its
instruction file.

## 1. A problem that you already solved in another project

**Situation:** you have several projects on the same stack, for example Go. The agent is stuck on
a problem in one project. You solved the same problem in another project a month ago, but the
agent in this session does not know that.

**What the agent does:** it calls `find_similar_features` with a short description of the
problem. The tool searches your other projects and groups the cards by project. The agent can
also call `search` with the name of the technology in the query.

**Result:** the agent finds the fix from the other project and applies it here. It does not solve
the problem a second time.

Note: there is no filter by technology. The agent finds the cards by the words of the query, so
the name of the technology in the query helps.

## 2. The same mistake again and again

**Situation:** agents make the same mistakes in each new session: a lint rule that fails the
commit, a test that needs a special setting, a command that does not work on your system. Each
time the agent finds the mistake, spends tokens on it and fixes it. The next session starts from
zero.

**What the agent does:** memortex makes `error_fix` cards from the finished sessions. In a new
session the agent calls `search` with the error text and `type: error_fix`, and gets the fix.
For a rule that must always hold, record it one time: `memortex note --decision "<text>"` or the
tool `record_note`.

**Result:** the agent fixes a known mistake at once. You save time and tokens.

## 3. "Why does it work this way?"

**Situation:** a new agent, or a colleague's agent, sees code that looks strange and wants to
change it. The reason is in a talk from three months ago.

**What the agent does:** it calls `get_decisions` for the project. Each decision has the reason
and the options that you rejected.

**Result:** the agent does not propose a rejected option again without a new reason. You do not
explain the same decision twice.

## 4. A new session that knows your context

**Situation:** you start a session in a new tool, a new account or a new project. Usually you
explain who you are, what you work on and how you like to work.

**What the agent does:** it calls `about_me` for your profile and your active projects, and
`get_project_summary` for the current project: technologies, agreements and the latest work.

**Result:** the first answer already fits your projects and your rules.

## 5. "What did I do last week?"

**Situation:** you write a status report, come back after a break, or switch between ten
projects.

**What the agent does:** it calls `recent` for all projects or for one project.

**Result:** a short list of the finished work with dates, without a search in old sessions.

## 6. History that does not disappear

**Situation:** Claude Code deletes session files after 30 days. An account can be closed. You can
change the agent or the model.

**What memortex does:** it keeps the cards in one local database file. On the first start it also
reads the old sessions that are still on disk. `memortex export` writes the cards to an Obsidian
folder as Markdown.

**Result:** your work history belongs to you and stays searchable.

## 7. Project documents for the agents of a team

**Situation:** a team keeps decisions, error reports and checked results in Markdown files. Each
agent session reads only the files that someone points it to.

**What memortex does:** with the profile
[`docs-only.toml`](https://github.com/shod/memortex/blob/main/examples/config/docs-only.toml) it
reads only these folders and no agent sessions. Each team member runs a local instance.

**Result:** an agent asks "why did the shelf disappear and how did we fix it?" and gets the card
with the answer and a link to the source file.

## 8. You already have your own memory

**Situation:** your team already has a memory for agents: a database, a search and an MCP server.
It gets a new record only when an agent or a person saves one. You want it to fill itself from
finished sessions, but you do not want to replace it.

**What memortex does:** it works as the collector only. It reads the sessions, masks the secrets,
makes the cards and gives them to your system. You keep your own search and your own MCP server.
There are three ways to read the cards:

| Way | How | Use it when |
|---|---|---|
| Markdown files | `memortex export --dir <folder>` writes one file per card with YAML frontmatter (id, type, project, date, keywords, source). The next run updates only the changed files. | Your system reads files. |
| Local HTTP API | `GET /cards` gives pages of cards with filters by project, type and dates. `GET /search` gives ranked results. Each request needs the token from the file `api.token` in the config folder. See [`openapi.yaml`](openapi.yaml). | Your system pulls data on a schedule. |
| MCP server | Connect `memortex mcp` next to your own MCP server. | The agent can use two memories. |

**Result:** your memory gets the outcomes, decisions and error fixes of each finished session
without an action from the agent. The hard part of an automatic memory (incremental reading,
masking, a queue and cost limits) is already done.

Note: memortex still needs an LLM provider to make the cards. See
[What leaves your machine](https://github.com/shod/memortex#what-leaves-your-machine).
