# Code Review: Phase 1

**Date**: 2026-12-29
**Feature**: specs/tiny/261229-llm-provider-config-key
**Scope**: git diff feat/llm-provider-config-key...HEAD
**Files reviewed**: 18
**Rules loaded**: memortex-review
**Rules not loaded**: none

The review read the code and the tests. It did not run the tests: the full test suite ran in
another process at the same time.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 3 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Answers to the four focus questions

### 1. Can text go to another provider before the config value is applied?

No path was found.

- `runDaemonWith` is the only daemon entry. `runCommand` (`internal/app/run.go:274`) and
  `StartEmbedded` (`internal/app/embedded.go:270`) both call it.
- `applyConfigProvider` runs at `internal/app/run.go:494`. Before it, the daemon only takes the
  lock, opens the log, writes the config template, opens the store and runs the team-only check.
  None of these steps builds a provider.
- The module start hooks (`hooks.host.Prepare`, `run.go:527`), the contradiction runner
  (`run.go:578`), the collectors (`run.go:626`), the carder (`run.go:641`) and the module jobs
  (`run.go:696`) all start after line 494.
- The carder and the contradiction check read `llm.provider` again on each pass
  (`internal/carder/carder.go:134`), so they see the applied value on the first pass.
- Embedded mode resolves the same config file (`resolveEmbedded`), so it applies the key too.
- `backfill`, the exchange CLI, `mcp` and the `ext` API build no provider. The only provider
  call outside the daemon is `doctor --llm` (`internal/app/doctor_cli.go:123`).
- A database that another command created first has `claude-cli` and no marker. The daemon then
  applies the config value. This is the reason for the marker rule, and it works.
- The marker key is not in the settings registry (`internal/api/settings.go`), so
  `PATCH /settings` cannot write it and `GET /settings` does not show it.

### 2. `doctorLLMSettings`

- No case tests a provider that the next daemon start does not use. An unreadable database and
  a database of another schema version fail closed and start no provider command.
- The failure for another schema version is acceptable. The message is not clear: see the first
  WARNING.
- One edge case stays: see the INFO finding about a missing or bad `llm.provider` row.

### 3. Documents

`README.md`, `docs/agent-install.md`, `docs/installation.md`, `CHANGELOG.md`,
`examples/config/full.toml` and `internal/config/template.toml` state what the code does. The
quoted error text in `README.md` is equal to `errDoctorSettings`. The status line in
`docs/agent-install.md` is equal to the line that the end-to-end test checks. Three small gaps
are INFO findings.

### 4. Do the tests fail when the wiring is removed?

- Without the call in `run.go`: yes. `TestLLMProviderConfigFirstCardUsesConfigKey` then gets the
  state `not_ready` (the `claude` command is missing) and fails. The three other daemon tests
  fail on `assertProviderSettings`.
- Without `cfg.LLMProvider = file.LLMProvider` in `Resolve`: yes, `TestLLMProvider` fails.
- Without the config rule in `doctorLLMSettings`: yes, the doctor tests fail on the provider
  name or on the fake `codex` record.
- A wrong order of the call in `run.go` is not caught for sure: see the third WARNING.

## Findings

### [WARNING] The doctor message for an unreadable database gives no cause and a wrong hint

- **Category**: Correctness
- **File**: `internal/app/doctor_cli.go:137`
- **Problem**: `errDoctorSettings` is one fixed text for every open or read failure. The check
  in `internal/doctor/checks.go:411` prints it as `the LLM provider call failed: cannot read the
  settings database; the llm check did not run`, with the hint `check the provider settings and
  the credentials`. The text says that a call failed and also that the check did not run. The
  hint is wrong for this case. A user reaches the case in normal use: after an update with a new
  migration, `doctor --llm` runs before the new daemon starts, and `openReadOnly` returns
  `SchemaMismatchError` (`internal/store/store.go:395`). The user does not learn the cause or
  the next step.
- **Recommendation**: Keep the fail-closed behavior. Give the schema case its own fixed text
  with the next step, for example `the database has another schema version; start the daemon
  one time with this program, then run the check again` (test with
  `errors.Is(err, store.ErrSchemaMismatch)`). Do not print the version number or a database
  value. Return a result that does not get the prefix `the LLM provider call failed` and the
  credentials hint. Update the sentence in `README.md` and `docs/agent-install.md`.

### [WARNING] No test for a database of another schema version

- **Category**: Test quality
- **File**: `internal/app/codex_provider_only_test.go:359`
- **Problem**: `TestDoctorLLMUnreadableDatabaseTestsNoProvider` uses only a file that is not a
  database. `README.md` names a database of another schema version as the example of this
  failure. No test covers that case. `AGENTS.md` asks for a test for each behavior that the user
  guide describes. If `openReadOnly` later accepts an older schema, `doctor --llm` reads the
  settings of an old database and no test shows the change.
- **Recommendation**: Add one case: create the database, set `PRAGMA user_version` to another
  number with a raw connection, run the check. Assert the failure text, no `codex` start, no
  `claude` start and an unchanged file.

### [WARNING] No test fails for sure when the apply step moves after the LLM consumers

- **Category**: Test quality
- **File**: `internal/app/llm_provider_config_test.go:160`
- **Problem**: Requirement 3 says that the daemon applies the value before a collector, the
  carder or the contradiction check starts. `TestLLMProviderConfigFirstCardUsesConfigKey` uses
  a `claude` command that does not exist. A first carder pass with `claude-cli` then writes no
  `llm_calls` row and starts no program, so the assertion `other == 0` also holds for the wrong
  order. The test fails only if its 20 ms poll reads the short `not_ready` state. A move of the
  call below the module start hooks is not seen at all. This order is the privacy property of
  the change.
- **Recommendation**: In this test, use `recordFakeClaude` (a `claude` command that works and
  records each start) and assert `assertClaudeNotStarted` after the card. A wrong order then
  starts `claude` with the pending segment and the test fails. Optional: add a test with the
  `beforeStart` hook of `runHooks` that reads `llm.provider` and expects the config value.

### [INFO] The documents do not describe two cases of the marker rule

- **Category**: Spec compliance
- **File**: `internal/app/llm_provider_config.go:28`
- **Problem**: The code follows requirements 3 and 4, but two results can surprise a user.
  (a) The daemon keeps the marker when the user removes the key. If the user removes
  `provider = "codex-cli"`, selects `claude-cli` in the panel and later adds the same line
  again, the daemon does not apply it. The config then names `codex-cli` and the text goes to
  `claude-cli`. (b) The first time the key appears on an existing install, it replaces an
  earlier choice from the panel. `README.md` and `internal/config/template.toml:54` say only
  "each new value one time" and "a later change stays". The template example
  `# provider = "claude-cli"` makes case (b) easy to reach.
- **Recommendation**: Add one sentence for each case to `README.md` and to the template
  comment. Tell the user to check the `provider:` line of `memortex status` after a change of
  the key. A possible code change for case (a) is a human decision: delete the marker at the
  start when the key is not set.

### [INFO] A missing or bad `llm.provider` row gives `claude-cli` without a failure

- **Category**: Correctness
- **File**: `internal/app/doctor_cli.go:168`
- **Problem**: Possible edge case. `doctorLLMSettings` checks only the read error of
  `llm.provider`. When the row is missing or holds a value that is not allowed (a database that
  someone edited by hand), `carder.ReadSettings` returns the default `claude-cli`. With a marker
  that is equal to the config key, the daemon and the doctor then both use `claude-cli` while
  the config names another provider. The doctor still tests the provider of the next start, so
  requirement 6 holds. The fallback is older than this change.
- **Recommendation**: Optional. In `applyConfigProvider`, also treat a missing or not allowed
  `llm.provider` value as pending when the config key is set.

### [INFO] `TestDoctorLLMBeforeFirstStartUsesDefaultModel` cannot fail on a broken read

- **Category**: Test quality
- **File**: `internal/app/codex_provider_only_test.go:269`
- **Problem**: The test expects the model `haiku`. `carder.ReadSettings` also returns `haiku`
  when it cannot read the setting. So the assertion holds even if the in-memory database of
  `doctorFirstStartSettings` has no settings rows.
- **Recommendation**: Optional. Also assert that the run logs no `carder setting missing`
  warning, or compare the result with the settings of a new database file.

### [INFO] The provider list exists in three places without a drift test

- **Category**: Maintainability
- **File**: `internal/config/config.go:477`
- **Problem**: The allowed provider names are in `applyLLMKeys` and `llmProviders`
  (`internal/config`), in `ReadSettings` (`internal/carder/settings.go:63`) and in the settings
  registry (`internal/api/settings.go`). The comment says that the lists must stay equal. No
  test checks the config list. A fourth provider that the carder accepts would be a config load
  error.
- **Recommendation**: Add the config key to the existing settings drift test in
  `internal/app`: load a config with each value of the registry entry `llm.provider` and expect
  no error.

### [INFO] Old wording in the spec files

- **Category**: Spec compliance
- **File**: `specs/tiny/261229-llm-provider-config-key/tasks.md:11`
- **Problem**: Task T005 still says "first value only, a stored value wins". The "What" part
  and the Context table of `spec.md`, and the Files table of `plan.md` (line 28), still say
  "write the first value". Requirements 3 and 4 now define the marker rule, and `README.md`
  follows the marker rule. The documents for users are correct.
- **Recommendation**: Change these lines to the marker rule so that the spec folder does not
  contradict itself.

### [INFO] The troubleshooting step still says "the selected provider"

- **Category**: Spec compliance
- **File**: `docs/installation.md:351`
- **Problem**: The step "No cards appear" says that `doctor --llm` tests the selected provider.
  The command now tests the provider of the next daemon start. With a changed config key and a
  daemon that still runs, this is not the provider that the daemon uses now.
- **Recommendation**: Use the same sentence as `README.md`: "It tests the provider that the next
  daemon start will use."

## Positives

- The marker rule and the doctor rule share one function, `configProviderPending`. The daemon
  and the doctor cannot differ.
- The provider and the marker go into the database in one transaction. A test proves the
  rollback and the stopped start.
- The doctor fails closed and opens the database read-only. Tests prove that it starts no
  provider command, creates no database and does not change the file.
- The new error and log messages hold only the key name and the provider name from the config.
  No database value and no collected text appears (requirement 7).
- The end-to-end test goes through the real path: run command, carder, store and `status`.
- The config key has tests for each allowed value, a wrong value, an empty value and an unknown
  key. The template key list is updated.

REVIEW_RESULT: critical=0 warning=3 info=6 report=specs/tiny/261229-llm-provider-config-key/reviews/phase-1-workflow-kit-review.md
