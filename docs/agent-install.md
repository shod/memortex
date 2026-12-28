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
| What leaves the machine? | Masked text segments go to the LLM provider to make cards. Cards go to a sync folder only if `[sync] dir` is set. |
| Which LLM provider? | The default is `claude-cli`: the `claude` command with the user's own Claude login. The other provider is `anthropic-api`. There is no local provider. |
| Are secrets masked? | Yes, before the text reaches the database, the LLM, a log or an export. |
| What does it cost? | The default daily limits are 300 cards and $1.00. Search makes no LLM call. |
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
4. Is the `claude` command installed and signed in? Cards need it, or an Anthropic API key.

## 2. Choose a profile

| Answers | Profile |
|---|---|
| Private talks in both agents, or the user wants to start small | [`docs-only.toml`](https://github.com/shod/memortex/blob/main/examples/config/docs-only.toml) |
| Claude Code has only work, Codex has private talks or is not used | [`claude-code-only.toml`](https://github.com/shod/memortex/blob/main/examples/config/claude-code-only.toml) |
| No private talks in either agent | [`full.toml`](https://github.com/shod/memortex/blob/main/examples/config/full.toml) |

Tell the user which profile you chose and what it reads. Continue after the user agrees.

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

## 5. Start the daemon

1. Start the daemon: `memortex run`. The command runs until it is stopped, so start it in its own
   terminal or as a background process.
2. On Windows, ask the user before you turn on autostart: `memortex install-autostart`.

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

Warning: ask the user before you change an instruction file.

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
- Do not set `[sync] dir`. It writes cards to a shared folder.
- Do not raise the daily limits.
- Do not replace a config file that is already there.
- Do not change an instruction file of the agent (`CLAUDE.md`, `AGENTS.md`) or its settings.

## Remove memortex

See [Uninstall](https://github.com/shod/memortex/blob/main/docs/installation.md#uninstall).
`memortex stop` stops the daemon. The cards stay in the data folder until the user deletes it.
