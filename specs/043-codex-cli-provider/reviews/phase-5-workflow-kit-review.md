# Code Review: Phase 5

**Date**: 2026-12-29
**Feature**: specs/043-codex-cli-provider
**Scope**: git diff 043-codex-cli-provider...HEAD (branch `phase/5-043-codex-cli-provider`, tasks T014 and T015)
**Files reviewed**: 7
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 2 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 1 |
| **Total** | **0** | **2** | **7** |

## How the review checked the change

- The review read the full diff, `codexcli.go`, the collector filter and the feature documents.
- It ran the four new tests of `internal/carder/codexcli` in the foreground. All four pass.
- It ran one probe test through `go test -overlay` from the scratch folder. The probe gave
  49 variable names to `commandEnv` and printed which names stay. No repository file changed.
- It read `codex exec --help` of the installed Codex to compare the options with the contract.
  It started no model call.
- It did not run `TestCodexProviderCallsAreNotCollected`, the full suite or `mise run check`.
  A full test run was active in the folder. The review read that test only.
- It did not break production code to prove that each test can fail. It reasoned from the code.

Probe result (names that the command still gets):

```text
GH_PAT NPM_AUTH NPM_CONFIG__AUTH DATABASE_URL REDIS_URL STRIPE_KEY ENCRYPTION_KEY SIGNING_KEY
KUBECONFIG PGPASSFILE MYSQL_PWD SSHPASS GPG_PASSPHRASE HTTPS_PROXY ALL_PROXY SSH_AUTH_SOCK
DOCKER_AUTH_CONFIG SENTRY_DSN JWT SESSION_COOKIE BEARER TWILIO_AUTH SLACK_WEBHOOK_URL
BASIC_AUTH COOKIE NETRC PGSERVICEFILE CODEX_GITHUB_TOKEN OPENAI_API_KEY CODEX_API_KEY
```

Names that the rule removes: `AWS_SESSION_TOKEN`, `PGPASSWORD`, `CLAUDE_CODE_OAUTH_TOKEN`,
`AZURE_OPENAI_API_KEY`, `GEMINI_API_KEY`, `HF_TOKEN`, `ANSIBLE_VAULT_PASSWORD_FILE`.

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The deny list lets common secret names pass

- **Category**: Security
- **File**: `internal/carder/codexcli/codexcli.go:236`
- **Problem**: The rule reads nine name parts only. The probe shows that many real secrets stay:
  `GH_PAT`, `NPM_AUTH`, `STRIPE_KEY`, `ENCRYPTION_KEY`, `SIGNING_KEY`, `MYSQL_PWD`, `SSHPASS`,
  `GPG_PASSPHRASE`, `DOCKER_AUTH_CONFIG`, `SESSION_COOKIE`, `JWT`, `SSH_AUTH_SOCK`. A password
  inside a value also stays: `DATABASE_URL`, `REDIS_URL`, `SENTRY_DSN`, `SLACK_WEBHOOK_URL`.
  The model can run a read command such as `printenv` in the read-only sandbox. A hostile text
  can ask it to put a value into the card. `carder/mapping.go` masks the answer by value
  pattern, so a plain password without a known pattern can reach a card. The comment says
  "without the variables of Claude", but only `ANTHROPIC_` names go; other `CLAUDE_` names stay.
  A deny list is acceptable here, for two reasons. FR-007 does not ask for a reduced
  environment, so this is an extra layer. An allow list is not safe: Codex needs variables that
  the daemon cannot list (login store over D-Bus on Linux, proxies, certificate files, Node
  version managers for the `.cmd` install). The list must still be wider.
- **Recommendation**: Add these rules. Each is low risk; no standard variable of Windows, macOS
  or Linux that Codex needs matches them.

  1. Replace `PASSWORD` and `PASSWD` with the part `PASS`. It also covers `PASSPHRASE`,
     `SSHPASS` and `PGPASSFILE`.
  2. Add the parts `AUTH`, `COOKIE`, `BEARER`, `JWT`, `DSN`, `WEBHOOK`. `AUTH` also removes
     `SSH_AUTH_SOCK` and `XAUTHORITY`; a card call does not need them.
  3. Add the name endings `_KEY`, `_KEYS`, `_PAT` and `_PWD`. Do not match `PWD` and `OLDPWD`.
  4. Add one value rule: remove a variable whose value holds a URL with a password
     (`scheme://user:password@host`). Keep the proxy variables (`HTTP_PROXY`, `HTTPS_PROXY`,
     `ALL_PROXY`, any letter case) as an exception, because Codex needs them to connect.
  5. Add the new names to the table of `TestCommandEnv`, and correct the comment about Claude.
  6. Update `contracts/codex-command.md` and research R14 with the new rule.

  Keep `OPENAI_` and `CODEX_` as they are: the login with `OPENAI_API_KEY` or `CODEX_API_KEY`
  needs them. No break of Codex was found in the current rule: `PATH`, `HOME`, `USERPROFILE`,
  `APPDATA`, `SystemRoot`, `ComSpec`, `CODEX_HOME`, proxies and certificate variables stay.
  The test seam is safe: the daemon reads `MEMORTEX_TEST_CODEX_COMMAND` itself, and the fake
  command reads `FAKECODEX_` names only. Letter case is handled (`strings.ToUpper`), and the
  Windows names that start with `=` stay.

### [WARNING] The `.cmd` path sends the instructions and the data as one text

- **Category**: Security
- **File**: `internal/carder/codexcli/codexcli.go:280`
- **Problem**: This code is from T011, not from this phase. The phase tests now state the rule
  for it, so the review rates it here. For a `.cmd` or `.bat` command, `promptOnStdin` puts the
  system prompt and the input on stdin with one empty line between them. Research R1 rejects
  exactly this form: "the model then cannot tell the instructions from the session text". On the
  direct path Codex wraps stdin in a `<stdin>` block (see `codex exec --help`). On the `.cmd`
  path only the `<meta>` and `<content>` tags of the input separate the two parts. The `.cmd`
  command is the usual npm install on Windows. The sandbox options are the same on both paths,
  so the model still cannot write or use the network. The risk is a wrong or hostile card text,
  not a change of the machine. `TestCallHostileInputStaysData` passes on this path because it
  checks only that the input is not in the arguments.
- **Recommendation**: In `promptOnStdin`, wrap the input the same way that Codex does on the
  direct path: system prompt, empty line, `<stdin>`, input, `</stdin>`. Add a check to the
  `cmd shim` case of `TestCallHostileInputStaysData` that the input is inside this block and the
  system prompt is before it. Update the `.cmd` section of `contracts/codex-command.md`.

### [INFO] `PWD` is not updated on Unix when `cmd.Env` is set

- **Category**: Correctness
- **File**: `internal/carder/codexcli/codexcli.go:141`
- **Problem**: Go sets `PWD` to `cmd.Dir` only when `cmd.Env` is nil. After this phase the
  command gets the `PWD` of the daemon, for example the folder where the user ran `memortex run`.
  Possible effect is small: Codex and most shells read the real working folder from the system
  and correct a wrong `PWD`. A tool that trusts `PWD` would see the folder of the daemon. The
  session working folder, which the collector skip rule reads, is not affected.
- **Recommendation**: Give the work folder to `commandEnv` and, when the OS is not Windows,
  remove the old `PWD` and `OLDPWD` entries and add `PWD=<absolute work folder>`. Add a case
  to `TestCommandEnv` for it. This restores the behavior that Go had before the change.

### [INFO] Possible gap: the read-only sandbox still lets the model read secret files

- **Category**: Security
- **File**: `internal/carder/codexcli/codexcli.go:218`
- **Problem**: Possible. The argument list matches `contracts/codex-command.md` exactly. No
  argument grants writes, approvals or network: the list is fixed, and only a checked model name
  and the system prompt are added. The read-only sandbox does not stop reads. The model can read
  `auth.json` in `CODEX_HOME`, `.env` files, `~/.aws/credentials` and SSH keys. So the reduced
  environment is one layer, not the full protection. Research R14 says the rule "is not
  complete" but does not name file reads.
- **Recommendation**: State this limit in research R14 and in the user document of Phase 6
  (data destination of `codex-cli`). No code change in this phase.

### [INFO] Possible gap in FR-008: global `AGENTS.md` and hooks of the user

- **Category**: Spec compliance
- **File**: `internal/carder/codexcli/codexcli.go:218`
- **Problem**: Possible; the review did not verify it, because that needs a real model call.
  The help text says `--ignore-user-config` skips `config.toml` only, and `--ignore-rules`
  skips execpolicy `.rules` files only. A global `AGENTS.md` in `CODEX_HOME` and user hooks are
  not named. FR-008 says a card call must not load the personal instructions of the user.
- **Recommendation**: Do one manual check call with a marker line in `CODEX_HOME/AGENTS.md`.
  Record the result in research R2. If the file loads, find an option that disables it.

### [INFO] The forbidden list of `TestCallSafetyArgs` misses newer options

- **Category**: Test quality
- **File**: `internal/carder/codexcli/codexcli_test.go:1028`
- **Problem**: The list follows T014. The installed Codex has more options that open access:
  `--approve-for-me`, `--add-dir`, `--trust`, `--enable`, `--dangerously-bypass-hook-trust`,
  `--profile` and `-p`, `--subagents`, `--read-memories`, `--cd` and `-C`, `--oss`, `--cloud`,
  `--remote`. A later change that adds one of them passes the test.
- **Recommendation**: Add these names to the list. Better: also compare the recorded arguments
  with the exact expected list for each request, so that any new option fails the test.

### [INFO] The file check in `TestCallHostileInputStaysData` cannot fail

- **Category**: Test quality
- **File**: `internal/carder/codexcli/codexcli_test.go:1091`
- **Problem**: The fake command never writes the asked file, and the comment says so. The other
  checks of the test are real: they fail when the input goes into an argument or the schema
  file. SC-003 (0 files written on a hostile set) has no automated proof; only the manual check
  call in research R2 covers it. This is correct for a suite that must not start a real model.
- **Recommendation**: Remove the `os.Stat` check or keep it with the comment. Add the hostile
  check call as a manual step to `quickstart.md`, so that SC-003 has a repeatable check.

### [INFO] Weak stdin check and fixed time limits in the collection test

- **Category**: Test quality
- **File**: `internal/app/codex_provider_e2e_test.go:1049`
- **Problem**: The test is sound in the main points. The control session is a real control: it
  has another working folder and must give a card, so the collector and the carder really run.
  Without the skip rule the daemon sessions become `pending`, get cards, and the test fails.
  The recorded work folder check covers the second part of T015. The test starts only the fake
  command. Two weak points: (1) `stdin.txt` holds only the last call of the fake command, so
  the check for the marker of a skipped session sees one call; the card count covers the rule
  anyway. (2) `runDaemonUntil` has a fixed limit of 30 s (line 953) and the test runs the
  daemon two times; a loaded machine can pass this limit. The comment at the first run says a
  collected segment does not wake an idle carder; possible product delay, not checked here.
- **Recommendation**: Make the fake command append each stdin to the record, or drop the stdin
  check. Scale the 30 s limit with `MEMORTEX_PERF_SLACK` as the speed tests do.

### [INFO] A skipped session keeps its text in the database

- **Category**: Stack rules
- **File**: `internal/collector/claudecode/build.go:95`
- **Problem**: Behavior that existed before this feature; this phase does not change the file.
  A session in the LLM working folder is stored as a segment with status `skipped`, reason
  `excluded` and its redacted text. The review found no reader that gives this text to search,
  MCP or the sync export: they read cards, and a skipped segment has no card. The text stays in
  the database file. For `codex-cli` the case is rare, because `--ephemeral` writes no session
  file; the skip rule is the second protection only. On a path through a symbolic link the
  recorded folder can differ from the configured one, and the rule then does not match.
- **Recommendation**: No change in this feature. Add a backlog issue: store no text for a
  segment with the reason `excluded`.

## Positives

- `commandEnv` returns a non-nil list, and a test checks it; a nil list would give the full
  environment.
- `TestCallReducedEnvironment` goes through the real `Call` on both start paths and fails when
  the `cmd.Env` line is removed.
- The collection test uses the real daemon path with a control session and a second form of the
  folder on Windows (upper case, forward slashes).
- The contract, the data model and research R14 describe the new rule, and R14 says plainly
  that the rule is not complete.
- No test starts a real `codex` or uses a fixed port; temp folders are short.

REVIEW_RESULT: critical=0 warning=2 info=7 report=specs/043-codex-cli-provider/reviews/phase-5-workflow-kit-review.md
