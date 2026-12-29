# Code Review: Phase 3

**Date**: 2026-12-28
**Feature**: specs/043-codex-cli-provider
**Scope**: git diff 043-codex-cli-provider...HEAD (branch `phase/3-043-codex-cli-provider`, tasks T007…T011)
**Files reviewed**: 23
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 2 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 2 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 1 | 0 |
| **Total** | **0** | **5** | **6** |

## How the review was done

- The full diff was read, with `spec.md`, `plan.md`, `research.md`, `data-model.md`, `tasks.md`,
  `contracts/codex-command.md` and `contracts/settings.md`.
- These unchanged files were read for the callers: `internal/carder/batch.go`, `carder.go`,
  `select.go`, `mapping.go`, `cliproc.go`, `internal/contradict/detector.go`,
  `internal/app/doctor_cli.go`, `embedded.go`, `run.go` and `status.go`.
- `go test ./internal/carder/codexcli/ -count=1` passes. `go test ./internal/app/ -run
  TestCodexProvider` passes (3 tests). The full suite was not run (it runs in another process).
- Probe tests ran through `go test -overlay` from a scratch folder. No project file was changed.
  A finding that a probe confirmed says "confirmed by a probe".
- Commit order is test-first: T007 and T008 (tests) come before T009 and T010 (code).

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A failed or limited codex-cli call stores the model `haiku`

- **Category**: Spec compliance
- **File**: `internal/carder/batch.go:333` (also `internal/contradict/detector.go:241`,
  `internal/carder/carder.go:212`, `261`, `330`, `363`, `internal/carder/batch.go:280`)
- **Problem**: `mapResponse` (`internal/carder/codexcli/codexcli.go:224`) sets `codex-default`
  only for a good call. For an error or a limit the carder calls `llmCall` with an empty
  `Response` (`batch.go:189`), so the row gets the raw setting `llm.model`. Confirmed by a probe
  with `limit.jsonl` and the default settings: `llm_calls` holds `provider = codex-cli`,
  `model = haiku`, and `carder_state` holds `codex-cli` / `haiku`. FR-011 says that the provider
  never uses a model name of another provider, and `data-model.md` says that `llm_calls.model` is
  "the requested Codex model, or `codex-default`". The rows of one provider then show two model
  names (`codex-default` for good calls, `haiku` for failed calls). `memortex status` prints
  `provider: codex-cli / haiku` in each state. `contracts/settings.md` shows this line, so the
  status text is a documented choice, but it tells the user that Codex runs Haiku. This is not
  data loss and it does not change the queue, so it is not critical.
- **Recommendation**: Add one optional interface in `internal/carder`, for example
  `ModelNamer { ModelName(setting string) string }`, and one helper that returns
  `ModelName(set.Model)` for such a provider and `set.Model` for each other provider. Implement
  it in `codexcli` with `codexModel` plus the `codex-default` fallback. Use the helper in the
  fallback of `llmCall`, in `callRow` of the contradiction check and in the five `CarderState`
  writes. Change the status example in `contracts/settings.md` to `codex-cli / codex-default`.
  Add the model to the checks of `TestCodexProviderLimitPausesQueue`. The old providers keep
  their values, so FR-017 holds.

### [WARNING] On Unix the child processes of the codex command are not stopped

- **Category**: Spec compliance
- **File**: `internal/carder/codexcli/codexcli.go:117` (`internal/carder/cliproc.go:69`)
- **Problem**: FR-015 and `contracts/codex-command.md` say that the provider stops the command
  and its child processes. `carder.KillTree` stops the tree only on Windows (`taskkill /T`). On
  Linux and macOS it calls `cmd.Process.Kill()` for one process, and the command does not start
  in its own process group. When `codex` is a launcher script that starts the real program (a
  possible layout of a package manager install), the real program runs on after a timeout or a
  daemon stop and can use the login of the user until it ends. `WaitDelay` frees the pipes, so
  the daemon does not hang, but the process stays. A probe confirmed that the tree stop works on
  Windows (a child `ping` of a `.cmd` command was gone after the timeout).
- **Recommendation**: On Unix start the command with `SysProcAttr{Setpgid: true}` and send the
  kill to the group (`syscall.Kill(-pid, SIGKILL)`) in `KillTree`, in files with build tags.
  `internal/platform/process_other.go` already has this kind of code. Add a test with a command
  that starts a child and check that the child is gone.

### [WARNING] On Windows a `codex.cmd` command gets a broken system prompt

- **Category**: Correctness
- **File**: `internal/carder/codexcli/codexcli.go:196` (`internal/app/carder.go:102`)
- **Problem**: The system prompt is one command argument of about 4,000 characters and many
  lines. `exec.LookPath("codex")` also finds `codex.cmd` (a script shim, a possible layout of an
  npm install on Windows). Windows runs a `.cmd` file through `cmd.exe`, and `cmd.exe` ends the
  command line at the first line end. Confirmed by a probe: with a `.cmd` file as the command, a
  one-line prompt arrives complete, and a two-line prompt breaks the command line (the script did
  not get its arguments). `Ready` passes for such a command. The call then fails with an unclear
  error, or it runs with only the first line of the instructions. `research.md` R9 checked only
  `codex.exe`.
- **Recommendation**: The smallest fix: when the found command ends with `.cmd` or `.bat`,
  `Ready` returns not ready with a fixed reason (for example "codex command is a script; install
  codex.exe"), and a test covers it. A larger fix sends the instructions on stdin. Add this case
  to the manual check T022.

### [WARNING] `TestDoctorLLMBuildsCodexProvider` passes without the codex-cli factory

- **Category**: Test quality
- **File**: `internal/app/doctor_cli_test.go:313`
- **Problem**: The test expects the text "provider codex-cli is not ready". An unknown provider
  gives the same text, because `carder.NewProvider` returns a not ready provider with the asked
  name (`internal/carder/select.go:53`). Confirmed by a probe: with the `"codex-cli"` entry
  removed from `providerDeps`, this test still passes (only
  `TestCarderSelectsProviderFromSettings/codex-cli` fails). So the test does not prove that
  `doctor --llm` builds the provider.
- **Recommendation**: Check the reason too: the error must contain "codex command not found".

### [WARNING] `doctor --llm` does not use the test command, and one guard has no reader

- **Category**: Stack rules (wiring)
- **File**: `internal/app/doctor_cli.go:104` (`internal/app/embedded.go:208`, `261`)
- **Problem**: `doctorLLM` calls `providerDeps(env.Config, "", "", …)`. It does not read
  `MEMORTEX_TEST_CODEX_COMMAND`. Only `runCommand` reads this variable (`run.go:258`). So the new
  `codexCommandEnv` case of `embeddedEnv` has no reader on the CLI path:
  `TestEmbeddedEnvHidesRealCodex` checks a value that no code uses. A `doctor --llm` call from an
  embedded daemon or from a subprocess test with `llm.provider = codex-cli` starts the real
  `codex` from PATH. Inside the package `internal/app` only the `TestMain` variable prevents
  this. The line `codexCommand: missingCodexCommand` in `StartEmbedded` (`embedded.go:261`) also
  has no test that fails without it. The Claude command has the same gap from before this
  feature. No test of this phase starts the real `codex`: each daemon test that selects
  `codex-cli` sets the fake command or the missing command.
- **Recommendation**: In T013 give `doctorLLM` the commands from `env.Getenv(claudeCommandEnv)`
  and `env.Getenv(codexCommandEnv)`. Add one test that starts an embedded daemon with
  `llm.provider = codex-cli` and expects `not_ready — codex command not found`, and one
  `doctor --llm` test through `embeddedEnv`.

### [INFO] The timeout test does not prove that the process tree is stopped

- **Category**: Test quality
- **File**: `internal/carder/codexcli/codexcli_test.go:518`
- **Problem**: `TestCallTimeoutKillsProcess` checks the error kind and that the call ends in less
  than 10 seconds. Without the line `cmd.Cancel = …` Go still kills the direct process, and
  `WaitDelay` ends the wait after 2 seconds. So the test passes without `carder.KillTree`. The
  fake command starts no child.
- **Recommendation**: Add a helper mode that starts a child and sleeps. After the timeout check
  that the child process is gone (the `child.pid` pattern of `TestCallChildHoldsOutput`).

### [INFO] `ErrWaitDelay` as success is safe, but the other process runs on

- **Category**: Correctness
- **File**: `internal/carder/codexcli/codexcli.go:137`
- **Problem**: `Wait` returns `ErrWaitDelay` only when the command itself ended with code 0. The
  command wrote all its output before it ended, `Wait` returns after the copy goroutines end, and
  `mapResponse` still needs an answer. So no part answer becomes a card, and there is no
  goroutine, pipe or zombie leak. One possible effect stays: the process that holds the pipe is
  not stopped, because `Cancel` runs only for a timeout, a stop or the output limit.
- **Recommendation**: No change is necessary. Optional: call `carder.KillTree` in this branch on
  Windows, where the tree is still known.

### [INFO] Possible session text in the `exit` error through stderr

- **Category**: Security
- **File**: `internal/carder/codexcli/codexcli.go:249`
- **Problem**: `exitError` puts the first 500 characters of stderr into `SafeMsg` after
  `carder.SafeText`. The text goes to `llm_calls.error`, to the carder state and to the log.
  `SafeText` masks secrets, and stdin is already masked, so no secret leaks. But FR-014 also
  forbids session text, and `providerText` (`events.go`) has a shape guard for event messages
  (one line, no `<stdin>`, `<meta>` or `<content>` marker) that stderr does not get. If a codex
  version prints a part of the prompt to stderr before a failed exit, that part is stored.
- **Recommendation**: Use the same guard for stderr: keep the first line only, and use the text
  "codex exited with code N" alone when the line holds an input marker.

### [INFO] The cost of a codex-cli call is a Haiku-price estimate without a mark

- **Category**: Spec compliance
- **File**: `internal/carder/mapping.go:115` (`internal/app/status.go:1348`)
- **Problem**: `CostReported` is false and `CostUSD` is 0, so `CallCost` uses
  `llm.price_in_usd_per_mtok` and `llm.price_out_usd_per_mtok`. The defaults 0.10 and 0.50 are
  the Haiku list price of feature 005 (`specs/005-card-generation/research.md:127`), not a price
  of a Codex model. `ok.jsonl` (11,941 and 208 tokens) gives about $0.0013. The daily money limit
  sums these values, so FR-005 holds: with the defaults the limit of $1.00 is about 770 calls,
  and the card limit stops the day first. A failed or limited call has 0 tokens and costs $0.
  `status` prints `today: N cards, $0.0013, …` with no sign that the money is an estimate, and a
  ChatGPT login pays no money for each call. `research.md` R6 and `plan.md` name the estimate;
  the user documents are Phase 6 (T016). No end-to-end test covers the money limit with an
  estimated cost; `TestCodexProviderDailyLimits` covers the card limit only.
- **Recommendation**: Keep the code. In T016 say that the money of `codex-cli` is an estimate
  from tokens with prices that the user can change. Optional: add a money-limit case to
  `TestCodexProviderDailyLimits`.

### [INFO] The contract shows `--output-schema` as fixed; the no-schema path has no caller

- **Category**: Spec compliance
- **File**: `internal/carder/codexcli/codexcli.go:170`
- **Problem**: `prepare` and `buildArgs` omit `--output-schema` for an empty schema.
  `data-model.md` says so, but the command block of `contracts/codex-command.md` still shows the
  option without brackets. No production caller sends an empty schema: the carder, the
  contradiction check and `doctor --llm` (`doctorLLMSchema`) all send one. The `doctor` call
  differs by the empty system prompt (no prompt argument), and
  `TestCallEmptySystemGivesNoPrompt` covers that. The other arguments and their order match the
  contract, and the model rule matches `contracts/settings.md`.
- **Recommendation**: Write `[--output-schema <schema file>]` in the contract.

### [INFO] Possible: the codex command gets the full environment of the daemon

- **Category**: Security
- **File**: `internal/carder/codexcli/codexcli.go:110`
- **Problem**: `cmd.Env` is not set, so the command gets each variable of the daemon, for example
  `ANTHROPIC_API_KEY`. The read-only sandbox forbids writes, but a command of the model can read
  files and variables. A hostile session text could ask for them, and the answer could put them
  into a card. This belongs to User Story 3 (Phase 5), not to this phase.
- **Recommendation**: In Phase 5 decide on a reduced environment (keep `PATH`, the home and
  `CODEX_HOME` variables) and add the case to the hostile-input test.

## Positives

- Wiring: one function (`runHooks.providerDeps`) builds the factories for the carder and for the
  contradiction check, so the two cannot differ. `doctor --llm` uses the same factory map.
  `status` reads only the stored state. Nothing is implemented but not called, except the
  no-schema path.
- `TestCarderSelectsProviderFromSettings/codex-cli` fails when the factory entry is absent
  (confirmed by a probe), and the end-to-end tests go through `runCommand`, the environment
  variable, the store and `llm_calls`.
- Process code: a context check before the start, one `Wait` for each started process, a total
  stdout limit that stops the command (`TestCallOutputTooLarge` fails without it), a stderr cap
  that does not block the command, and `WaitDelay` against a held pipe.
- Message safety: each error text is fixed or goes through `carder.SafeText`; the package writes
  no log; the limit test checks the state reason, `llm_calls.error`, the log and stderr for the
  event text and the segment text.
- The schema file fallback (`renameNew`) is safe. It renames only when nothing is at the path. A
  rename that replaces a file of another process replaces equal bytes, because the name comes
  from the content. A reader on Unix keeps its open file; on Windows the rename fails and the
  second check accepts the file. Three tests cover the fallback.
- The argument list is exactly the list of `contracts/codex-command.md`; the test compares the
  full list in order, with a working folder that has a space in its name.
- Tests use a short temp folder, a fake command, no fixed port, and a fixed zone for the budget
  day. The daemon tests set both test command variables.

REVIEW_RESULT: critical=0 warning=5 info=6 report=specs/043-codex-cli-provider/reviews/phase-3-workflow-kit-review.md
