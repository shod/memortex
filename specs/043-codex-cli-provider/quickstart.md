# Quickstart: check the Codex CLI provider

These checks prove the feature end to end. Checks 1 to 4 use the fake command and run in CI.
Check 5 uses the real Codex command and is a manual check.

## Prerequisites

- `mise install` and `mise run setup` are done.
- For check 5: the Codex command is installed and signed in (`codex login status`).

## 1. The provider package

```text
mise exec -- go test ./internal/carder/... -count=1
```

Expected: the tests of `codexcli` pass. They cover the arguments, stdin and the working folder,
the strict schema copy, the null removal, each event fixture, the limit, the login error, the
time limit and a seeded secret in the error text.

## 2. The settings accept the value

```text
mise exec -- go test ./internal/api/ ./internal/app/ -run 'Settings' -count=1
```

Expected: the value list has `codex-cli`; the drift test passes.

## 3. The daemon makes a card through the fake command

```text
mise exec -- go test ./internal/app/ -run 'TestCodexProvider' -count=1
```

Expected: with `llm.provider = codex-cli`, a segment becomes a card; `llm_calls` holds
`provider = codex-cli`, the tokens and `cost_reported = 0`; `status` names the provider.

## 4. A missing command

```text
mise exec -- go test ./internal/app/ -run 'TestCodexProviderNotReady|TestDoctorLLM' -count=1
```

Expected: `status` shows `not_ready — codex command not found`; the segment stays in the queue;
`doctor --llm` names `codex-cli`.

## 5. Manual check with the real command

1. Start a daemon with its own data folder and all collectors off.
2. Set the provider: `PATCH /settings` with `{"llm.provider": "codex-cli"}`, or use the panel.
3. Add one Markdown folder with one file.
4. Wait for the card. Run `memortex status` and `memortex search <word>`.
5. Run `memortex doctor --llm`.
6. Check that `~/.codex/sessions` has no new session file from the daemon.

Expected: one card; the provider line is `codex-cli`; the doctor check passes; no new session
file.

## 6. All gates

```text
mise run check
```
