# Code Review: Phase 7

**Date**: 2026-12-29
**Feature**: specs/043-codex-cli-provider
**Scope**: git diff 043-codex-cli-provider...HEAD (branch `phase/7-043-codex-cli-provider`, tasks T020 to T022)
**Files reviewed**: 11
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 4 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **5** |

## How the review checked the change

- The review read the full diff and these files: `internal/app/codex_provider_e2e_test.go`
  (the shared helpers), `internal/app/carder.go`, `contradict.go`, `run.go`, `doctor_cli.go`,
  `doctor_cli_test.go`, `contradict_test.go`, the fake `claude` command and the `ok.jsonl` fixture.
- It ran the 4 new tests in the foreground. All 4 pass (6.1 s for the package run).
- It did not run the full test suite and did not run `mise run check`.
- It made no change to the code to prove that a test fails. The statements about what each test
  catches come from reading the code.
- It searched `README.md`, `docs/`, `CHANGELOG.md` and the feature folder for each sentence about
  personal instructions and `AGENTS.md`.
- It searched the GitHub issues for the follow-up issue of research R2
  (`gh issue list --search "AGENTS.md codex" --state all`). The search returned nothing.
- The rules skill `memortex-review` came from the session folder.

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] FR-008 is not met for the global AGENTS.md, and the spec change needs a human decision

- **Category**: Spec compliance
- **File**: `specs/043-codex-cli-provider/spec.md:191`
- **Problem**: FR-008 is a MUST requirement. The manual check shows that a card call loads
  `CODEX_HOME/AGENTS.md`. This phase adds a "Known gaps" block to the spec, so the agent relaxed a
  requirement without a recorded decision of the user. Research R2 says "Follow-up: open an
  issue", and the review found no such issue. The review rates the gap as WARNING, not CRITICAL,
  for these reasons:
  - The file is the user's own file. A person who can write it can already change each
    interactive Codex session of the user, and those sessions have more rights than a card call.
    The card call gives this person no new access.
  - The fixed options still apply: a read-only sandbox, no web search, no subagents, a strict
    output schema and a masked answer. The recorded check shows that Codex rejected each command.
  - A hostile or careless file can do these things: change the language, the form or the content
    of each card; make false cards, which the MCP tools later give to other agents; add tokens to
    each call; ask the model to read a local file. The README warning already says that a file
    read is possible and that the text then goes to OpenAI.
  - The file cannot write a file, cannot open a network tool and cannot break the card schema.
  - Each public document now states the gap.
- **Recommendation**: Ask the user to accept the gap before the merge, and write the decision with
  its date in the "Known gaps" block of `spec.md`. Open the follow-up issue with the `backlog`
  label and put its number in research R2. Add two cheap protections to the issue: a `doctor`
  warning when `llm.provider` is `codex-cli` and `CODEX_HOME/AGENTS.md` exists, and one line in
  the system prompt of the card call that tells the model to ignore instructions that are not
  about the card task.

### [WARNING] The README does not give the full effect of the global AGENTS.md, and the install guide writes this file

- **Category**: Correctness
- **File**: `README.md:232`
- **Problem**: The text says "if you have one". But step 8 of the install guide
  (`docs/agent-install.md:226`) tells the agent to add a memortex block to `~/.codex/AGENTS.md`.
  So a user who followed the guide has this file, and each card call loads the block. The block
  tells the model to call `search`, `rate_card` and `record_note`; the card call has no such
  tools. The manual check used a file with only the marker line, so the real effect of the
  memortex block on cards is not checked. Research R2 also records two effects that no public
  document states: the text of the file goes to OpenAI with each card call, without secret
  masking, and it adds tokens to each call. The row in `docs/agent-install.md:18` states the load
  but no effect.
- **Recommendation**: Replace the README lines 232 to 234 with this text: "Codex still loads your
  global `AGENTS.md` file (`~/.codex/AGENTS.md`). You have this file if you did step 8 of the
  install guide for Codex. The tested Codex version has no option to turn this off. Instructions
  in that file can change the cards. Codex sends the text of the file to OpenAI with each card
  call, without secret masking, and the text uses tokens of your plan." In
  `docs/agent-install.md:18`, add "Its instructions can change the cards, and its text goes to
  OpenAI." In step 8, add a warning that with `codex-cli` each card call loads the global file.
  Run one real card call with the memortex block in the file and record the result in
  `quickstart.md`.

### [WARNING] No test goes through the daemon path of the contradiction check with the real providers

- **Category**: Test quality
- **File**: `internal/app/codex_provider_only_test.go:74`
- **Problem**: `TestCodexProviderContradictionCheck` builds the runner by hand with
  `providerDeps(...)` and `buildContradictRunner(...)`. It does not go through
  `internal/app/run.go:559-564`, where the daemon gives `hooks.providerDeps` to the runner. The
  daemon tests of the contradiction check (`contradict_e2e_test.go:48`, `reject_cli_test.go:214`)
  inject a fake provider, so `contradictDeps` is `nil` there. If `run.go` passes `nil` in
  production, the check uses the fixed `claude-cli` provider and sends card text to Anthropic
  with `codex-cli` selected. No test fails then. `TestCodexProviderCardSendsNothingToAnthropic`
  (line 54) does not catch it: the daemon makes one card and stops, so no contradiction call
  occurs. That test does fail when the carder starts `claude` for the card (a record file
  appears) or when a card call has another provider (an `llm_calls` row).
- **Recommendation**: Add one daemon test. Seed two candidate cards (the two cache cards of line
  80) in the database of the daemon, select `codex-cli`, call `recordFakeClaude`, and start the
  run with `runHooks{contradictClock: fastClock{}}` and no injected provider. Wait until
  `stdin-all.txt` of the fake Codex command holds "Move the cache to Redis". Then call
  `assertClaudeNotStarted`.

### [INFO] The introduction of quickstart check 7 still states the old expectation

- **Category**: Correctness
- **File**: `specs/043-codex-cli-provider/quickstart.md:79`
- **Problem**: The line says "This check covers FR-008: a card call does not load the personal
  instructions of the user." The expected result 8 lines below says the opposite. This is the
  only sentence outside older specs that still implies that the instructions are not loaded.
  FR-008 (`spec.md:161`) and scenario 4 (`spec.md:93`) keep the old words, but the "Known gaps"
  block corrects them.
- **Recommendation**: Replace the line with: "This check records the known gap of FR-008: a card
  call loads the global `AGENTS.md` of the user."

### [INFO] The codex daemon tests do not clear ANTHROPIC_API_KEY

- **Category**: Test quality
- **File**: `internal/app/codex_provider_only_test.go:55`
- **Problem**: `newCodexDaemon` does not set `ANTHROPIC_API_KEY` to an empty value. On a machine
  with a real key, a possible bug that selects `anthropic-api` starts a real API call in the
  test. With an empty key, the same bug gives `not_ready` and a clear test failure.
- **Recommendation**: Add `t.Setenv("ANTHROPIC_API_KEY", "")` to `newCodexDaemon`
  (`internal/app/codex_provider_e2e_test.go:222`).

### [INFO] TestCodexProviderDailyMoneyLimit repeats setup and leaves two facts unchecked

- **Category**: Test quality
- **File**: `internal/app/codex_provider_only_test.go:116`
- **Problem**: Lines 116 to 121 copy the time zone block of `TestCodexProviderDailyLimits` and
  set the memory limit, which `runUntilCarderState` already does. The test does not check the
  provider of the state or the number of `llm_calls` rows. The test is still strong: with the
  default prices or without the cost estimate, the second card is made and the test fails on the
  deadline.
- **Recommendation**: Move the time zone block to a shared helper (for example `noonZone(t)`) and
  use it in both tests. Remove lines 120 and 121. Add checks for
  `status.State.Provider == "codex-cli"` and for one `llm_calls` row.

### [INFO] TestCodexProviderContradictionCheck does not check the result of the pass

- **Category**: Test quality
- **File**: `internal/app/codex_provider_only_test.go:97`
- **Problem**: The fixture answer is a card, not a verdict, so the test only logs the error of
  `tick`. The test proves the selected command and the sent text. It does not prove that a Codex
  verdict is read.
- **Recommendation**: Add a fixture with a verdict answer to
  `internal/carder/codexcli/testdata/` and check that `tick` returns no error.

### [INFO] The deadlines of the shared daemon helpers do not use MEMORTEX_PERF_SLACK

- **Category**: Test quality
- **File**: `internal/app/codex_provider_only_test.go:59`
- **Problem**: The new tests use `runUntilCard` and `runUntilCarderState`. Their 30 s deadlines
  (`codex_provider_e2e_test.go:161` and `:254`) are fixed. `runDaemonUntil` in the same file
  scales its deadline with `perfslack.Scale`. This is possible flakiness in a slow parallel run.
  The helpers are older than this phase.
- **Recommendation**: Use `perfslack.Scale(30 * time.Second)` in both helpers.

## Answers to the review questions

### The 4 new tests

| Test | Fails when the behavior breaks? |
|---|---|
| `TestCodexProviderCardSendsNothingToAnthropic` | Yes for the card call: a start of `claude` leaves a record file, and another provider leaves an `llm_calls` row or no card. No for a contradiction call: none occurs in this test. |
| `TestCodexProviderContradictionCheck` | Yes for the provider choice inside the runner: without Codex there is no `stdin.txt`, and a start of `claude` leaves a record file. No for the wiring in `run.go`. |
| `TestCodexProviderDailyMoneyLimit` | Yes. One call costs about 0.026 USD with the seeded prices, above the 0.01 limit. Without the limit or the estimate, the state `paused_budget` does not occur. |
| `TestDoctorLLMBeforeFirstStartTestsDefaultProvider` | Yes. A default of `codex-cli` gives another message and an `args.json` file of the fake Codex command. |

The tests follow the test rules: fake commands only, no port, short temp folders, shared helpers
and an explicit time zone.

### Consistency of the statements about the global AGENTS.md

| Document | Statement | True | Complete |
|---|---|---|---|
| `README.md:232` | Loads the file; no option; can change the cards | Yes | No, see the second warning |
| `docs/agent-install.md:18` | Still loads the file | Yes | No effect given |
| `docs/design/card-prompt.md:217` | Loads the file; no option | Yes | Yes |
| `CHANGELOG.md:34` | Known issue; can change the cards | Yes | Yes |
| `spec.md:191` | FR-008 not met for this file | Yes | Decision of the user is absent |
| `research.md:48` | Result, tried options, effect | Yes | Issue number is absent |
| `contracts/codex-command.md:17` | No option stops the load | Yes | Yes |
| `quickstart.md:89` and `:131` | Expected marker; FAIL, known gap | Yes | Line 79 is stale |

### README "Platforms" paragraph

The paragraph agrees with the recorded results: real card calls through `codex.exe` on Windows 11
on 2026-12-29, the `codex.cmd` path with a test script only, and no real call on macOS or Linux.
`README.md:194` names the tested version, the same as in `quickstart.md`.

## Positives

- The manual check found a real gap, and the phase recorded it as a FAIL instead of hiding it.
- Research R2 lists the options that were tried and gives the reason for the option that was not
  tried.
- The new tests reuse the shared helpers and add small helpers (`recordFakeClaude`,
  `assertClaudeNotStarted`, `setDailyMoneyLimit`).
- The money limit test proves that the cost estimate uses the price settings.
- The two comment corrections (`docs/design/schema.sql`, `internal/app/run.go:176`) match the code.

## Verdict

No CRITICAL finding. The merge needs one decision of the user: accept the FR-008 gap as a
documented limit. Correct the README text and add the daemon test for the contradiction check
before the merge or in a follow-up change.

REVIEW_RESULT: critical=0 warning=3 info=5 report=specs/043-codex-cli-provider/reviews/phase-7-workflow-kit-review.md
