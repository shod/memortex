# Code Review: Phase 1

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (tasks T001–T004)
**Files reviewed**: 18 (go.sum excluded as a lock file)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Package doc of queue describes store selection and provider backoff that the plan does not give to queue

- **Category**: Maintainability
- **File**: `internal/queue/doc.go:3`
- **Problem**: The comment says the package "selects pending segments from the store" and
  "applies backoff when the provider reports a limit or an error". plan.md and tasks T008–T012
  define `queue` as pure rules: `Pack` (takes segments as input), `Split`, `NextAttempt`, and
  budget-day helpers. Segment selection is a store function (contracts/store-api.md), and the
  carder applies the backoff. Possible confusion for the agents of phase 2.
- **Recommendation**: Describe the real scope: pack segments into batches within a character
  budget, split long text, compute backoff times and budget-day limits. Do it in a later phase
  when `queue` gets code.

### [INFO] anthropic-sdk-go is an `// indirect` requirement with no import yet

- **Category**: Spec compliance
- **File**: `go.mod:13`
- **Problem**: T001 adds `github.com/anthropics/anthropic-sdk-go/v2 v2.7.0`, but no package
  imports it yet, so Go marks it `// indirect`. A `go mod tidy` before the `anthropicapi`
  provider task will remove it and its 20 transitive requirements. Possible churn in go.mod/go.sum.
  `mise run check` does not run a tidy check, so this does not fail now.
- **Recommendation**: Accept as is. The marker goes away when `internal/carder/anthropicapi`
  imports the SDK. Do not run `go mod tidy` before that task, or re-add the SDK in that task.

## Positives

- The arch rule change is narrow (one component, one new dependency) and carries the reason
  required by AGENTS.md: `# FR-009: carder redacts answers and errors (approved in plan 005)`.
- `prompt.go` embeds the prompt and schema with `//go:embed`; `PromptVersion = 1` matches T002.
- The drift guard tests (T003) compare the embedded schema byte-for-byte with
  `docs/design/card.schema.json` and the prompt with the §2 text block of
  `docs/design/card-prompt.md`, with CRLF normalization and clear failure messages.
- `testdata/answers/example.json` is identical to `docs/design/card.example.json`.
- All fixtures match T004: `skip.json` (skip with reason), `empty.json` (`cards=[]`),
  `run_ok.json` (1 `run` + 3 others), `run_two.json` (2 `run`), `six_cards.json` (6 cards,
  one over the schema `maxItems: 5`), `extra_field.json` (unknown `confidence` field),
  `title_long.json` (91-rune title, one over `maxLength: 90`), `skip_with_cards.json`.
  Each fixture breaks exactly one rule; all other fields are inside schema limits.
- `input/example.golden` is an empty placeholder, as T004 asks (T018 fills it).
- Both package docs state the "never logs segment, card or answer text" rule and link to the
  contracts folder, which supports constitution principle II.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/005-card-generation/reviews/phase-1-workflow-kit-review.md
