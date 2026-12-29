# Plan: Select the LLM provider in the config file

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, SQLite (settings table), TOML config (go-toml, strict keys)
- **Tests**: `go test`; daemon tests in `internal/app` with the fake `codex` command from
  `internal/carder/codexcli/testdata/fakecodex`; no real LLM, no fixed ports
- **Constraints**: `AGENTS.md` — a new config key needs a test that fails when the caller does
  not use it; one end-to-end test through the real path; English text; no secrets in logs

## Approach

The settings table stays the one source of truth for `llm.provider`. The config key is only the
first value: the daemon writes it once, when the table has no value. So the carder, the status,
the panel and the API need no change, and a later change in the panel still wins. The doctor
command can run before the first start, so it applies the same rule itself without a write.

## Files

| File | Change |
|------|--------|
| `internal/config/config.go`, `internal/config/template.toml` | new key `[llm] provider` |
| `internal/app/run.go` | write the first value before the LLM consumers start |
| `internal/app/doctor_cli.go` | config key rule; error for an unreadable database |
| `internal/app/llm_provider_config_test.go` | end-to-end tests |
| `examples/config/full.toml`, `docs/agent-install.md`, `README.md`, `docs/installation.md`, `CHANGELOG.md` | documents |
