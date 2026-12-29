# Tiny Fix: Select the LLM provider in the config file

**Date**: 2026-12-29
**Type**: feat
**Branch**: feat/llm-provider-config-key
**Scope**: small

## What

Issue #11. The daemon starts with the provider `claude-cli`. A user who wants only `codex-cli`
must hold the sources back for the first start. A new config key `[llm] provider` sets the
setting `llm.provider` with a marker rule (requirements 3 and 4), so the first card call already uses the selected provider.
`memortex doctor --llm` also stops its silent fallback to `claude-cli`.

## Context

| File | Role |
|------|------|
| `internal/config/config.go` | Change — read and validate `[llm] provider` |
| `internal/config/template.toml` | Change — document the key (commented out) |
| `internal/app/run.go` | Change — apply the config value with the marker rule at the start |
| `internal/app/doctor_cli.go` | Change — `doctorLLMSettings` uses the key; clear error |
| `internal/carder/settings.go` | Context — `ReadSettings`, key `llm.provider`, allowed values |
| `internal/api/settings.go` | Context — `PATCH /settings` writes the same key |
| `internal/app/codex_provider_only_test.go` | Change — doctor test before the first start |
| `internal/app/llm_provider_config_test.go` | Change — new end-to-end tests |
| `examples/config/full.toml`, `docs/agent-install.md` | Change — install path with the key |
| `README.md`, `docs/installation.md`, `CHANGELOG.md` | Change — user documents |

## Requirements

1. The config file accepts `[llm] provider` with the values `claude-cli`, `anthropic-api` and
   `codex-cli`. The key is optional. Without the key the behavior does not change.
2. Another value, or an unknown key in `[llm]`, stops the config load with an error that names
   the key and the allowed values.
3. The first migration already stores `llm.provider = claude-cli` in each new database. So
   the daemon keeps a marker: the setting `llm.provider_from_config` holds the config value that
   the daemon applied last. At the start, when the config key is set and the marker is not equal
   to the config value, the daemon writes the config value to `llm.provider` and to the marker,
   in one transaction. It also writes both when the stored provider is missing or not allowed.
   It does this before a collector, the carder or the contradiction check
   starts. A read or write error stops the start.
4. When the marker is equal to the config value, the daemon does not write. So a later change
   through the panel or `PATCH /settings` stays in force after a restart. A new value of the
   config key is applied one time at the next start. Without the config key the daemon does not
   write `llm.provider`. When the marker holds a value, the daemon clears it, so a key that the
   user removes and adds again is applied again.
5. `memortex status` and the panel show the provider from the config key after the first start.
6. `memortex doctor --llm` uses the provider that the next daemon start will use:
   - no database file: the provider from the config key; without the key, the default;
   - the database can be read: the config value when the key is set and the daemon would write it
     (requirement 3); in all other cases the stored value;
   - the database file exists but cannot be opened or read: the check fails with a clear message
     and tests no provider.
7. No text of a collected file and no setting value from the database appears in the new error
   or log messages. A log record names the key and the provider name from the config only.

## Plan

1. Add `rawLLM` (`provider`), `File.LLMProvider` and `Config.LLMProvider` in the config package,
   with validation and tests. Add the commented key to `template.toml`.
2. In `run.go`, after the store opens and before the first LLM consumer starts, call a small
   function that applies the config value with the marker rule. Add end-to-end tests.
3. Change `doctorLLMSettings` to return an error for an unreadable database and to apply the
   config key. Update the doctor tests.
4. Update the example config and the install guide: the hold-back steps become a fallback.
5. Update README, the installation guide and the changelog.

## Out of Scope

- A CLI command that writes a setting before the first start.
- Config keys for other `llm.*` settings (model, limits, prices).
- The global `AGENTS.md` gap of the `codex-cli` provider (issue #10).

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
