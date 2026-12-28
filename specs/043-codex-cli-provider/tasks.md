# Tasks: Codex CLI provider for cards

**Input**: Design documents from `specs/043-codex-cli-provider/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (codex-command.md,
settings.md), quickstart.md

**Tests**: Required. Constitution VI makes the schema copy, the output reader and the error
mapping test-first. Write each test task before its implementation task and see it fail.

**Old providers guard (FR-017)**: `claude-cli` and `anthropic-api` behave as before. No task
changes an expected result of their tests.

**Database guard**: No migration. No task changes a table.

**Test safety**: No test starts the real `codex` command or a real LLM. Provider tests use the
fake program `internal/carder/codexcli/testdata/fakecodex`. Daemon tests set
`MEMORTEX_TEST_CODEX_COMMAND` and `MEMORTEX_TEST_CLAUDE_COMMAND` to a missing command. Use
`127.0.0.1:0` for ports and a short temp folder (`os.MkdirTemp("", "kb")`).

**Message safety (FR-014)**: No error message, log line or status text holds stdin, stdout or
the answer text. Text from the command passes through `pkg/redact` and a 500 character limit.

**Organization**: Tasks are grouped by user story (spec.md US1…US4). Every task ends with
`mise exec -- golangci-lint run ./<changed packages>/...` with no finding.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: The task can run in parallel (different files, no open dependency)
- **[Story]**: The user story of the task (US1…US4)

---

## Phase 1: Setup

**Purpose**: The shared process helpers and the fake command

- [x] T001 Move the helpers `killTree`, `safeText`, `safeToken` and `isLimitText` from `internal/carder/claudecli/claudecli.go` to the new file `internal/carder/cliproc.go` as the exported functions `KillTree(ctx, cmd)`, `SafeText(s)`, `SafeToken(s)` and `IsLimitText(s)` with the constant `MaxSafeMsg = 500` (research R11). Change `claudecli.go` to call them. Add `internal/carder/cliproc_test.go` with table tests: `SafeText` masks a seeded secret and cuts to 500 characters; `SafeToken` keeps `error_max_turns` and drops a text with a space; `IsLimitText` is true for "usage limit", "rate limit", "hit your limit" and "limit reached". All tests of `internal/carder/claudecli` must pass with no change of their expected results
- [x] T002 [P] Create the fake command `internal/carder/codexcli/testdata/fakecodex/main.go` after the model of `internal/carder/claudecli/testdata/fakeclaude`: it prints the file named by `FAKECODEX_OUT` to stdout, writes `args.json`, `stdin.txt`, `cwd.txt` and a copy of the file after `--output-schema` (as `schema.json`) to the folder named by `FAKECODEX_RECORD`, prints `FAKECODEX_STDERR` to stderr, sleeps for `FAKECODEX_SLEEP` and exits with the code `FAKECODEX_EXIT`. Add the event fixtures of `contracts/codex-command.md` in `internal/carder/codexcli/testdata/`: `ok.jsonl` (thread.started, turn.started, one `agent_message` item, turn.completed with `input_tokens` 11941 and `output_tokens` 208), `ok_with_nulls.jsonl`, `warning_then_ok.jsonl`, `limit.jsonl`, `auth.jsonl`, `schema_error.jsonl`, `provider_error.jsonl`, `garbage_lines.jsonl` (lines that are not JSON and unknown event types around a good answer) and `empty.jsonl`. Add a `doc.go` for the package `codexcli` so that the folder builds

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: The strict schema copy and the event reader (research R4, R5, R7). All stories need them.

- [x] T003 Write table tests in `internal/carder/codexcli/schema_test.go` (with stubs in `internal/carder/codexcli/schema.go`) for `strictSchema(schema []byte) ([]byte, optionalKeys, error)` and `dropNulls(answer string, keys optionalKeys) string`: `$schema` and `$id` are removed; each optional property is added to `required` and gets `null` in its type; a property that is already required does not change; nested objects under `$defs`, `properties` and `items` are handled; the embedded card schema (`internal/carder/schema`) gives a copy where `skip_reason` and `project_hint` are required and nullable; a schema that is not a JSON object is returned as it is; `dropNulls` removes `"skip_reason": null` and `"project_hint": null` but keeps a `null` of a key that is required in the original schema and keeps an answer that is not JSON as it is
- [x] T004 Implement `strictSchema` and `dropNulls` in `internal/carder/codexcli/schema.go` so that the tests of T003 pass. Add `schemaFile(workDir string, strict []byte) (string, error)`: it writes the copy to `<workDir>/codex-schema-<first 16 hex of sha256>.json` with mode 0600 when the file does not exist and returns the path (data-model.md "Files"); test it in `schema_test.go`
- [x] T005 Write table tests in `internal/carder/codexcli/events_test.go` (with stubs in `internal/carder/codexcli/events.go`) for `readEvents(stdout []byte) result`: one test per fixture of T002. Expected: `ok.jsonl` gives the answer text and tokens 11941 and 208; the last `agent_message` wins; a warning item is ignored; lines that are not JSON and unknown event types are ignored; `empty.jsonl` gives no answer and no error. Also test `mapEventError(msg string) error`: the words of research R7 give `*carder.LimitError` (retry in 1 hour), `CallError` kind `auth` with the fixed text "sign in to Codex: run codex login", kind `schema` with a fixed text, and kind `provider` with the redacted message cut to 500 characters; a message with a seeded secret does not show the secret
- [x] T006 Implement `readEvents` and `mapEventError` in `internal/carder/codexcli/events.go` so that the tests of T005 pass. Use `carder.IsLimitText` plus the extra words "try again in" for the limit; use `carder.SafeText` for the provider message

**Checkpoint**: The schema copy and the reader work. Nothing calls them yet.

---

## Phase 3: User Story 1 - Make cards with the Codex login (Priority: P1) 🎯 MVP

**Goal**: With `llm.provider = codex-cli` the daemon makes cards through the Codex command and
records the provider, the model and the tokens (FR-001…FR-006, FR-011, FR-015)

**Independent Test**: Set the provider to `codex-cli` with the fake command. One segment becomes a
card; `llm_calls` holds `codex-cli`, the tokens and an estimated cost.

### Tests for User Story 1

- [ ] T007 [US1] Write tests in `internal/carder/codexcli/codexcli_test.go` (with a stub `Provider` in `internal/carder/codexcli/codexcli.go`) after the model of `internal/carder/claudecli/claudecli_test.go` (`fakeCommand`, `setup`, `TestMain`): `Name()` is `codex-cli`; `Ready` gives an error that wraps `carder.ErrNotReady` with the reason "codex command not found" for a missing command; `Call` with `ok.jsonl` returns the answer text, `TokensIn` 11941, `TokensOut` 208, `CostReported` false and `CostUSD` 0; the recorded arguments are exactly those of `contracts/codex-command.md` in that order; stdin is the request input; the working folder is the work folder (use a folder name with a space); the recorded schema file is the strict copy; the model rule of `contracts/settings.md`: no `-m` and `Model = "codex-default"` for an empty model, `haiku`, `sonnet`, `opus` and `claude-haiku-4-5`, and `-m gpt-5-mini` with `Model = "gpt-5-mini"` for that value; an empty `System` gives no prompt argument; `ok_with_nulls.jsonl` gives an answer without the null keys; `limit.jsonl` gives `*carder.LimitError`; `empty.jsonl` gives kind `empty`; exit code 3 with no event gives kind `exit` with the code and the redacted stderr; stderr with "unexpected argument" gives kind `version`; `FAKECODEX_SLEEP` longer than the timeout gives kind `timeout` and the process is stopped; a cancelled context returns the context error
- [ ] T008 [US1] Write the end-to-end test `TestCodexProviderEndToEnd` in the new file `internal/app/codex_provider_e2e_test.go`, after the model of `TestSameBatchSameCardsThroughBothProviders` in `internal/app/carder_test.go`: build the fake command, set `llm.provider = codex-cli` in the settings, add one segment through the shared test helpers, run the daemon carder once and check that one card exists, that `llm_calls` has one row with `provider = 'codex-cli'`, `tokens_in > 0`, `tokens_out > 0`, `cost_reported = 0` and `cost_usd` equal to the estimate from the price settings, and that the recorded stdin does not hold a seeded secret of the segment. The test fails until T009 and T010 are done

### Implementation for User Story 1

- [ ] T009 [US1] Implement `internal/carder/codexcli/codexcli.go`: the type `Provider{command, workDir}`, `New(command, workDir string) *Provider`, `Name`, `Ready` (`exec.LookPath`), `buildArgs(req, schemaPath)`, `codexModel(model string) string` (research R8) and `Call`: create the work folder, write the strict schema file, run the command with `exec.CommandContext`, stdin = `req.Input`, `cmd.Dir = workDir`, `cmd.Cancel = carder.KillTree`, a `WaitDelay` of 2 seconds, the timeout of the request, then `readEvents`, `mapEventError`, `dropNulls` and the mapping of data-model.md "Call result" and "Failures". End the file with `var _ carder.Provider = (*Provider)(nil)`. The tests of T007 pass
- [ ] T010 [US1] Wire the provider. In `internal/carder/settings.go` add `"codex-cli"` to the provider enum. In `internal/api/settings.go` add `"codex-cli"` to `Values` of the key `llm.provider` in the same task, because `internal/app/settings_drift_test.go` fails when the two lists differ; update the value lists in `internal/api/settings_test.go` and the goldens `internal/panel/testdata/api/settings_all_keys.json` and `internal/panel/testdata/settings-groups.golden`. In `internal/app/carder.go` add the variable `codexCommand = "codex"`, a function `newCodexProvider(cfg, testCommand)` and the entry `"codex-cli"` in the factory map of `providerDeps`; pass the test command through the same path as the Claude test command. In `internal/app/run.go` add the constant `codexCommandEnv = "MEMORTEX_TEST_CODEX_COMMAND"` and the hook field; in `internal/app/embedded.go` pass the variable through next to `claudeCommandEnv`. In `internal/app/main_test.go` and `cmd/memortex/main_test.go` set the variable to a missing command, as for the Claude variable. Update the comment of `Provider.Name` in `internal/carder/provider.go`. Extend `TestCarderSelectsProviderFromSettings` in `internal/app/carder_test.go` and the table of `internal/carder/select_test.go` with `codex-cli`. The test of T008 passes
- [ ] T011 [US1] Add the test `TestCodexProviderLimitPausesQueue` to `internal/app/codex_provider_e2e_test.go`: with the fixture `limit.jsonl` the carder state becomes paused by the limit, the segment stays pending and is not marked failed (FR-006). Add `TestCodexProviderDailyLimits`: with a daily card limit of 1 and two segments, one card is made and the second segment waits (FR-003, acceptance scenario 5)

**Checkpoint**: A Codex user gets cards. The settings accept the value.

---

## Phase 4: User Story 2 - Select the provider and see its state (Priority: P1)

**Goal**: The settings list `codex-cli`; `status` and `doctor --llm` name the provider and its
problem (FR-010, FR-012, FR-013)

**Independent Test**: Select `codex-cli` through `PATCH /settings` with a missing command.
`status` shows `not_ready — codex command not found`; `doctor --llm` names `codex-cli`.

- [ ] T012 [US2] Add cases to `internal/api/settings_test.go`: `GET /settings` lists the values `claude-cli`, `anthropic-api`, `codex-cli` for `llm.provider`; `PATCH /settings` with `codex-cli` is accepted and stored; `PATCH /settings` with `codex` answers with the error text `must be one of: claude-cli, anthropic-api, codex-cli` and stores nothing. Add a panel test in `internal/panel` that the settings page offers `codex-cli` as an option of the provider field, after the model of the existing settings page tests
- [ ] T013 [US2] Add tests to `internal/app/codex_provider_e2e_test.go`: `TestCodexProviderNotReady` (the provider is `codex-cli`, the command is missing: the status text has `carder:` with `not_ready — codex command not found` and `provider:` with `codex-cli`, the segment stays pending and no row is marked failed) and `TestCodexProviderAppliesWithoutRestart` (the daemon runs with `claude-cli` and a missing Claude command; the setting changes to `codex-cli` through the API; the next carder run uses the fake Codex command and makes the card). Add to `internal/app/doctor_cli_test.go`, after the model of the existing `--llm` tests: with `codex-cli` and a missing command the report names `codex-cli` and "codex command not found"; with the fake command and `ok.jsonl` the LLM check passes; with `auth.jsonl` the message has "sign in to Codex" and no input text. If `doctorLLM` cannot take a test command, add the same test seam that the Claude provider uses

**Checkpoint**: User Stories 1 and 2 work: a user can select the provider and see why it does not work.

---

## Phase 5: User Story 3 - The card call cannot change the machine and makes no new history (Priority: P1)

**Goal**: The call options forbid writes, tools and saved sessions; the collector skips daemon
sessions (FR-007, FR-008, FR-009)

**Independent Test**: The recorded arguments of a card call hold all safety options and none that
allows writes. A Codex session in the LLM working folder gives no segment.

- [ ] T014 [US3] Add the test `TestCallSafetyArgs` to `internal/carder/codexcli/codexcli_test.go`: the recorded arguments hold `--ephemeral`, `--ignore-user-config`, `--ignore-rules`, `--no-read-memories`, `--no-subagents`, `--skip-git-repo-check`, the pair `--sandbox read-only` and the pair `--web-search disabled`; they hold none of `workspace-write`, `danger-full-access`, `--full-auto`, `--dangerously-bypass-approvals-and-sandbox`, `-c`, `--config`, `--approvals-reviewer`; the same is true for a request with a model and for a request with an empty system prompt. Add `TestCallHostileInputStaysData`: an input that asks to write a file is passed only on stdin and never appears in the arguments
- [ ] T015 [US3] Add the test `TestCodexProviderCallsAreNotCollected` to `internal/app/codex_provider_e2e_test.go`: put a Codex session file whose `session_meta` working folder is `config.LLMWorkDir(dataDir)` into the Codex sessions folder of the test home, run the Codex collector through the daemon path with the collector on, and check that no pending segment and no card come from this session. Also check that the provider built by `providerDeps` for `codex-cli` uses `config.LLMWorkDir(cfg.DataDir)` as its work folder, so the folder rule and the provider cannot drift apart

**Checkpoint**: The three P1 stories work.

---

## Phase 6: User Story 4 - The documents tell the truth about the providers (Priority: P2)

**Goal**: Each document that names the providers describes the three providers (FR-016)

**Independent Test**: Read the README and the install guide for AI agents: each provider has its
requirement and its data destination.

- [ ] T016 [P] [US4] Update `README.md`: in "What leaves your machine" replace the provider bullets with a table of the three providers (what it needs, where the masked text goes) and say that with `codex-cli` the Codex sessions go to the provider that already had them; in "LLM for cards" add `codex-cli` (the `codex` command with the user's Codex login, tested with `codex-cli 0.180`, the model rule, the cost is an estimate from tokens); in "Limitations" keep "There is no local LLM provider" and change "cards need the `claude` CLI ... or an Anthropic API key" to name the three ways. Run `mise run md README.md`
- [ ] T017 [P] [US4] Update `docs/agent-install.md`: the row "Which LLM provider?" of "Facts for a review" lists the three providers; question 4 of step 1 asks which login the user has (Claude, Codex or an Anthropic API key); add a step after "Start the daemon" that tells how to select the provider (`PATCH /settings` with `{"llm.provider": "codex-cli"}` and the token from `api.token`, or the panel settings) and says to do it before the first cards when the user has only a Codex login. Run `mise run md docs/agent-install.md`
- [ ] T018 [P] [US4] Update the other documents that name the providers: `docs/prd.md` FR-41 (three providers), `docs/features.md` (the lines about two LLM providers), `docs/installation.md` (the "Before you start" requirement and "No cards appear"), `docs/design/architecture.md` and `docs/design/card-prompt.md` (the call contract: add the Codex call from `contracts/codex-command.md`; change "In both cases" to cover three providers), and `docs/intent.md` constraint lines about the personal budget only if they name both providers as the only choices. Add a line under "Unreleased" in `CHANGELOG.md`. Run `mise run md docs/ CHANGELOG.md`
- [ ] T019 [P] [US4] Update the rules for agents: in `AGENTS.md` section "Tests" name `MEMORTEX_TEST_CODEX_COMMAND` next to `MEMORTEX_TEST_CLAUDE_COMMAND`; make the same change in `.claude/skills/memortex-review/SKILL.md` if the file names the Claude variable. Run `mise run md AGENTS.md`

**Checkpoint**: All four stories work.

---

## Phase 7: Polish & cross-cutting

- [ ] T020 Compare `specs/043-codex-cli-provider/quickstart.md`, `contracts/` and the changed documents with the tests: each described behavior has a test. Add a missing test or correct the document. Check that no file outside tests names a provider list with only two values (`grep -rn "claude-cli" --include=*.go --include=*.md . | grep -v codex-cli` and read each hit)
- [ ] T021 Run `mise run check`. Correct each finding without a lint or architecture exception
- [ ] T022 Manual check 5 of `specs/043-codex-cli-provider/quickstart.md` with the real Codex command: a daemon with its own data folder and ports, collectors off, one Markdown file, provider `codex-cli`; one card appears, `memortex doctor --llm` passes, and `~/.codex/sessions` has no new session file. Write the result (date, Codex version, tokens of the call) at the end of `quickstart.md`

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → Phase 3 → Phase 4 → Phase 5 → Phase 6 → Phase 7.
- T001 and T002 are independent of each other.
- T003 → T004; T005 → T006. T005 needs the fixtures of T002.
- T007 and T008 before T009 and T010 (test-first). T011 needs T010.
- T012 and T013 need T010.
- T014 needs T009. T015 needs T010.
- T016…T019 are independent of each other and need Phases 3 to 5 for the facts.
- T022 needs T021.

## Parallel Opportunities

- T001 with T002.
- T016, T017, T018 and T019.

## Implementation Strategy

1. **MVP**: Phases 1 to 3. A user who sets `llm.provider` to `codex-cli` in the database or through
   the carder settings gets cards.
2. **Usable**: Phase 4 adds the selection in the settings and the diagnosis.
3. **Safe**: Phase 5 proves the safety options and the collector skip with tests.
4. **Honest**: Phase 6 updates the documents. Phase 7 checks all gates and the real command.
