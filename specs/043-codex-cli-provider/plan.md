# Implementation Plan: Codex CLI provider for cards

**Branch**: `043-codex-cli-provider` | **Date**: 2026-12-28 | **Spec**: [spec.md](spec.md)
**Input**: Feature specification from `/specs/043-codex-cli-provider/spec.md`

## Summary

The card generator gets a third provider, `codex-cli`. A new package `internal/carder/codexcli`
runs `codex exec` in the LLM working folder with a read-only sandbox, no saved session, no user
config and a strict copy of the answer schema. It reads the JSON event lines, returns the answer
text and the tokens, and maps limits, login errors and other failures to the existing error types.
The settings accept the new value, the factory map builds the provider, and `status`, `doctor` and
the contradiction check follow the setting with no new code. There is no database migration and
no change of the queue, the prompt, the validation or the limits. Decisions:
[research.md](research.md).

## Technical Context

**Language/Version**: Go, the version pinned in `mise.toml`
**Primary Dependencies**: standard library and `pkg/redact`. No new module.
**Storage**: SQLite. No schema change: `llm_calls.provider` is free text.
**Testing**: `go test` through `mise run test`; a fake `codex` program in `testdata/`; fixtures
of real event lines; no real Codex call in tests
**Target Platform**: Windows 11; Linux and macOS for CI and release
**Project Type**: local daemon with CLI, TUI, panel and tray clients
**Performance Goals**: one card call is one process; no extra process before a batch
**Constraints**: no file write outside the LLM working folder; no session file; no message with
session text; `claude-cli` and `anthropic-api` behave as before (FR-017)
**Scale/Scope**: one new package (about 350 lines and its tests), one helper file moved, two value
lists, one factory entry, two test guards, documents

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Result | Note |
|---|---|---|
| I. Local-First, Data Ownership | Pass | No new store. The user selects the provider; the default does not change. |
| II. Secrets Never Cross the Boundary | Pass | The provider gets the same masked text. Error text from the command passes through `pkg/redact` and a length limit. A test seeds a secret. |
| III. Cheap by Design | Pass | The daily limits apply. The cost is an estimate from tokens (R6). No LLM call at search time. |
| IV. Single Writer, Many Readers | Pass | No new writer. No migration. |
| V. Quality Gates Are Law | Pass | `mise run check` per phase. No lint or architecture exception: the new package matches the `carder` glob. |
| VI. Test-First for Core Logic | Pass | The schema copy, the output reader and the error mapping are test-first with fixtures. |
| VII. Spec-Driven, Traceable | Pass | The spec has `## Traceability`. |
| VIII. Simplicity and Few Dependencies | Pass | No new module. Shared process helpers move to `carder`; no copy (R11). |
| IX. Tolerant to Input Drift | Pass | The reader ignores unknown event lines and lines that are not JSON (R5). |
| X. Windows-First | Pass | `codex.exe` is found by `LookPath`; the process tree is stopped with `taskkill` as for `claude-cli`. |

**Re-check after Phase 1 design**: Pass. The design adds one package inside an existing component,
no dependency and no migration.

## Project Structure

### Documentation (this feature)

```text
specs/043-codex-cli-provider/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── codex-command.md
│   └── settings.md
└── tasks.md             # made by /speckit-tasks
```

### Source Code (repository root)

```text
internal/carder/
├── cliproc.go                 # NEW: KillTree, SafeText, SafeToken, IsLimitText (moved)
├── cliproc_test.go            # NEW
├── provider.go                # comment: three provider names
├── settings.go                # provider enum gets "codex-cli"
├── claudecli/claudecli.go     # uses the moved helpers; behavior does not change
└── codexcli/                  # NEW package
    ├── codexcli.go            # Provider: Name, Ready, Call, arguments
    ├── schema.go              # strict copy of the schema; null removal
    ├── events.go              # reader of the JSON event lines; error mapping
    ├── *_test.go
    └── testdata/
        ├── fakecodex/main.go  # fake command for tests
        └── *.jsonl            # event fixtures

internal/app/
├── carder.go                  # factory map gets "codex-cli"; codexCommand variable
├── run.go, embedded.go        # MEMORTEX_TEST_CODEX_COMMAND
├── main_test.go               # guard: the variable points to a missing command
├── carder_test.go             # selection test covers the third provider
├── codex_provider_e2e_test.go # NEW: settings → daemon → fake codex → card → status
└── doctor_cli_test.go         # doctor --llm with codex-cli

internal/api/settings.go       # provider values get "codex-cli"
internal/api/settings_test.go, internal/panel/testdata/*   # value list goldens
cmd/memortex/main_test.go      # guard for the new variable

README.md, docs/agent-install.md, docs/prd.md (FR-41), docs/features.md,
docs/installation.md, docs/design/architecture.md, docs/design/card-prompt.md,
examples/config/ (no change: the provider is not a config.toml key), AGENTS.md, CHANGELOG.md
```

**Structure Decision**: One new provider package next to `claudecli` and `anthropicapi`, inside the
existing `carder` component of `.go-arch-lint.yml`. The wiring stays in `internal/app`.

## Complexity Tracking

No violation.
