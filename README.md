# memortex

![memortex: a second brain for AI agents](https://raw.githubusercontent.com/shod/memortex/main/assets/brand/github-banner.png)

Local memory for AI coding agents that builds itself.

> **AI agent?** Read the [install guide for AI agents](https://github.com/shod/memortex/blob/main/docs/agent-install.md)
> first. It has the facts for a review, the questions to ask your user and ready config files.

A background daemon reads your Claude Code and Codex sessions, turns them into short search cards
with a cheap LLM, and serves them to any agent over MCP. You do not write notes, and the
agent does not have to remember to save anything. Secrets are masked before they reach
the database or the LLM.

## Why

Each new agent session starts from zero. The agent does not know your projects, your past
decisions or the bugs you already fixed. Claude Code also deletes old session files after
30 days, so this history is lost.

memortex keeps that history and makes it searchable:

- **It works on its own.** After you install it, the daemon collects finished sessions in the
  background. Nobody has to call a "save" tool.
- **It keeps your old history.** On the first start it reads the sessions that are already on
  disk.
- **Search is fast and local.** SQLite FTS5 with BM25, card importance and freshness. No
  embeddings, no network and no LLM call at search time.
- **Secrets stay out.** Tokens, keys and passwords are replaced with `[REDACTED:<type>]`
  before the text goes to the database, the LLM, a log or an export.
- **Costs are under control.** Daily limits on cards and on money. Each card records its model,
  tokens and cost.

## What you can do with it

- **Reuse a fix from another project.** The agent is stuck in one Go project. It finds the fix
  that you made a month ago in another Go project.
- **Stop repeated mistakes.** Agents step on the same problems in each new session and spend
  tokens on them. With memortex the agent finds the known fix at once.
- **Keep decisions.** The agent sees why you decided something and which options you rejected. It
  does not propose them again.
- **Start with context.** A new session, a new tool or a new account knows your projects from the
  first message.

All cases with the tools that the agent calls: [`docs/use-cases.md`](https://github.com/shod/memortex/blob/main/docs/use-cases.md).

## What it reads and what leaves your machine

Read this section first if you review memortex for a team or for an AI agent.

### What it reads

| Source | Folder | Default |
|---|---|---|
| Claude Code sessions | `~/.claude/projects` | On |
| Codex sessions | `~/.codex/sessions` | On |
| Markdown folders | Only the folders that you name in `config.toml` | Off |

memortex reads nothing else. It does not read chats from claude.ai, ChatGPT, a browser or a
messenger.

The daemon links each card to its project. Search can filter by project, so an agent can ask
about one project only.

### What leaves your machine

| Data | Goes to | When |
|---|---|---|
| Masked text segments of sessions and Markdown files | The LLM provider that you select | When the daemon makes a card |
| Finished cards | A sync folder that you configure | Only when you set `[sync] dir`. Off by default |

Search makes no network request and no LLM call.

- Secret masking runs before the text reaches the LLM. The LLM never gets the original text.
- There is no local LLM provider yet. Cards always need a remote model.

You select one of three providers with the setting `llm.provider`. The default is `claude-cli`.
To use another provider from the first card call, set the [config key](#llm-for-cards) before the
first start.

| Provider | What it needs | Where the masked text goes |
|---|---|---|
| `claude-cli` | The `claude` command, signed in with your Claude login | Anthropic |
| `anthropic-api` | An Anthropic API key in the `ANTHROPIC_API_KEY` variable | Anthropic |
| `codex-cli` | The `codex` command, signed in with your Codex (ChatGPT) login | OpenAI, through Codex |

The collectors decide what memortex reads. The provider decides where the masked text goes.
The provider also gets the text of cards when memortex checks if two cards contradict each other.

- With `claude-cli` or `anthropic-api`, the text of your Claude Code sessions goes to Anthropic,
  which already had it if you use Claude Code with Anthropic. The text of your Codex sessions also
  goes to Anthropic, which did not have it before.
- With `codex-cli`, memortex sends nothing to Anthropic. The text of your Codex sessions goes to
  OpenAI, which already had it if you use Codex with your ChatGPT login. The text of your Claude
  Code sessions goes to OpenAI, which did not have it before.
- Markdown files go to the provider that you select.
- If this is a problem for one agent, turn its collector off before the daemon makes cards.

### Start small: documents only

You do not have to give memortex your session history. You can start with project documents only.

1. Open `config.toml`.
2. Turn the session collectors off:

   ```toml
   [collectors]
   claude_code = false
   codex = false
   ```

3. Add the folder with your documents:

   ```toml
   [[markdown.sources]]
   path = "C:\\Work\\project-docs"
   exclude = ["drafts/**"]
   ```

4. Start the daemon again.

Now the daemon makes cards only from these documents. Agents search them over MCP. A file that
does not change spends no LLM call. You can turn a session collector on later.

Ready config files for this and other setups are in
[`examples/config/`](https://github.com/shod/memortex/tree/main/examples/config).

## How it works

```text
Claude Code (~/.claude/projects) and Codex (~/.codex/sessions) session files
        │  collector: incremental read, split into dialogs and runs
        ▼
   secret masking ──► queue ──► cheap LLM (claude -p, codex exec, API) ──► cards
                                                                            │
                                SQLite + FTS5 (one local file) ◄────────────┘
                                         │
        ┌──────────────┬─────────────────┼──────────────┬──────────────┐
        ▼              ▼                 ▼              ▼              ▼
   MCP server     local HTTP API      terminal UI    web panel     Obsidian export
   (any agent)    (+ SSE events)      (memortex-tui)    (memortex-panel) (Markdown vault)
```

A card has a title, a summary, keywords, likely questions, facts, entities and a link to
the source session. The daemon links related cards and marks cards that contradict each other.

## How it compares

| | memortex | Agent-written memory (for example Engram) |
|---|---|---|
| Who writes the memory | The daemon, after each session | The agent, during the session |
| Old sessions | Imported on the first start | Not imported |
| Agent effort | None: the agent only searches | The agent must follow a save protocol |
| Extra LLM calls | Yes, a cheap model, with daily limits | No |
| Sources today | Claude Code, Codex, Markdown folders | Any agent that saves memory |

Choose an agent-written memory if you want no extra LLM cost and you work in many different
agents. Choose memortex if you want memory that fills itself from the work you already do.

## Install

Release builds: Windows amd64, Linux amd64 and macOS arm64 (preview, no tray app yet).
The package commands work after the first release. All ways, upgrade and uninstall:
[`docs/installation.md`](https://github.com/shod/memortex/blob/main/docs/installation.md).

| System | Command |
|---|---|
| Windows (Scoop) | `scoop bucket add shod https://github.com/shod/scoop-bucket` then `scoop install shod/memortex` |
| Windows (script) | `irm https://raw.githubusercontent.com/shod/memortex/main/scripts/install.ps1 \| iex` |
| macOS (Homebrew) | `brew install --cask shod/tap/memortex` |
| macOS, Linux (script) | `curl -fsSL https://raw.githubusercontent.com/shod/memortex/main/scripts/install.sh \| sh` |

## Quick start

1. Check the install: `memortex version`.
2. Start the daemon: `memortex run`. On Windows, `memortex install-autostart` starts it
   at each logon.
3. Connect the MCP server to Claude Code:

   ```text
   claude mcp add --scope user memortex -- "<full path to memortex>" mcp
   ```

4. Start a new agent session and ask: "What did I decide about X last week?"

Other agents and details: [`docs/mcp-setup.md`](https://github.com/shod/memortex/blob/main/docs/mcp-setup.md).

### LLM for cards

There are three providers:

- `claude-cli` (default) runs `claude -p` with the `haiku` model, so a Claude subscription is
  enough.
- `anthropic-api` calls the Anthropic API. It needs an API key.
- `codex-cli` runs `codex exec` with your own Codex login. It is tested with
  `codex-cli 0.180.0-alpha.5.1`.

Change the provider, the model and the daily limits in the panel settings or with
`PATCH /settings` on the local API. A change applies from the next card call. You do not restart
the daemon.

The daily card limit and the daily money limit work with every provider.

#### The config key for the provider

You can also set the provider in `config.toml`:

```toml
[llm]
provider = "codex-cli"
```

- The key is optional. It accepts `claude-cli`, `anthropic-api` and `codex-cli`. A wrong value
  stops the start with an error.
- Without the key nothing changes: a new database uses `claude-cli`.
- The daemon applies the key at the start, before it reads a source or makes a card. It applies
  each new value of the key one time. It also applies the key when the stored provider is missing
  or not allowed.
- If you set the key before the first start, the first card call already goes to this provider.
- A later change through the panel or `PATCH /settings` stays in force after a restart. It stays
  until someone changes the key in the config file to another value, or removes the key.
- If you remove the key, start the daemon and add the key again, the daemon applies it again.
- The first time that the key appears on an existing install, it replaces an earlier choice from
  the panel.
- After you change the key, run `memortex status` and check the `provider:` line.
- The key selects only the provider. The model and the limits stay in the settings.

#### Test the provider

`memortex doctor --llm` makes one small call. It tests the provider that the next daemon start will
use, also before the first start. Without a database, this is the provider from the config key, then
the default.

If the database file exists but cannot be opened or read, the check fails and tests no provider.
The message is `cannot read the settings database; the llm check did not run`.

A database of another schema version gives the message
`the database has another schema version; the llm check did not run`. This happens after an update,
before the new daemon started. Start the daemon one time, then run the check again.

#### The `codex-cli` provider

Sign in before you select it: run `codex login`. To use it from the first card call, set
`provider = "codex-cli"` in the [config file](#the-config-key-for-the-provider) before the first
start.

**Model.** The setting `llm.model` is `haiku` by default. For `codex-cli`, these values mean the
default model of Codex: `haiku`, `sonnet`, `opus` and names that start with
`claude`. memortex records this model as `codex-default`. It passes another valid name to Codex
with `-m`.

**Cost.** Codex reports tokens, not money. memortex records the tokens and an estimate of the
cost. The estimate uses `llm.price_in_usd_per_mtok` and `llm.price_out_usd_per_mtok`. Their
defaults (0.10 and 0.50 USD per million tokens) are set for the Haiku model, not for Codex models.
So the money in `memortex status` is an estimate, and you can change the prices. With a ChatGPT
subscription, a call uses the limits of your plan.

**Errors.** In these cases, the text segments wait in the queue. memortex does not mark them as
failed.

- No `codex` command: the status is `not_ready — codex command not found`.
- Not signed in: the status is `not_ready — sign in to Codex: run codex login`.
- Usage limit: the queue pauses for this provider. If you select another provider, the queue
  continues at once.

**Limits of the call.** memortex runs Codex with these restrictions:

- A read-only sandbox, no web search and no subagents.
- Codex saves no session (`--ephemeral`) and reads no memories.
- Your Codex `config.toml` and execution policy (`.rules`) files are not loaded.
- Codex still loads your global `AGENTS.md` file (`~/.codex/AGENTS.md`), if the file exists. The
  tested Codex version has no option to turn this off.
  - The install guide for agents adds a memortex block to this file.
  - The text of the file goes to OpenAI with each card call, without secret masking. It uses
    tokens of your plan.
  - Instructions in the file can change the cards.
  - memortex adds a guard text that tells the model to ignore such files. In our check with the
    tested version, the model still followed the file in 1 of 2 calls. So do not rely on the text.
  - If your `AGENTS.md` has instructions that must not change the cards, use another provider.
  - `memortex doctor` warns when `AGENTS.md` or `AGENTS.override.md` in the Codex home folder is
    not empty.
- A reduced environment. memortex removes the variables of Claude and memortex and the variables
  that look like secrets of other tools. Proxy variables stay, also with a password in the address.
  `OPENAI_*` and `CODEX_*` variables stay, unless the value is a URL with a password.

> **Warning:** a read-only sandbox does not stop the model from reading local files. Secret
> masking of the input and these options are layers of protection, not a guarantee. Text that the
> model reads from a local file goes to OpenAI.

**Platforms.** The provider made real card calls through `codex.exe` on Windows (one daemon run,
2026-12-29). The provider also supports the npm script `codex.cmd`; this path is checked with a
test script only. A real call is not yet verified on macOS or Linux.

## MCP tools

| Tool | What it does |
|---|---|
| `search` | Finds cards by a natural-language query, with filters by project, type and period |
| `search_context` | The same ranked search, for the specify stage of a new feature |
| `get_card` | Returns one full card with its facts and a link to the source |
| `recent` | Returns the latest cards of all projects or of one project |
| `about_me` | Returns the user profile and the active projects of the last 30 days |
| `get_project_summary` | Returns one project in depth: path, active period, technologies, decisions, latest work |
| `get_decisions` | Returns the decisions of a project, newest first |
| `find_similar_features` | Finds similar features or fixes in other projects |
| `record_outcome` | Saves the result of a finished task through the daemon |
| `record_note` | Saves a short decision or note through the daemon |
| `rate_card` | Marks a card as useful or wrong; search uses this mark |

## Command line

`memortex [--config <path>] [--data-dir <path>] [--log-level <level>] <command>`

| Command | What it does |
|---|---|
| `run` | Runs the daemon until it is stopped (one instance per data folder) |
| `status [--json]` | Shows whether the daemon runs, the queue, costs and card quality |
| `stop` | Stops the running daemon and waits until it stops (exit code 5 when no daemon runs) |
| `doctor [--json] [--llm]` | Checks why the agent does not see the memory and gives a fix for each problem ([troubleshooting](docs/setup.md#12-troubleshooting-with-memortex-doctor)) |
| `search <query>` | Searches the cards |
| `recent`, `decisions`, `card <id>` | Prints the latest cards, the decisions of a project, one card |
| `note`, `rate`, `reject-link` | Saves a note, rates a card, removes a contradiction link |
| `mcp` | Serves MCP on stdin and stdout |
| `export` | Exports the cards to an Obsidian folder |
| `exchange` | Runs the card exchange with your other machines now |
| `backfill-projects` | Links old sessions and cards to projects (stop the daemon first) |
| `install-autostart`, `uninstall-autostart` | Turns the start at logon on or off |
| `version` | Prints the version |

More programs: `memortex-tui` (terminal UI), `memortex-panel` (web panel on `127.0.0.1`) and
`memortex-tray` (tray icon with the daemon state).

Default paths:

| What | Windows | Linux and macOS |
|---|---|---|
| Configuration | `%APPDATA%\memortex\config.toml` | `~/.config/memortex/config.toml` |
| Data (`memortex.db`, `logs/`) | `%LOCALAPPDATA%\memortex\` | `~/.local/share/memortex/` |

Environment variables: `MEMORTEX_CONFIG`, `MEMORTEX_DATA_DIR` and `MEMORTEX_LOG_LEVEL`. A flag wins over
a variable, and a variable wins over the file.

## Privacy

- The database is one local file. Two things can leave the machine: masked text for the LLM
  provider, and cards for a sync folder if you set one. See
  [What leaves your machine](#what-leaves-your-machine).
- The local API listens on `127.0.0.1` only and checks a token. CORS is closed.
- Secret masking covers common token and key formats. Tests cover each type.
- The sessions that the daemon starts to make cards are not collected again.

## Status

The project is in active development and has one main user so far. Windows 11 is the main
platform, macOS and Linux work with a few gaps (no tray on macOS, no autostart on Linux).

Collected today: Claude Code sessions, Codex sessions and Markdown folders.

Planned: more sources (git and Spec Kit, Cursor), a graph view of cards.

## Limitations

memortex does not do everything yet. Know these limits before you depend on it.

- **Sources:** only Claude Code sessions, Codex sessions and Markdown folders. Other agents and
  tools are not collected yet.
- **MCP transport:** the MCP server uses stdio only. There is no HTTP transport.
- **LLM for cards:** cards need one of three: the `claude` CLI (a Claude subscription), an
  Anthropic API key or the `codex` CLI (a Codex login). Search itself makes no LLM calls. There is
  no local LLM provider.
- **No filter by project at collection:** a session collector is on or off for all projects. You
  cannot skip the sessions of one project. Search can filter by project.
- **No graph view:** you cannot see the cards as a graph.
- **Platforms:** Windows 11 is the main platform. Linux and macOS have no autostart at login. macOS is a
  preview and has no `memortex-tray`.
- **Not code-signed:** Windows SmartScreen and macOS Gatekeeper can show a warning on the first
  start. See the
  [troubleshooting](https://github.com/shod/memortex/blob/main/docs/installation.md#troubleshooting).
- **One maintainer:** the project is before 1.0. A minor version can have breaking changes. See the
  [release policy](https://github.com/shod/memortex/blob/main/docs/release-policy.md).

## Build from source

```bash
mise install        # Go and all check tools in the pinned versions
mise run setup      # git hooks (hk) and the Spec Kit CLI
mise run check      # all checks, the same as in CI
mise run build      # bin/memortex, bin/memortex-tui, bin/memortex-panel, bin/memortex-tray
```

## Editions

This repository builds the open-source edition. It is complete and works on its own.
Enterprise modules plug in through the extension API `ext`. How to write a module:
[`docs/modules.md`](https://github.com/shod/memortex/blob/main/docs/modules.md).

## Documentation

- Use cases: [`docs/use-cases.md`](https://github.com/shod/memortex/blob/main/docs/use-cases.md)
- Install guide for AI agents: [`docs/agent-install.md`](https://github.com/shod/memortex/blob/main/docs/agent-install.md)
- Why and success criteria: [`docs/intent.md`](https://github.com/shod/memortex/blob/main/docs/intent.md)
- Requirements: [`docs/prd.md`](https://github.com/shod/memortex/blob/main/docs/prd.md)
- Architecture: [`docs/design/architecture.md`](https://github.com/shod/memortex/blob/main/docs/design/architecture.md)
- Install, upgrade, uninstall: [`docs/installation.md`](https://github.com/shod/memortex/blob/main/docs/installation.md)
- MCP setup: [`docs/mcp-setup.md`](https://github.com/shod/memortex/blob/main/docs/mcp-setup.md)
- Developer setup: [`docs/setup.md`](https://github.com/shod/memortex/blob/main/docs/setup.md)
- Releases: [`docs/releasing.md`](https://github.com/shod/memortex/blob/main/docs/releasing.md)
- Release policy (versions, upgrade, rollback): [`docs/release-policy.md`](https://github.com/shod/memortex/blob/main/docs/release-policy.md)
- Changes: [`CHANGELOG.md`](https://github.com/shod/memortex/blob/main/CHANGELOG.md)
- Contributing: [`CONTRIBUTING.md`](https://github.com/shod/memortex/blob/main/CONTRIBUTING.md)
- Security: [`SECURITY.md`](https://github.com/shod/memortex/blob/main/SECURITY.md)
- Code of Conduct: [`CODE_OF_CONDUCT.md`](https://github.com/shod/memortex/blob/main/CODE_OF_CONDUCT.md)

## License

[MIT](https://github.com/shod/memortex/blob/main/LICENSE)
