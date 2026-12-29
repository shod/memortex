# Code Review: Phase 6

**Date**: 2026-12-29
**Feature**: specs/043-codex-cli-provider
**Scope**: git diff 043-codex-cli-provider...HEAD (branch `phase/6-043-codex-cli-provider`, tasks T016 to T019)
**Files reviewed**: 11
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 2 | 4 |
| Security | 0 | 3 | 3 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 3 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **5** | **11** |

## How the review checked the change

- This phase changes documents only. The review is a fact check of each new statement against
  the code and the tests.
- The review read the full diff and these files: `internal/carder/codexcli/codexcli.go`,
  `events.go`, `internal/carder/carder.go`, `batch.go`, `select.go`, `settings.go`,
  `provider.go`, `cliproc_unix.go`, `internal/app/carder.go`, `run.go`, `status.go`,
  `doctor_cli.go`, `collectors.go`, `internal/api/settings.go`, `handlers_control.go`,
  `middleware.go`, `token.go`, `internal/config/paths.go`, `collectors.go` and
  `internal/contradict/detector.go`.
- It searched all Go files outside tests for each place that calls a provider, starts a command
  or uses an HTTP client.
- It read `codex exec --help` of the installed Codex (`codex-cli 0.180.0-alpha.5.1`). It started
  no model call.
- It ran `mise run md <file>` for each of the 11 changed files. Each run is clean.
- It did not run the Go tests: the full test run was in progress in the same folder.
- The rules skill `memortex-review` came from the session folder. The copy in this repository
  differs only by the line that this phase changes.

## Statements that the code proves

These statements are true. No change is necessary.

- **"With `codex-cli`, memortex sends nothing to Anthropic."** Only three places call a
  provider: `internal/carder/batch.go:181` (cards), `internal/contradict/detector.go:189`
  (contradiction check) and `internal/app/doctor_cli.go:116` (`doctor --llm`). Each one selects
  the provider from `llm.provider` (`carder.go:143`, `detector.go:57`, `doctor_cli.go:110`).
  The only HTTP client that leaves the machine is `internal/carder/anthropicapi`. The code has
  no embeddings, no summary call, no update check and no telemetry. One edge case is in the
  INFO list (`doctor --llm` without a readable database).
- **The contradiction check uses the selected provider.** `run.go:560` gives it the same factory
  map as the carder.
- **The Codex options.** `buildArgs` (`codexcli.go:232`) gives `exec --json --ephemeral
  --skip-git-repo-check --ignore-user-config --ignore-rules --sandbox read-only --web-search
  disabled --no-read-memories --no-subagents`, then `--output-schema`, `-m` and the prompt.
  The README list and the command in `card-prompt.md` match it. The help text of the installed
  Codex has each option.
- **The model rule.** `codexModel` (`codexcli.go:363`) and `ModelName` (`codexcli.go:100`) match
  the README and `card-prompt.md`. An invalid name fails before the start (`codexcli.go:128`).
- **The cost.** `mapResponse` sets no cost, so `CallCost` (`mapping.go:106`) makes an estimate.
  The defaults 0.10 and 0.50 are in `internal/api/settings.go:77` and
  `internal/carder/settings.go:27`. `specs/005-card-generation/research.md:127` names them as
  the Haiku price.
- **The status texts.** `codex command not found` (`codexcli.go:114`), `sign in to Codex: run
  codex login` (`events.go:29`) and the form `not_ready — <reason>` (`status.go:1290`).
  `TestCodexProviderNotReady` and `TestCodexProviderNotSignedIn` check the full lines and that
  the segment stays `pending` with 0 attempts. The 12 spaces in the `provider:` example are
  correct: the longest key is `MCP failures (24 h)`.
- **The limit pause.** `pauseForLimit` records the provider (`batch.go:300`) and
  `dropOtherPause` (`carder.go:251`) ends the pause of another provider. A settings write wakes
  the carder (`internal/app/carder.go:209`, wired in `api.go:262`).
- **The `PATCH /settings` commands.** The route is `PATCH /settings` (`server.go:147`). The body
  is a flat JSON object (`handlers_control.go:265`). The handler does not read `Content-Type`,
  so the `curl` command works without that header. The header is `Authorization: Bearer
  <token>` (`middleware.go:160`). The default port is 47821 (`config.go:25`). The token file is
  `api.token` in the folder of the config file (`paths.go:127`): `%APPDATA%\memortex` on
  Windows and `~/.config/memortex` on Linux and macOS (`paths.go:25`). The PowerShell command
  is valid for Windows PowerShell 5.1.
- **The commands.** `memortex run`, `status`, `stop`, `doctor --llm` and `install-autostart`
  exist (`cli.go:111` to `cli.go:270`). `cmd/memortex-panel` exists.
- **The procedure "hold the sources back" is correct and safe.** With both collectors off and no
  Markdown source, the queue stays empty, so the carder makes no call. The switches are read
  only at the start (`TestGuideSwitchesAreReadOnlyAtStart`), so the restart in step 6 is
  necessary. A collector that never ran gets its source row at that start and reads the old
  sessions (`run.go:838`, `TestUS2FreshDatabaseCreatesCodexSourceLater`). Nothing is lost. The
  provider is stored in the database, so it stays after the restart.
- **The warning about the default provider is true.** The carder starts with the daemon and
  takes the first batch as soon as a segment exists. The scheduler tick is 30 s and the idle
  wait of the carder is 60 s. So a daemon with an installed `claude` command can send text in
  about one minute.
- **No simpler safe way exists today.** There is no config key and no CLI command for
  `llm.provider`, and `memortex run` has no pause flag. The pause is an API call
  (`POST /sync/pause`), so it has the same race as the `PATCH`.
- **`docs/intent.md`.** The new budget line keeps the meaning: a cheap model or a subscription
  that the user already has. The version is 0.7. `docs/prd.md` names intent 0.7 in its history
  line.
- **The search for old texts.** `grep -rn -i "two llm providers\|both providers\|claude-cli or
  anthropic-api"` over all `.md` files outside `specs/` finds nothing.
- **Style.** The texts use simple English. They hold no marketing words and no example
  credentials.

## Critical Issues

None.

## Warnings

### [WARNING] The README says that Codex sessions go to "the provider that already had them"

- **Category**: Security
- **File**: `README.md:91`
- **Problem**: The statement is stronger than the code. memortex runs Codex with
  `--ignore-user-config` and the ChatGPT login, so the text goes to OpenAI. A user can run their
  own Codex sessions with another model provider that their `config.toml` sets (a local model
  or another cloud). For that user, OpenAI did not have the text before. The bullet about
  Anthropic has the condition "if you use Claude Code with Anthropic". The Codex bullet has no
  condition.
- **Wrong sentence**: "The text of your Codex sessions goes to the provider that already had
  them."
- **Corrected sentence**: "The text of your Codex sessions goes to OpenAI, which already had it
  if you use Codex with your ChatGPT login."

### [WARNING] The tested Codex version is a pre-release, and the documents name `0.180`

- **Category**: Correctness
- **File**: `README.md:193`
- **Problem**: `specs/043-codex-cli-provider/research.md:3` says that all checks used
  `codex-cli 0.180.0-alpha.5.1`. The installed command prints the same version. No check used
  a stable `0.180` release. The options of an alpha build can change before the release.
- **Wrong sentence**: "It is tested with `codex-cli 0.180`."
- **Corrected sentence**: "It is tested with `codex-cli 0.180.0-alpha.5.1`."
- **Recommendation**: Use the same version text in
  `specs/043-codex-cli-provider/contracts/codex-command.md:4`.

### [WARNING] "Tested with a real Codex call" has no record yet

- **Category**: Correctness
- **File**: `README.md:235`
- **Problem**: The real calls of the research were manual `codex exec` commands with
  `codex.exe`. The provider code did not make a real call: the manual check T022
  (`tasks.md:129`) is open, and `quickstart.md` holds no result. The `.cmd` path is tested only
  with a test script (`codexcli_test.go:869`), not with the real npm script.
- **Wrong sentence**: "The provider is tested with a real Codex call on Windows. There,
  `codex.exe` and the npm script `codex.cmd` are both supported."
- **Corrected sentence**: "The Codex command line is checked with real calls of `codex.exe` on
  Windows. The provider also supports the npm script `codex.cmd`; this path is checked with a
  test script only."
- **Recommendation**: As an alternative, do T022 before the merge, record the result in
  `quickstart.md` and keep the first sentence.

### [WARNING] `installation.md` does not warn that the first start sends text with `claude-cli`

- **Category**: Security
- **File**: `docs/installation.md:30`
- **Problem**: The new bullet tells a person to change the provider in the panel. The panel
  works only after the daemon starts. The daemon starts with `claude-cli` and both collectors
  on (`template.toml:53`). A person with a Codex login and an installed `claude` command sends
  session text to Anthropic before the change. `docs/agent-install.md:107` has this warning;
  `installation.md` and the README do not. The step "First start" (`docs/installation.md:211`)
  also still names only one source.
- **Wrong sentence** (line 30): "To use another provider than the default, set `llm.provider` in
  the panel settings."
- **Corrected sentence**: "Warning: the daemon starts with `claude-cli`. If the `claude` command
  is installed, the daemon sends text to Anthropic until you select another provider. To start
  with another provider, turn the collectors off in the config file for the first start, set
  `llm.provider` in the panel settings, then turn the collectors on and restart the daemon."
- **Wrong sentence** (line 211): "It then reads the Claude Code history."
- **Corrected sentence**: "It then reads the Claude Code and Codex history and makes cards with
  the default provider `claude-cli`."

### [WARNING] The install guide does not tell the agent to stop when the provider did not change

- **Category**: Security
- **File**: `docs/agent-install.md:160`
- **Problem**: Step 3 shows the expected `provider:` line. It does not say what to do when the
  line names another provider (a failed `PATCH`, a wrong port, a wrong token file). An agent
  that follows the steps then restores the sources in step 6, and the text goes to Anthropic.
- **Wrong sentence**: "Run `memortex status`. For `codex-cli`, the `provider:` line is:"
- **Corrected sentence**: "Run `memortex status`. For `codex-cli`, the `provider:` line must be
  the line below. If the line names another provider, stop: do not do step 6, and tell the
  user."

## Info

### [INFO] The hold-back step depends on the agent's own check of the `claude` command

- **Category**: Security
- **File**: `docs/agent-install.md:110`
- **Problem**: Possible gap: the agent checks `claude` in its own shell, but the daemon can run
  with another `PATH`. The hold-back costs one restart and is always safe.
- **Wrong sentence**: "If the user chose `codex-cli` and the `claude` command is installed, hold
  the sources back for the first start:"
- **Corrected sentence**: "If the user chose `codex-cli`, hold the sources back for the first
  start:"
- **Recommendation**: In sub-step 1, a copy of the config file is safer than notes: "Save a copy
  of the config file as `config.full.toml`."

### [INFO] The token path in the `curl` command is the default path only

- **Category**: Correctness
- **File**: `docs/agent-install.md:146`
- **Problem**: `XDG_CONFIG_HOME` and `MEMORTEX_CONFIG` move the config folder (`paths.go:39`).
  The command then reads a missing file and the API answers 401.
- **Recommendation**: Add after the command: "If `XDG_CONFIG_HOME` or `MEMORTEX_CONFIG` is set,
  use the folder of the config file that `memortex status` shows in `config_path`."

### [INFO] "A change applies at once" does not cover a call that already runs

- **Category**: Correctness
- **File**: `README.md:196`
- **Problem**: The carder reads `llm.provider` before each batch (`carder.go:143`). A call that
  runs at the time of the change ends with the old provider (up to `llm.timeout_s`).
- **Wrong sentence**: "A change applies at once."
- **Corrected sentence**: "A change applies from the next card call."

### [INFO] `doctor --llm` uses `claude-cli` when it cannot read the database

- **Category**: Correctness
- **File**: `README.md:198`
- **Problem**: `doctorLLMSettings` (`internal/app/doctor_cli.go:131`) returns `claude-cli` when
  the database does not open. The call then goes to Anthropic with a fixed test prompt. It
  holds no user text. The code is older than this phase.
- **Recommendation**: Add: "Before the first start of the daemon, the command tests the default
  provider." Or change the code in a later task so that the check fails.

### [INFO] The README does not name the proxy exception of the reduced environment

- **Category**: Security
- **File**: `README.md:229`
- **Problem**: `deniedVar` (`codexcli.go:303`) keeps `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`
  and `NO_PROXY` also with a password in the URL. `commandEnv` also removes the variables of
  Claude and memortex, as `card-prompt.md` says.
- **Wrong sentence**: "memortex removes the variables that look like secrets of other tools."
- **Corrected sentence**: "memortex removes the variables of Claude and memortex and the
  variables that look like secrets of other tools. Proxy variables stay, also with a password
  in the address."

### [INFO] The warning does not say where the text of a read file goes

- **Category**: Security
- **File**: `README.md:232`
- **Problem**: The warning is true. A reader can miss the result: a file that the model reads
  becomes part of the call. The same applies to `docs/agent-install.md:18`.
- **Recommendation**: Add one sentence in both places: "Text that the model reads from a local
  file goes to OpenAI."

### [INFO] "rules files" can be read as instruction files

- **Category**: Maintainability
- **File**: `README.md:228`
- **Problem**: `--ignore-rules` skips the execution policy `.rules` files (help text of the
  command). A reader can think of `AGENTS.md`. The manual check 7 of `quickstart.md` for
  `AGENTS.md` has no result yet.
- **Wrong sentence**: "Your Codex `config.toml` and rules files are not loaded."
- **Corrected sentence**: "Your Codex `config.toml` and execution policy (`.rules`) files are
  not loaded."

### [INFO] An empty `llm.model` value cannot be stored

- **Category**: Correctness
- **File**: `README.md:206`
- **Problem**: The API rejects a text shorter than 1 character (`internal/api/settings.go:74`),
  and the reader replaces an empty value with `haiku` (`internal/carder/settings.go:128`). The result is the
  same (`codex-default`), so the statement is harmless. The same words are in
  `docs/design/card-prompt.md:221`.
- **Recommendation**: Remove "an empty value" from both lists, or keep it.

### [INFO] Two CHANGELOG lines describe the code, not the behavior

- **Category**: Maintainability
- **File**: `CHANGELOG.md:17`
- **Problem**: All five "Changed" items are true. Line 17 names an internal part. Line 23 says
  "that the provider reports", but a failed call reports nothing: the name comes from
  `carder.ModelName` (`batch.go:361`), and it changes only for `codex-cli`.
- **Wrong sentence** (line 17): "A change of an `llm.*` or `budget.*` setting applies at once.
  It wakes the card worker."
- **Corrected sentence**: "A change of an `llm.*` or `budget.*` setting applies at once, not
  after a wait of up to one minute."
- **Wrong sentence** (line 23): "A failed call records the model name that the provider
  reports, for example `codex-default`."
- **Corrected sentence**: "A failed call of `codex-cli` records the model name of that provider,
  for example `codex-default`."

### [INFO] `features.md` lists Codex as a planned source

- **Category**: Maintainability
- **File**: `docs/features.md:37`
- **Problem**: The Codex collector exists and is on by default. The text is older than this
  phase. Line 287 has the same error.
- **Wrong sentence** (line 37): "Git and Spec Kit files, Gmail, Notion, Codex, Cursor."
- **Corrected sentence**: "Git and Spec Kit files, Gmail, Notion, Cursor."
- **Wrong sentence** (line 287): "More sources: git and Spec Kit, Gmail and Notion, Codex and
  Cursor."
- **Corrected sentence**: "More sources: git and Spec Kit, Gmail and Notion, Cursor."

### [INFO] The PRD has no row for feature 043 in §5

- **Category**: Spec compliance
- **File**: `docs/prd.md:178`
- **Problem**: The feature table of §5 has rows for 042 and 044. The history line of version
  0.1.27 names feature 043, but §5 has no row and no input text for it. T018 asked only for
  FR-41, so the task is done.
- **Recommendation**: Add the row "| 043 | `043-codex-cli-provider` | M3 | FR-41 | 005 |" and
  one input line, or state in the history line that §5 stays as it is.

## Spec and task coverage

| Item | Result |
|---|---|
| US4 scenario 1 (destination for each provider in the README) | Done: `README.md:79` |
| US4 scenario 2 (`codex-cli` in the install guide, with the way to select it) | Done: `docs/agent-install.md:36` and `:126` |
| US4 scenario 3 ("no local provider" stays in Limitations) | Done: `README.md:313` |
| FR-016 (README, install guide, PRD name three providers) | Done |
| T016 | Done; see the 3 warnings for `README.md` |
| T017 | Done; see the warning for step 3 |
| T018 | Done; see the warning for `installation.md` |
| T019 | Done: `AGENTS.md:68` and `.claude/skills/memortex-review/SKILL.md:67` |

## Verdict

No CRITICAL finding. Correct the 5 warnings before the merge: they change what a reader
believes about the data destination and about the test status.

REVIEW_RESULT: critical=0 warning=5 info=11 report=specs/043-codex-cli-provider/reviews/phase-6-workflow-kit-review.md
