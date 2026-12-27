# Implementation Plan: Card Generation

**Branch**: `005-card-generation` | **Date**: 2026-11-06 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/005-card-generation/spec.md`

## Summary

Add the packages `internal/queue` (batch packing, backoff steps, budget-day rules) and
`internal/carder` (worker loop, LLM input builder, answer validator, mapping to cards, entities and
links, provider contract) with two providers: `claudecli` (the local `claude -p` command with no
tools and no session file) and `anthropicapi` (official Go SDK, structured output, Claude Haiku 5.5).
The carder runs in the daemon beside the scheduler, takes one batch at a time, newest work first,
and writes every batch result in one transaction. Migration 0003 adds `llm_calls` (one row per
call: tokens, cost, budget day) and `carder_state` (shown by `memortex status`). A daily limit of
cards and dollars pauses the carder until local midnight; a provider limit pauses it without using
attempts. Details: [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: standard library (`os/exec`, `encoding/json`, `embed`, `unicode/utf8`,
`time`); `github.com/anthropics/anthropic-sdk-go/v2` (new, research R6); internal `store`, `queue`,
`redact`, `config`; the carder has its own `Clock` interface (research R2)

**Storage**: SQLite through `internal/store`; migration `0003_carder.sql` (schema version 3): tables
`llm_calls`, `carder_state`, three new settings ([data-model.md](data-model.md))

**Testing**: `go test`; test-first for `queue` (packing, backoff, budget day) and the validator
(table tests); golden file for the LLM input of the design example; fake `Provider` for the carder
loop with the injected clock; `claudecli` with a fake command binary and recorded JSON outputs;
`anthropicapi` with `httptest.Server`; store tests for transaction atomicity and FTS integrity; a
drift-guard test against `docs/design/card.schema.json`; an opt-in `measure` build tag for real
provider numbers (R14)

**Target Platform**: Windows 11 (primary), Linux (CI)

**Project Type**: packages inside the single Go binary `memortex` plus wiring in `internal/app`

**Performance Goals**: queued segment → searchable card ≤ 15 min (SC-001) with a 60 s idle poll;
store work per batch < 50 ms at 10 000 cards (link query, R11); the LLM call itself is bounded by
`llm.timeout_s` (300 s)

**Constraints**: `CGO_ENABLED=0` (NFR-04); idle CPU < 1 % and RAM ≤ 100 MB (NFR-03); only the daemon
writes (NFR-05); no secret or collected text in logs, errors or provider input beyond redacted
segment text (FR-009); at most one call over a daily limit (SC-002); API key only from
`ANTHROPIC_API_KEY`

**Scale/Scope**: ≤ 300 cards per day by default; backfill of 1 000–5 000 sessions over many days;
10 000+ cards in the database

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | How the plan meets it |
|---|---|---|
| I. Local-first | PASS | The only network call goes to the provider the user chose; all state is in the local database |
| II. Secrets never cross | PASS | Only redacted segment text goes to the provider; answer fields, error texts and log lines are redacted again (R15); the API key lives only in the environment; SC-007 test |
| III. Cheap by design | PASS | No LLM at search time; reuse of unchanged text (R10); every call metered in `llm_calls`; daily card and dollar limits for both providers (R9) |
| IV. Single writer | PASS | The carder runs inside the daemon; `status` reads only; schema change is forward migration 0003 |
| V. Quality gates | PASS | `mise run check` per task. One arch rule change: add `redact` to `carder.mayDependOn` — a new allowed edge required by principle II, not an exception (R1) |
| VI. Test-first core logic | PASS | `queue` and the validator first as failing tests; coverage of `queue` ≥ 80 % (NFR-08) |
| VII. Spec-driven | PASS | Spec Traceability filled; design docs are the source; the drift guard keeps code and schema in step |
| VIII. Simplicity, few deps | PASS (justified) | One new module, the official Anthropic Go SDK (R6: why, alternative raw HTTP, MIT, vendor-maintained). No JSON-schema library (R7). No `batches` table (R3) |
| IX. Tolerant to drift | PASS | CLI output parsed tolerantly with fixtures; unknown output is a failed attempt, never a crash (R5) |
| X. Windows-first | PASS | `exec` with an absolute working folder that can hold spaces; local midnight from `time.Local`; tests run on Windows and Linux |

**Post-design re-check (after Phase 1)**: PASS. The design adds two tables and one module; both are
justified above. The `claude-cli` output format is the main drift risk; it is isolated in one
package with recorded fixtures.

## Project Structure

### Documentation (this feature)

```text
specs/005-card-generation/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── provider.md
│   ├── llm-io.md
│   ├── store-api.md
│   └── status-output.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
internal/
├── queue/                     # NEW: pure queue rules (arch component "queue")
│   ├── doc.go
│   ├── pack.go                # Pack: batches by item, size, run alone (FR-002)
│   ├── split.go               # oversize dialog segment → parts (R3)
│   ├── backoff.go             # NextAttempt: 15m, 1h, 6h, then none (FR-012)
│   ├── budget.go              # BudgetDay(local), NextMidnight, Exceeded (FR-019)
│   └── *_test.go
├── carder/                    # NEW: arch component "carder"
│   ├── doc.go
│   ├── carder.go              # Carder: Run/Wait loop, states, one batch at a time
│   ├── batch.go               # process one batch: reuse, call, repeat, apply/fail/release
│   ├── provider.go            # Provider, Request, Response, ErrNotReady, LimitError, CallError
│   ├── input.go               # <meta>/<content> builder (contracts/llm-io.md)
│   ├── validate.go            # answer decode + rules (R7)
│   ├── mapping.go             # answer → store.CardResult, cost split (R9)
│   ├── settings.go            # read llm.* and budget.* per batch (R13)
│   ├── prompt/system_v1.txt   # prompt design §2, embedded
│   ├── schema/card.schema.json# copy of docs/design/card.schema.json, embedded; drift test
│   ├── testdata/              # golden input, answers (valid, invalid, run), measure/ (ignored)
│   ├── claudecli/             # provider "claude-cli" (R5) + testdata/ outputs + fake command
│   └── anthropicapi/          # provider "anthropic-api" (R6) + httptest tests
├── store/
│   ├── migrations/0003_carder.sql   # llm_calls, carder_state, settings
│   ├── queue.go               # NextBatch, FindReuse, FailBatch, ReleaseBatch
│   ├── cardresult.go          # ApplyCardResult: cards, entities, links, calls, statuses
│   └── carder.go              # BudgetUsage, SetCarderState, CarderStatus
└── app/
    ├── runners.go             # runnerGroup: scheduler + carder as one Runner (R2)
    ├── carder.go              # build provider from settings, emitter, wiring in runDaemonWith
    └── status.go              # + carder block (contracts/status-output.md)

.go-arch-lint.yml              # carder.mayDependOn += redact
go.mod                         # + github.com/anthropics/anthropic-sdk-go/v2
```

**Structure Decision**: Follow the layers of `docs/design/architecture.md` and the components already
declared in `.go-arch-lint.yml`: `queue → store`, `carder → store, queue, redact`, `app` wires them.
The schema file is embedded as a copy because Go `embed` cannot read outside the package folder; the
drift test compares the copy with `docs/design/card.schema.json` byte by byte.

## Complexity Tracking

> No constitution violation needs a justification. The new module (R6) and the arch rule edge (R1)
> are recorded in the Constitution Check above.
