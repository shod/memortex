# First run on Windows

Commands are for Git Bash (the main shell of the project: the hk `typos` hook needs a POSIX shell).

## 1. mise

The recommended way on Windows is Scoop (it adds shims to PATH by itself):

```bash
scoop install mise
```

Or `winget install jdx.mise`. Then add `%USERPROFILE%\AppData\Local\mise\shims` to the user PATH.

Activate in Git Bash: add this to `~/.bashrc` and restart the terminal:

```bash
eval "$(mise activate bash)"
```

PowerShell (optional): add `mise activate pwsh | Out-String | Invoke-Expression` to `$PROFILE`.

## 2. Repository and tools

```bash
cd /c/Projects/memortex
git init -b main
mise trust          # allow the mise.toml of this project
mise install        # Go 1.27 and the check tools from mise.toml
mise run setup      # hk git hooks (pre-commit, commit-msg, pre-push) + Spec Kit CLI
mise run check      # must be green
git add -A
git commit -m "chore: project skeleton"
```

If `mise install` fails on a tool with the `github:` backend because of the GitHub API rate limit,
set a token: `export GITHUB_TOKEN=$(gh auth token)`. Then run the command again.

If `mise install` or `mise run check` fails with `403 Forbidden` from `proxy.golang.org`, the
network blocks the Go module proxy (a server that keeps copies of Go packages). This often happens
on a work network. Download the modules directly from their source:

```bash
go env -w GOPROXY=direct
GOPROXY=direct mise install
```

`govulncheck` also needs `vuln.go.dev`. If the network blocks it too, the `go-vuln` step of
`mise run check` fails on this PC only. CI runs the same step every week.

The perf tests (`TestPerfExportSC006`, `TestImportPerf` and others) do not run in `mise run check`.
Run them alone with `mise run test:perf`, when no other heavy jobs run.

## 3. Claude Code and plugins

Open the folder in Claude Code and confirm trust in the project. `.claude/settings.json` already connects
the `shod/personal-devkit` marketplace and the `workflow-kit` and `shod-speckit` plugins. Claude Code offers
to install them. To install them by hand:

```text
/plugin marketplace add shod/personal-devkit
/plugin install workflow-kit@personal-devkit
/plugin install shod-speckit@personal-devkit
/shod-speckit:speckit-preset status
```

The `shod-speckit` preset (Traceability in specs, pass G in `/speckit-analyze`) is already installed in
`.specify/presets/`. `status` must show `[append] shod-speckit` and the pass G it found.

## 4. Keep the Claude Code history

In `%USERPROFILE%\.claude\settings.json`, at the top level:

```json
{ "cleanupPeriodDays": 3650 }
```

Without it, Claude Code deletes sessions older than 30 days. They are the main data source of the project.

## 5. Remote repository and CI

Create the repository (the default module is `github.com/shod/memortex`) and push `main`.
`.github/workflows/check.yml` runs `mise run check` on every push and PR, and once a week
(govulncheck). If the project will live on GitLab, replace the workflow with a `.gitlab-ci.yml` with the same command
and change the module path in `go.mod`.

## 6. Renovate

Install the [Renovate](https://github.com/apps/renovate) app on the repository `shod/memortex`.
The config is `renovate.json`: once a week (Monday morning) grouped PRs for `mise.toml`,
`go.mod`, GitHub Actions (by SHA), the hk version in `hk.pkl` and Spec Kit. New releases wait 7 days.
Major versions need approval in the Dependency Dashboard. Renovate commit messages
use the Conventional Commits style, so they pass commitlint.

## 7. First feature

In Claude Code:

```text
/speckit-specify <input for feature 001 from docs/prd.md section 5>
```

Then: `/speckit-clarify` → `/speckit-plan` → `/speckit-tasks` → `/speckit-analyze` →
`/speckit-implement` (or `/phase-runner` from workflow-kit, phase by phase).

## 8. Past decisions at session start (optional)

Give each new Claude Code session the past decisions of its project. Follow
[session-start-hook.md](session-start-hook.md).

## 9. Contradiction detection

The daemon finds cards that replace or contradict other cards. It needs no setup. It runs in
the background.

How it works:

- The daemon checks new cards 5 seconds after the last new card. It also checks every 15 minutes.
- It first picks candidate pairs of cards (cards that look alike) by shared search terms, without the LLM. It asks the cheap LLM only about these pairs.
- It does not run while you pause the daemon.
- MCP tools mark the result in their answers. See [mcp-setup.md](mcp-setup.md#marks-on-cards-superseded-and-conflicting).

Settings (store settings of the daemon):

| Setting | Default | Meaning |
|---|---|---|
| `contradict.max_pairs` | 3 | Candidate pairs checked for each new card. Value 0 turns the detection off. |
| `contradict.daily_usd` | 0.20 | Cost cap in USD for one day. At the cap, the daemon stops asking the LLM until the next day. |

### Reject a wrong link

Warning: the daemon must run. The command sends the request to the local API.

1. Find the two card IDs, for example in the MCP answer (`#12`).
2. Run `memortex reject-link <id> <id>`.3. Add `--json` to get the result as JSON.

The daemon removes the link and does not detect this pair again.

Exit codes:

- `0`: the link is rejected.
- `1`: no link between these cards, or the daemon does not run.
- `2`: wrong arguments. The command prints the usage line.

The same action is the API call `POST /links/reject`.

## 10. Card exchange: export filter

The key `sync.export_projects` chooses which projects this PC writes to the sync folder. Use it when
the sync folder is in a work cloud drive and you do not want other projects there.

The default is an empty list. An empty list or no key means the export writes all your projects.
A card without a project is not written when the list is not empty.

To keep one Markdown source out of the sync folder, set `sync = false` on that source. See the
key `sync` in [markdown-source.md](markdown-source.md).

Warning: the filter does not recall data. Cards that other PCs already imported stay on those PCs.

Add the key to the `[sync]` block of `config.toml`:

```toml
[sync]
dir = 'C:\Users\me\OneDrive - Work\brain-sync'
export_projects = ["acme-b2c"]
```

Rules for the list:

- Use project slugs. The match is exact: the case counts and the daemon does not trim spaces.
- An unknown slug or an empty string matches no card. It is not an error.
- A value that is not a list of strings is a config error. The error names the file, the line, the column and the key.
- The key changes the export only. `sync.import_projects` and `sync.import_namespaces` do not change.

Apply and check the filter:

1. Edit `config.toml` and save it.
2. Restart the daemon. A running daemon reads the list only at start.
3. Run `memortex status`. The Exchange block shows the filter in a detail line, for example `export filter: acme-b2c`. It shows `export filter: all projects` when the list is empty.
4. Run `memortex exchange`.
5. Read the first output line, for example `exchange: export written 0, updated 0, removed 12, tombstones 0, filtered 9`.

The `filtered` value is the number of card notes that the run removed because of the filter. The
`tombstones` value counts only notes of deleted cards.

Remove a project from the list:

1. Delete the slug from `sync.export_projects`.
2. Restart the daemon.
3. Wait for the next exchange run, or run `memortex exchange`.

On that run the daemon removes the notes of the project from your folder. The card notes and the
project note leave the folder. An entity note leaves when no exported card uses the entity.
The daemon does not delete your local cards.
A removed note gets no tombstone. A tombstone is the marker that tells other PCs to delete a card.
A card that you delete still gets a tombstone when its note is in the folder, for every project.

## 11. Config file

The daemon creates the file `config.toml` on the first start with `memortex run`.
No other command creates it. `status`, `search` and the clients never write the file.

Warning: the daemon never changes a file that exists. It never overwrites your settings.

Every line of the new file is a comment. The file shows each setting with its default value or an
example. The daemon behaves as with no file until you change a line.

Where the file is:

| System | Default path |
|---|---|
| Windows | `%APPDATA%\memortex\config.toml` |
| Linux | `$XDG_CONFIG_HOME/memortex/config.toml`, or `~/.config/memortex/config.toml` when the variable is not set |

To use another path, set the environment variable `MEMORTEX_CONFIG` or use the flag `--config`.
The daemon creates the file at that path.

Change a setting:

1. Open `config.toml` in a text editor.
2. Remove the `#` sign and the space after it at the start of the setting line.
3. If the setting is in a table (`[projects]`, `[export]`, `[instance]`, `[mcp]`, `[collectors]`, `[sync]` or
   `[modules.<name>]`), also remove the `#` sign and the space at the start of the table line. Do this only once for each
   table.
4. Set the value and save the file.
5. Restart the daemon. The daemon reads the file only at start.

Turn on the card exchange (section 10 explains the filter):

1. Remove the `#` sign and the space at the start of the line `[sync]`.
2. Remove the `#` sign and the space at the start of the line `dir`, and set the path of the shared folder.
3. Optional: remove the `#` sign and the space at the start of `[instance]` and `name`. Then set the name of this PC.
4. Restart the daemon.

Example:

```toml
[instance]
name = "home-pc"

[sync]
dir = 'C:\Users\me\OneDrive\memortex-sync'
```

Scope settings in `config.toml`. All keys are optional. Without them, memortex works as before.

| Key | Values | Default | Meaning |
|---|---|---|---|
| `[instance] mode` | `normal`, `team-only` | `normal` | `team-only` stores team items only. See [team-scope.md](team-scope.md#6-team-only-mode). |
| `[mcp] default_scope` | `personal`, `team`, `all` | `all` | The scope of an MCP call that has no `scope`, for the built-in profile. |
| `[mcp.profiles.<name>] max_scope` | `personal`, `team`, `all` | none | Required. The ceiling of the client. |
| `[mcp.profiles.<name>] default_scope` | `personal`, `team`, `all` | none | Required. Must be inside `max_scope`. |

- The profile name has 1 to 40 characters of `a-z`, `0-9`, `_` and `-`. The name `default` is
  reserved.
- An unknown key under `[mcp]` or `[mcp.profiles.<name>]` is an error with the file, the line and
  the column.
- A bad `[instance] mode` or `[mcp] default_scope` stops the config load. A bad profile value
  only breaks that profile. `memortex mcp --profile <name>` then exits with code 2.
- Start a client with a profile: `memortex mcp --profile <name>`. See
  [mcp-setup.md](mcp-setup.md#scope-and-client-profiles).

Module settings in `config.toml`. The core has no module. A build with extension modules reads
one table for each module:

| Key | Values | Default | Meaning |
|---|---|---|---|
| `[modules.<name>] enabled` | `true`, `false` | `true` | `false` turns the module off. The daemon does not register any item of the module. |

- `<name>` is the name of the module. The other keys of the table belong to the module. See the
  documentation of the module.
- A value of `enabled` that is not `true` or `false` stops the config load. The error names the
  file, the line and the column.
- In the open-source build, a table of an unknown module changes nothing.
- Use `memortex bundle check` to check the settings bundle against the modules of the build. See
  [modules.md](modules.md).

Find the path of the file:

- In the TUI, open the status screen and press `i`. The screen shows the paths of the config file and the data folder.
- In the panel, open the settings page. It shows the same paths.

### Switches of the agent collectors

A collector is the part of the daemon that reads the session files of one agent. The table
`[collectors]` turns each collector on or off. For example, use it for a test daemon that must not
read your sessions.

| Key | Default | Meaning |
|---|---|---|
| `claude_code` | `true` | Collector of Claude Code sessions. |
| `codex` | `true` | Collector of Codex sessions. |
| `cursor` | `true` | Reserved. There is no Cursor collector yet. |

The value `true` means on. The value `false` means off.

Turn off the Codex collector:

> **Warning**: if you add the table yourself, add it at the end of the file. A general setting below
> the line `[collectors]` becomes part of this table. The daemon then ignores that setting and writes
> a warning to its log.

1. Open `config.toml` in a text editor.
2. Add these lines at the end of the file, or remove the `#` signs from the template lines and set
   the value:

   ```toml
   [collectors]
   codex = false
   ```

3. Save the file.
4. Restart the daemon after a change. The daemon reads the switches only at start.
5. Run `memortex status` to check the result.

What an off collector does:

- It reads no session files.
- It makes no cards from its waiting segments. A segment is a part of a session that waits in the
  queue for the LLM. Retries of failed segments wait too.
- A manual sync does not start it. The tray and the panel tell you that it did not sync.
- The daemon creates no default source for it.
- The other collectors and sources work as before.

What stays stored:

- The switch deletes and changes no stored data. Sources, sessions, segments, cards and read
  positions stay.
- Stored cards stay in search.
- When you set the switch to `true` and restart the daemon, the collector continues from the saved
  read positions. The daemon then makes cards from the waiting segments.

What `memortex status` shows:

- A source of an off collector has the state `disabled (config)`. Its warnings, its backfill
  progress and the result of its last sync are not shown. The time of the last sync stays.
- A `stored:` line gives the counts of the collector. It follows the last source of that collector.
- An off collector with no source has its own line with `no source yet`.
- In team-only mode, when the allowlist state is not `ok`, the counts of the `stored:` line are zero.

```text
sources:
  codex                codex        disabled (config) every 900s, last sync 2026-11-03T10:00:00Z (-)
  stored: 12 sessions, 40 segments, 31 cards, 3 waiting
  -                    cursor       disabled (config) no source yet
```

An internal source is a source that memortex writes on demand, for example the source of your
notes. It has no interval and no last sync. Its line shows the last write and the card count:

```text
  manual               manual       internal last write 2026-12-01T09:30:00Z, 1 cards
```

The line shows `last write never, 0 cards` when the source has no item. It shows the same text in
team-only mode when the allowlist state is not `ok`, because the counts are hidden.

`memortex status` reads the config file. The TUI, the panel and the tray get the switches from the
running daemon. Before the restart, their answers can differ.

Errors and warnings:

- A value that is not `true` or `false` stops the start with an error. The error names the file, the
  line, the column and the key, for example `collectors.codex: must be true or false`.
- An unknown name under `[collectors]` gives a warning in the daemon log. The daemon starts.

`memortex doctor` skips these checks:

- The retention check of Claude Code, when `claude_code` is off.
- The `collector` check (last session), when `claude_code` and `codex` are both off.

## 12. Troubleshooting with `memortex doctor`

Run `memortex doctor` when the agent does not see your memory. The command checks the daemon,
the database, the agent setup, the collector, the LLM provider (with `--llm`) and the Codex
instruction file. It only reads data. It never changes the agent configuration or a card.

Example:

```text
OK    daemon                          running, API answers (v0.2.0)
OK    database                        schema 7 (expected 7)
OK    claude-code: MCP entry          C:\tools\memortex.exe mcp
OK    claude-code: MCP handshake      14 tools
FAIL  write probe                     the daemon refused the write: permission denied
      Fix: check the data folder rights, then restart the daemon (`memortex run`).
WARN  claude-code: session hook       not found in ~/.claude/settings.json
      Fix: see docs/session-start-hook.md (optional).
OK    claude-code: retention          cleanupPeriodDays = 365
OK    collector                       last session 2 hours ago
SKIP  llm provider                    not checked; use --llm
SKIP  codex instructions              the provider is not codex-cli
Result: 6 ok, 1 warn, 1 fail, 2 skipped
```

Read the output:

1. Find the lines that start with `FAIL`.
2. Read the `Fix:` line under each one.
3. Do the fix, then run `memortex doctor` again.
4. Read the `WARN` lines last. They are optional.

Status words:

| Status | Meaning |
|---|---|
| `OK` | The check passed. |
| `WARN` | Something is missing or not ideal. Memortex still works. The `Fix:` line tells you what to change. |
| `FAIL` | The check failed. A part of memortex does not work. The `Fix:` line tells you what to do. |
| `SKIP` | The check did not run. Its input is missing (for example, no agent found), or it is optional (`--llm`). |

Flags:

- `--json`: print one JSON document instead of text. Use it in scripts.
- `--llm`: also test the LLM provider.

Warning: `--llm` makes one call to the LLM provider. The call costs a small amount of money.
Without the flag, the `llm provider` check shows `SKIP`.

The `codex instructions` check:

The check applies to the provider `codex-cli`. It looks for `AGENTS.override.md` and `AGENTS.md`
in the Codex home folder. This folder is `CODEX_HOME`, or `.codex` in your home folder. The check
runs without `--llm` and does not read the content of the files. The check uses `CODEX_HOME` of
the terminal where `memortex doctor` runs; the daemon can have another value.

It shows `SKIP` with `the provider is unknown; the check did not run` when the Codex home folder is
unknown: there is no home folder, or `CODEX_HOME` is a relative path. It shows the same message when
memortex cannot read the provider.

It shows `WARN` when one of the files is not empty, or when memortex cannot check the file:
`Codex loads the global instruction file in each card call; its text goes to OpenAI without masking`.
To fix this, do one of these steps:

- Remove from the file the text that must not go to OpenAI or change the cards.
- Select another provider. See [the `codex-cli` provider](../README.md#the-codex-cli-provider).

A `WARN` does not change the exit code.

Exit codes:

- `0`: no check is `FAIL`. `WARN` and `SKIP` do not count.
- `1`: at least one check is `FAIL`.
- `2`: wrong arguments, for example an unknown flag.
- `3`: the config cannot be resolved.

The output never contains the API token.

### The daemon does not stop

The daemon has a time limit for the whole stop. So the process does not stay alive and keep the run
lock.

Before each stop step, the daemon writes one `stop step` line to `logs/memortex.log` in the data
folder. The attribute `step` shows the step. The steps run in this order:

1. `api`
2. `watchers`
3. `lifecycle`
4. `run_info`

The limit is `3 x shutdown_timeout + 15 s`. With the default `shutdown_timeout` of 10 s, the limit is
45 s. When the stop does not end before the limit, the daemon does these actions:

- It logs `stop did not end in time, exiting` with the current step and the limit.
- It writes the stacks of all goroutines to `logs/memortex-stop-dump.txt` in the data folder. It
  replaces the old file each time.
- It removes `run.json`.
- It exits with code 1. The run lock is then free, and a new daemon can start.

The dump file holds only goroutine stacks, with function names and source lines. It holds no
collected text.

After such a stop:

1. Start the daemon again with `memortex run`.
2. Open `logs/memortex.log` in the data folder.
3. Copy the line `stop did not end in time, exiting` and the last `stop step` line before it.
4. Add these lines to a bug report.
5. Attach the file `logs/memortex-stop-dump.txt` to the report.

### The daemon stops right after the start

After "Start daemon" or "Restart daemon", the tray checks the daemon for at most 10 s. When the daemon
stops in this time, the tray shows this message:

```text
The daemon stopped after the start. Choose "Open logs" and read memortex.log. If the log shows no error, run "memortex run" in a terminal.
```

The message means that the start command worked, but the daemon does not run. In most cases, the daemon
writes the reason to `logs/memortex.log` in the data folder.

Find the reason:

1. Choose "Open logs" in the tray menu.
2. Open `memortex.log`.
3. Read the last `ERROR` lines.
4. If the log shows no error, run `memortex run` in a terminal.
5. Read the error that the command prints.

The tray shows no message when the daemon still holds the run lock after 10 s. In this case the
daemon still starts, for example during a long database upgrade, or its API is off.
