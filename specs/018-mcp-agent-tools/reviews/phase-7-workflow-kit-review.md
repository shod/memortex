# Code Review: Phase 7

**Date**: 2026-11-11
**Feature**: specs/018-mcp-agent-tools
**Scope**: git diff 018-mcp-agent-tools...HEAD (6 commits: T059-T062, Go bump to 1.27.4, fix for card.schema.json and migration 0004 test)
**Files reviewed**: 7 (`docs/design/architecture.md`, `docs/design/schema.sql`, `docs/mcp-setup.md`, `docs/prd.md`, `internal/mcpserver/bench_test.go`, `internal/store/schema_test.go`, `mise.toml`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 3 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] T064 manual check has no recorded result

- **Category**: Spec compliance
- **File**: `specs/018-mcp-agent-tools/tasks.md:175`
- **Problem**: T064 asks to run `quickstart.md` §B and §C and to record the result in `specs/018-mcp-agent-tools/checklists/manual-check.md`. That file does not exist; `checklists/` holds only `requirements.md`. §B needs a real agent and §C checks SC-001, so this evidence is the only proof of SC-001 for the feature.
- **Recommendation**: A human runs §B and §C and writes `checklists/manual-check.md`, or the task is marked as deferred to a human step with a note in `tasks.md`.

### [INFO] T062 text still asks to change card.schema.json

- **Category**: Spec compliance
- **File**: `specs/018-mcp-agent-tools/tasks.md:173`
- **Problem**: T062 says "Update `docs/design/card.schema.json`" (type `outcome`, importance 1..4, new atom types). Commit 8f70f54 keeps the file unchanged on purpose: it is the LLM response schema (embedded in `internal/carder/schema`), and outcome cards bypass the LLM. The decision is correct, because adding `outcome` or importance 4 there would let the model produce agent-only values. But the task text and the code now disagree.
- **Recommendation**: Edit the T062 text (or add a note under it) to say that `card.schema.json` stays the LLM-only schema and that the outcome values are documented in `schema.sql` and checked in `internal/store/cards.go:91`.

### [INFO] T063 coverage result is not recorded

- **Category**: Spec compliance
- **File**: `specs/018-mcp-agent-tools/tasks.md:174`
- **Problem**: The diff has no artifact that shows the coverage of `internal/search` (>= 80% of lines), `internal/redact` and `internal/outcome`. The review cannot confirm the gate.
- **Recommendation**: Put the `go test -cover` numbers in the phase commit message or in the task log.

### [INFO] Phase 7 checkboxes are still open

- **Category**: Spec compliance
- **File**: `specs/018-mcp-agent-tools/tasks.md:170`
- **Problem**: T059-T065 are all `- [ ]`, while all 58 earlier tasks are `- [x]`. T059-T062 have commits.
- **Recommendation**: Mark the finished tasks after the phase merge; keep T064 open until the manual check exists.

### [INFO] Agent benchmark does not check that tools return data

- **Category**: Test quality
- **File**: `internal/mcpserver/bench_test.go:387`
- **Problem**: `timeAgentTool` fails only on a transport error or `IsError`. Possible: if `find_similar_features` or `get_decisions` returns an empty list for the seeded data (for example, a filter that drops the `manual` source or the random query words), the p95 test measures a cheap empty path and still passes.
- **Recommendation**: In the warm-up pass of `TestAgentReadToolsP95Latency`, assert once per tool that the result has at least one item (for example, `get_decisions` for `bench-00` returns decisions).

## Positives

- The benchmark reuses the existing seed and copy helpers (`seedTemplateFile`, `clientOverTemplate`) instead of a second copy of the setup, is deterministic (fixed PCG seed and base time), and follows the existing `-short` and `skipPerfP95InCI` rules.
- Budgets match the spec: 200 ms for `get_project_summary`, `get_decisions`, `find_similar_features`; 100 ms for `search_context`.
- `docs/design/schema.sql` now matches migration 0004 exactly (table, columns, index), and `TestMigrationMatchesDesignSchema` covers 0004, so drift between design schema and migrations is caught.
- Keeping `card.schema.json` LLM-only is the right boundary: agent-only values (`outcome`, importance 4, atom types `reason`/`rejected`/`problem`) cannot come from the model.
- Docs match the code: error texts (`internal/mcpserver/outcome.go:178`, `middleware.go:25`, `middleware.go:96`), the 2 s report timeout (`middleware.go:13`), the 7-day retention (`internal/store/mcpfailures.go:14`) and the `MCP failures (24 h)` line in status, TUI, tray and panel.
- `docs/mcp-setup.md` follows the STE style: warnings before steps, one action per step.
- T061 is complete: FR-50 lists nine tools, row 018 is in §5 with IDs only, and the "Superseded" line exists in `specs/006-mcp-server/spec.md:242`.
- The Go bump touches only `mise.toml`; no other file pins 1.27.3, and `go.mod` keeps `go 1.27`.

## Fix round

- WARNING T064: not fixed. T064 is a manual task. A person runs `quickstart.md` §B and §C and
  writes `checklists/manual-check.md`. The task stays open.
- INFO T062 text: fixed. The task now names `schema.sql` only and says why `card.schema.json`
  stays unchanged.
- INFO T063 numbers: fixed. The task line records search 95.6%, redact 96.6%, outcome 96.9%.
- INFO checkboxes: fixed. T059-T063 and T065 are marked done; T064 stays open.
- INFO benchmark data check: left as is. The fixture seeds 10 000 cards over 20 projects, so each
  tool returns data; a data check is a possible later improvement.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/018-mcp-agent-tools/reviews/phase-7-workflow-kit-review.md
