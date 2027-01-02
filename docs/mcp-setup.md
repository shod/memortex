# MCP setup

The `memortex mcp` command is an MCP server (a program that gives tools to an agent).
It talks to the agent over stdin and stdout. It reads the memortex database in read-only mode.
Three tools write: `record_outcome`, `record_note` and `rate_card`. They write
through the running daemon, not into the database.

## Before you start

1. Build the program: `mise run build`.
2. Start the daemon at least once: `memortex run`. The daemon creates the database.
3. Find the full path of `memortex.exe`. You need it below.

Warning: use the full path to `memortex.exe`. A relative path can fail in the agent.

## Claude Code

1. Run this command. Replace the path with your path.

   ```text
   claude mcp add --scope user memortex -- "C:\path\to\memortex.exe" mcp
   ```

2. Start a new Claude Code session.
3. Run `/mcp`. Check that the server `memortex` is connected.

## Claude Desktop

1. Open the file `claude_desktop_config.json`.
2. Add the server `memortex`. Replace the path with your path. In JSON, write each `\` as `\\`.

   ```json
   { "mcpServers": { "memortex": { "command": "C:\\path\\to\\memortex.exe", "args": ["mcp"] } } }
   ```

3. Restart Claude Desktop.

## Tools

The server has fourteen tools. Each description starts with the work stage (the step of the work
where the agent should call the tool).

| Tool | Work stage | Use |
|---|---|---|
| `about_me` | any | Get your profile and your active projects. |
| `search` | any | Find past work with plain words. |
| `get_card` | any | Get one card in full, with its source. |
| `recent` | any | List the newest cards, for example from the last 7 days. |
| `get_project_summary` | Spec Kit specify | Get one project in depth: path, active period, technologies, agreements, latest work. |
| `search_context` | Spec Kit specify | The same as `search`. Use 2-3 short queries about the feature. |
| `find_similar_features` | Spec Kit specify | Find similar features or fixes in other projects. |
| `get_decisions` | Spec Kit plan | List past decisions of a project with the reason and the rejected options. |
| `record_outcome` | Spec Kit, after implementation | Record the outcome of a finished feature. |
| `record_note` | any | Record one decision or one fact by hand. |
| `rate_card` | after you use a card | Mark a card `useful` or `wrong`. |
| `list_due` | any | List due items of the markdown notes. See [due-items.md](due-items.md). |
| `explain_scope` | any | Say why a source or a card is `personal` or `team`. |
| `list_sources` | any | List the repositories and folders with their scope. |

Eleven tools only read data. `record_outcome` writes one outcome card and its decision cards.
`record_note` writes one card. The same content twice is stored once. `rate_card` writes one mark
on a card.

Use `record_note` for one fact: a decision with its reason, an agreement or a short note. Use
`record_outcome` for the result of an implementation: the outcome of a feature and its decisions.
The CLI command `memortex note` does the same as `record_note`.

### Instructions for the agent

The server sends a short text to the agent at the start of a session. The text is in the
`instructions` field of the MCP `initialize` answer. It covers these points:

- when to read the memory;
- how to use a card, for example an old or a superseded card;
- when to write to the memory.

No setup is necessary. A client can ignore this field.

### Mark the cards you used: `rate_card`

Input of `rate_card`:

- `id`: the card ID. Required.
- `verdict`: `useful` or `wrong`. Required.
- `reason`: a short text that says why. Optional. The maximum is 500 characters. The daemon masks
  secrets in it.

The marks change the search. A card with many `wrong` marks goes down in the results. A card with
`useful` marks goes up.

The server instructions already ask the agent to mark the cards. The note below is optional. Add it
to the instructions of your agent, for example to `CLAUDE.md`, if the agent does not mark them:

```markdown
After you use a card from memortex, mark it with `rate_card`: `useful` or `wrong`.
```

### Marks on cards: superseded and conflicting

The tools `search`, `get_decisions` and `get_card` mark a card when memortex finds a link
to another card. The mark shows in the text of the answer, under the card summary.
The JSON of the answer has the same data in the fields `superseded_by` and `conflicts_with`.

- `Superseded by #12`: a newer card replaces this card. The old card can be wrong now.
- `Conflicts with #7, #9`: this card contradicts the listed cards. memortex does not know which card is right.

The number is the card ID. A card without a link has no mark.

What an agent does with a marked card:

1. Do not use a superseded card as the current decision.
2. Call `get_card` with the ID from `Superseded by`. Read the newer card.
3. Use the newer card. Use the old card only to explain the history.
4. For `Conflicts with`, read all the listed cards. Tell the user about the conflict.
5. Do not choose a side without the user.

The daemon finds these links in the background. See [setup.md](setup.md#9-contradiction-detection).
If the daemon found a wrong link, the user rejects it with `memortex reject-link`.

### `record_outcome`, `record_note` and `rate_card` need the running daemon

Warning: start the daemon before the agent calls `record_outcome`, `record_note` or `rate_card`.

The tool sends the record to the local API of the daemon. The daemon is the only writer of the
database. If the daemon does not run, the tool returns this error and saves nothing:

```text
the memortex daemon does not run; start it. The outcome was not saved
```

`record_note` gives the same error with `The note was not saved` at the end.

To fix it:

1. Run `memortex run`.
2. Ask the agent to call `record_outcome` again.

If the API does not answer, the error says `the memortex daemon API is not available`. Run
`memortex status` to see the reason.

### Unknown tool

A call with an unknown tool name returns an error with the list of tools:

```text
unknown tool "<name>"; available tools: about_me, find_similar_features, get_card, get_decisions,
explain_scope, get_project_summary, list_due, list_sources, rate_card, recent, record_note,
record_outcome, search, search_context
```

The real list has fourteen names. A build with modules lists the tools of its modules too.

### Where failures show

The server reports each failed tool call to the daemon. It sends the tool name, the time and the
error text. It never sends the arguments. The daemon keeps these reports for 7 days.

You can see the count of the last 24 hours in four places:

- `memortex status`: the line `MCP failures (24 h): N`.
- The TUI: the status view.
- The tray: the disabled menu item `MCP failures (24 h): N`.
- The panel: the overview page.

If the daemon does not run, the server writes one line to stderr:
`mcp tool failed tool=<name> error=<text>`.

## Scope and client profiles

Every tool that returns data takes an optional `scope`: `personal`, `team` or `all`. Each item in
the answer has a `scope` field. The answer also has `effective_scope`. When it is not `all`, the
first line of the text ends with `(scope: <s>)`. For how a card becomes `team`, see
[team-scope.md](team-scope.md).

The three write tools take no `scope` argument. They obey the ceiling of the client profile.

### Profiles

A client profile limits what one MCP connection can see. Define it in `config.toml`:

```toml
[mcp.profiles.docs-writer]
max_scope = "team"       # required: the ceiling
default_scope = "team"   # required: used when a call has no scope
```

The effective scope is the requested scope inside the ceiling. A parameter cannot widen it.
If the profile gives `team` and a call asks for `all`, the answer holds team items only.
If a call asks for `personal` under the ceiling `team`, the tool returns the error
`scope_outside_ceiling`.

A profile is `personal`, `team` or `all` for both keys. `default_scope` must be inside `max_scope`.
The name uses 1 to 40 characters of `a-z`, `0-9`, `_` and `-`. The name `default` is reserved
for the built-in profile.

### Start the server with a profile

Add the flag `--profile` to the server command:

```text
claude mcp add --scope user memortex-team -- "C:\path\to\memortex.exe" mcp --profile docs-writer
```

Without `--profile`, the server uses the built-in profile `default`. Its `default_scope` is the
value of `[mcp] default_scope` (default `all`) and its ceiling is `all`.

Warning: a bad profile stops the server. It serves no tool.

- Exit code 2 and the message `mcp: profile "<name>": not defined in config` for an unknown name.
- Exit code 2 and the message `mcp: profile "<name>": <problem>` for an invalid profile. The
  problem names the key, for example `max_scope is required`.
- Exit code 2 and the message `mcp: profile name is not valid` for a name that breaks the name
  rule. The message does not repeat the name.

A profile problem does not stop the other profiles or the daemon. Fix `config.toml` and start the
client again.

The server writes the profile name to one debug log line, `mcp session`. It never writes the
arguments of calls.

### Hidden items

Under a ceiling without `personal`, a personal card is hidden. `get_card` and `rate_card` give the
same "not found" reply as for a missing ID. The text never holds a path, a title or a count of
hidden items.

If the allowlist is `invalid`, replies that include `team` have the field `scope_warning`:
`allowlist not valid: team items are hidden`. The state `none` (no bundle) gives no warning.

### `explain_scope`

Input: exactly one of `path`, `url` or `card_id`. Optional: `scope`.

- `path`: a local folder or file, 1 to 1024 characters.
- `url`: a repository URL, 1 to 1024 characters. Any form works, for example an `https` or an
  `ssh` URL.
- `card_id`: a card ID, greater than 0.

The reply has the scope, the normalized origin and the rule that matched (`pattern <p>`) or
`no match`.

Under the ceiling `team`, a personal source or card gives only `kind: hidden` and
`message: not in team scope`. A card ID that does not exist gives the same reply.

### `list_sources`

Input: `scope`, `kind` (`repo` or `folder`; default both) and `limit` (1 to 200; default 50).

The reply has `sources`, `total`, `truncated`, `effective_scope` and `allowlist` (`state` and
`last_ok_read_at`). Team sources come first, then the sources by name. `total` counts only the
sources inside the effective scope. A client with the ceiling `team` does not see personal
sources, even by name.

## Past decisions at session start

A `SessionStart` hook can give each new session the past decisions of its project without an
MCP call. Follow [session-start-hook.md](session-start-hook.md).

## After an upgrade

The schema version of the database is now 7. An old daemon and a new MCP server do not work together.

1. Stop the old daemon.
2. Start the new daemon: `memortex run`.
3. Restart the agent.

Warning: restart the daemon first, then the agent.

## Profile file

The `about_me` tool shows your profile. The daemon reads the profile from `profile.md`.
The daemon checks the file every 15 minutes. It never changes the file.

Default path:

- Windows: `%APPDATA%\memortex\profile.md`
- Linux: `~/.config/memortex/profile.md`

To use another path, set the store setting `profile.path`.

Rules for the file:

- Use Markdown in UTF-8. The maximum size is 64 KB.
- Start each section with a line that begins with `## `.
- Each section becomes one card.

Example:

```markdown
# Alex - profile

I build local tools for AI agents.

## Who I am

Developer, Windows 11, writes Go and Python.

## Projects

- memortex: second brain for agents
```

## Errors

- `memortex database not found`: start the daemon with `memortex run`.
- `Profile: none`: create the `profile.md` file. Wait up to 15 minutes.
