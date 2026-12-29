# Plan: Select the LLM provider in the config file

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, SQLite (settings table), TOML config (go-toml, strict keys)
- **Tests**: `go test`; daemon tests in `internal/app` with the fake `codex` command from
  `internal/carder/codexcli/testdata/fakecodex`; no real LLM, no fixed ports
- **Constraints**: `AGENTS.md` — a new config key needs a test that fails when the caller does
  not use it; one end-to-end test through the real path; English text; no secrets in logs

## Approach

The settings table stays the one source of truth for `llm.provider`. The first migration seeds
`claude-cli` there, so "no stored value" never happens. The daemon applies the config value one
time for each new value of the config key, and records it in the marker setting
`llm.provider_from_config`. So the carder, the status, the panel and the API need no change, a
later change in the panel still wins, and the rule does not depend on which command created the
database. The doctor command can run before the daemon, so it applies the same rule without a
write.

## Files

| File | Change |
|------|--------|
| `internal/config/config.go`, `internal/config/template.toml` | new key `[llm] provider` |
| `internal/app/run.go` | apply the config value with the marker rule before the LLM consumers start |
| `internal/app/doctor_cli.go` | config key rule; error for an unreadable database |
| `internal/app/llm_provider_config_test.go` | end-to-end tests |
| `examples/config/full.toml`, `docs/agent-install.md`, `README.md`, `docs/installation.md`, `CHANGELOG.md` | documents |
