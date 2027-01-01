# Install guide for AI agents

This guide is for an AI agent that a user asked to review or install memortex. A person can
use it too. It gives the facts for a review, the questions to ask the user, and a ready config
file for each answer.

The user decides which data memortex reads. Do not choose a profile for the user.

## Facts for a review

| Question | Answer |
|---|---|
| What does it read? | Claude Code sessions in `~/.claude/projects`, Codex sessions in `~/.codex/sessions`, and the Markdown folders that the config names. Nothing else. |
| Can a source be turned off? | Yes. Each session collector has a switch in `[collectors]`. |
| Can one project be skipped? | No. A session collector reads the sessions of all projects in its folder. |
| What leaves the machine? | Masked text segments go to the LLM provider to make cards. The provider also gets the text of cards when memortex checks them for contradictions. Cards go to a sync folder only if `[sync] dir` is set. |
| Which LLM provider? | One of three; there is no local provider. `claude-cli` (default) needs the `claude` command with the user's Claude login; the masked text goes to Anthropic. `anthropic-api` needs an Anthropic API key in `ANTHROPIC_API_KEY`; the text goes to Anthropic. `codex-cli` needs the `codex` command with the user's Codex (ChatGPT) login; the text goes to OpenAI through Codex. |
| What can the Codex call do? | With `codex-cli`: a read-only sandbox, no web search, no subagents, no saved session and a reduced environment. A read-only sandbox does not stop the model from reading local files. Text that the model reads from a local file goes to OpenAI. Codex still loads the user's global `AGENTS.md` (`~/.codex/AGENTS.md`) if the file exists. Its text goes to OpenAI with each card call, without masking, and uses tokens. Its instructions can change the cards. A guard text tells the model to ignore the file. It is not reliable: the model still followed the file in 1 of 2 calls in our check. |
| Are secrets masked? | Yes, before the text reaches the database, the LLM, a log or an export. |
| What does it cost? | The default daily limits are 300 cards and $1.00. With `codex-cli`, the money is an estimate, and a call uses the limits of the user's plan. Search makes no LLM call. |
| Which network ports? | The local API and the panel listen on `127.0.0.1` only. |
| How mature is it? | Before 1.0, one maintainer. macOS is a preview. The binaries are not code-signed. |

More detail: [What it reads and what leaves your machine](https://github.com/shod/memortex#what-it-reads-and-what-leaves-your-machine),
[Limitations](https://github.com/shod/memortex#limitations) and
[`SECURITY.md`](https://github.com/shod/memortex/blob/main/SECURITY.md).

## 1. Ask the user

Ask these questions before you install anything.

1. Do the Claude Code sessions on this machine have private talks that must stay out of the
   memory?
2. Do the Codex sessions on this machine have private talks that must stay out of the memory?
3. Is there a folder of project documents (Markdown files) to add?
4. Which login do you have for the cards: Claude, Codex (ChatGPT) or an Anthropic API key? Which
   one must memortex use?

The answer to question 4 selects the provider. It also selects the company that gets the text:

| Login | Provider | Where the masked text goes |
|---|---|---|
| Claude | `claude-cli` (default) | Anthropic |
| Anthropic API key | `anthropic-api` | Anthropic |
| Codex (ChatGPT) | `codex-cli` | OpenAI, through Codex |

Tell the user these facts before they answer:

- The collectors decide what memortex reads. The provider decides where the masked text goes.
- With `claude-cli` or `anthropic-api`, the text of Codex sessions goes to Anthropic, unless the
  Codex collector is off.
- With `codex-cli`, memortex sends nothing to Anthropic. The text of Claude Code sessions goes to
  OpenAI, unless the Claude Code collector is off.
- Markdown files go to the selected provider.

## 2. Choose a profile

| Answers | Profile |
|---|---|
| Private talks in both agents, or the user wants to start small | [`docs-only.toml`](https://github.com/shod/memortex/blob/main/examples/config/docs-only.toml) |
| Claude Code has only work, Codex has private talks or is not used | [`claude-code-only.toml`](https://github.com/shod/memortex/blob/main/examples/config/claude-code-only.toml) |
| No private talks in either agent | [`full.toml`](https://github.com/shod/memortex/blob/main/examples/config/full.toml) |

No profile is for Codex only. If the user wants memortex to read Codex sessions and no Claude Code
sessions, use `full.toml` and set `claude_code = false` in step 4. With `codex-cli`, only this
Codex data and the documents then go to OpenAI.

Tell the user which profile you chose, what it reads and which provider gets the text. Continue
after the user agrees.

## 3. Install the programs

Use one command for the system of the user. All ways:
[`installation.md`](https://github.com/shod/memortex/blob/main/docs/installation.md).

| System | Command |
|---|---|
| Windows (Scoop) | `scoop bucket add shod https://github.com/shod/scoop-bucket` then `scoop install shod/memortex` |
| Windows (script) | `irm https://raw.githubusercontent.com/shod/memortex/main/scripts/install.ps1 \| iex` |
| macOS (Homebrew) | `brew install --cask shod/tap/memortex` |
| macOS, Linux (script) | `curl -fsSL https://raw.githubusercontent.com/shod/memortex/main/scripts/install.sh \| sh` |

Check the install with `memortex version`. Do not start the daemon yet.

## 4. Write the config file

Warning: do this step before the first start. On the first start, the daemon reads all old
sessions of each collector that is on.

1. Find the config path:

   | System | Config path |
   |---|---|
   | Windows | `%APPDATA%\memortex\config.toml` |
   | Linux and macOS | `~/.config/memortex/config.toml` |

2. If a config file is already there, stop and ask the user. Do not replace it.
3. Download the profile to the config path. Replace `<profile>` with the profile name:

   ```text
   https://raw.githubusercontent.com/shod/memortex/main/examples/config/<profile>.toml
   ```

4. If the profile has a `[[markdown.sources]]` block, set `path` to the document folder of the
   user. Use an absolute path. Remove the block if the user has no document folder.

Warning: do step 5 before the first start. Without the `[llm] provider` key, a new daemon uses
`claude-cli`. If the `claude` command is installed, the daemon can send text to Anthropic.

Warning: set only the provider that the user chose in question 4.

5. Set the provider. Add these lines at the end of the config file. Replace `codex-cli` with the
   provider from the table in question 4.

   ```toml
   [llm]
   provider = "codex-cli"
   ```

   The key is optional. It accepts `claude-cli`, `anthropic-api` and `codex-cli`. A wrong value
   stops the start with an error. The key selects only the provider. The model and the limits stay
   in the settings.
6. If the user chose `anthropic-api`, ask the user to set `ANTHROPIC_API_KEY` in the environment of
   the daemon before the start. Do not ask for the key, and do not write it into a file.

The daemon applies the key at the start, before it reads a source or makes a card. So the first card
call already goes to the selected provider.

## 5. Start the daemon

1. For `codex-cli`, if the user is not signed in to Codex, ask the user to run `codex login` in
   their own terminal. The login is interactive. Do not handle the credentials.
2. Start the daemon: `memortex run`. The command runs until it is stopped, so start it in its own
   terminal or as a background process.
3. Run `memortex status`. The `provider:` line must name the provider that the user chose. For
   `codex-cli`, the line must be the line below.

   ```text
   provider:            codex-cli / codex-default
   ```

   If the line names another provider, run `memortex stop`. Do not continue, and tell the user.
4. Read the `carder:` line. `not_ready — codex command not found` means that the daemon does not
   find the `codex` command.
5. Run `memortex doctor --llm`. It tests the provider that the next daemon start will use, also
   before the first start. It makes one small call to this provider. The call uses the limits of the
   user's plan or costs a small amount of money. If the database exists but cannot be read, the
   check fails and tests no provider. For a database of another schema version, the message is
   `the database has another schema version; the llm check did not run`. Then start the daemon one
   time and run this command again. If the output contains `sign in to Codex`, do step 1 and run
   this command again.
6. On Windows, ask the user before you turn on autostart: `memortex install-autostart`.

### Change the provider later

Use this part only to change the provider of a daemon that runs. For a new install, use the config
key in section 4.

The daemon applies the config key one time for each new value. A change through the panel or
`PATCH /settings` stays in force after a restart. It stays until someone changes the key in the
config file to another value, or removes the key.

Warning: the daemon can already have sent collected text to the earlier provider.

Warning: set only the provider that the user chose. Ask question 4 again.

1. Set the provider through the local API. The command reads the API token from the file
   `api.token` in the config folder. Do not print the token. Replace `codex-cli` in the command with
   the new provider. If the config file sets `api_port`, replace `47821`.

   macOS and Linux:

   ```sh
   curl -sS -X PATCH http://127.0.0.1:47821/settings \
     -H "Authorization: Bearer $(cat ~/.config/memortex/api.token)" \
     -d '{"llm.provider": "codex-cli"}'
   ```

   Windows PowerShell:

   ```powershell
   $token = (Get-Content "$env:APPDATA\memortex\api.token" -Raw).Trim()
   Invoke-RestMethod -Method Patch -Uri http://127.0.0.1:47821/settings `
     -Headers @{ Authorization = "Bearer $token" } `
     -ContentType 'application/json' -Body '{"llm.provider": "codex-cli"}'
   ```

   If `XDG_CONFIG_HOME` or `MEMORTEX_CONFIG` is set, use the folder of the config file that
   `memortex status` shows in `config_path`.

   The user can also select the provider in the settings page of the panel (`memortex-panel`).
2. Run `memortex status`. Check the `provider:` line. The change applies from the next card call,
   with no restart.

## 6. Check the sources

1. Run `memortex status`.
2. Read the `sources:` block. Compare it with the profile:

   | Line in `status` | Meaning |
   |---|---|
   | `claude_code  enabled` or `codex  enabled` | The collector reads the sessions of this agent. |
   | `claude_code  disabled (config)` or `codex  disabled (config)` | The collector is off. |
   | `markdown:<name>  enabled` | The daemon reads this document folder. |

3. If a line does not match the profile, run `memortex stop` and fix the config file.
4. Show the `sources:` block to the user.

A new document appears in `status` in about two minutes. The warning `profile_missing` is
normal: the profile file is optional.

If the Claude Code collector is on, `status` can show a `retention` warning. Claude Code deletes
old session files. Tell the user about the warning; do not change the Claude Code settings
without a yes.

## 7. Connect the MCP server

1. Find the full path of the `memortex` program.
2. For Claude Code, run:

   ```text
   claude mcp add --scope user memortex -- "<full path to memortex>" mcp
   ```

3. For other agents, see [`mcp-setup.md`](https://github.com/shod/memortex/blob/main/docs/mcp-setup.md).
4. Run `memortex doctor`. Each line gives a fix when a check fails. `memortex doctor --json`
   gives the same report as JSON.

## 8. Tell the agent when to use the memory

An agent with the MCP server connected does not always search the memory. A short rule in the
instruction file of the agent makes the search a habit.

The MCP server already sends a short form of these rules to each client. The block below is
optional. Add it if the client ignores the server instructions, or if the agent still does not
search.

Warning: ask the user before you change an instruction file.

Warning: with `codex-cli`, each card call loads `~/.codex/AGENTS.md`. The text of the file goes to
OpenAI without masking, uses tokens and can change the cards. The guard text of memortex is not
reliable: the model still followed the file in 1 of 2 calls in our check. Tell the user before you add the block to this file.
If the file is not empty, `memortex doctor` shows `WARN` for the `codex instructions` check.

1. Choose the file:

   | Agent | All projects | One project |
   |---|---|---|
   | Claude Code | `~/.claude/CLAUDE.md` | `CLAUDE.md` in the project root |
   | Codex | `~/.codex/AGENTS.md` | `AGENTS.md` in the project root |

2. Add this block to the file:

   ```markdown
   ## Memory (memortex)

   memortex holds my past work from all my projects: decisions, fixed errors and how-tos.
   Use it before you spend time on a problem that I possibly solved before.

   - At the start of a new task, call `search` with 2-3 short queries about the task.
   - Before you fix an error, call `search` with the error text and the name of the technology.
     Set `type` to `error_fix`.
   - If the problem is not specific to this project, call `find_similar_features`. It searches my
     other projects, for example the projects on the same stack.
   - Before you propose a design, call `get_decisions` for this project. Do not propose a rejected
     option again without a new reason.
   - A card can be old. Check its facts against the current code before you use them.
   - After you use a card, call `rate_card`: `useful` or `wrong`.
   - After I confirm a decision, call `record_note` with the decision and its reason.
   - If two queries give nothing useful, continue without memortex.
   ```

3. Optional, Claude Code only: a `SessionStart` hook gives each new session the past decisions of
   its project without an MCP call. See
   [`session-start-hook.md`](https://github.com/shod/memortex/blob/main/docs/session-start-hook.md).

Examples of what this gives: [`use-cases.md`](https://github.com/shod/memortex/blob/main/docs/use-cases.md).

## Do not do these things without a yes from the user

- Do not turn on a session collector that the profile turns off.
- Do not change `llm.provider`. It decides which company gets the text. Question 4 asks for it.
  This rule includes the config key `[llm] provider`. Set the key only to the answer of question 4.
- Do not set `[sync] dir`. It writes cards to a shared folder.
- Do not raise the daily limits.
- Do not replace a config file that is already there.
- Do not change an instruction file of the agent (`CLAUDE.md`, `AGENTS.md`) or its settings.

## Remove memortex

See [Uninstall](https://github.com/shod/memortex/blob/main/docs/installation.md#uninstall).
`memortex stop` stops the daemon. The cards stay in the data folder until the user deletes it.
