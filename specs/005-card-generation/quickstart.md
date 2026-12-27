# Quickstart: Card Generation

**Feature**: `005-card-generation` | **Spec**: [spec.md](spec.md)

This guide proves the feature end to end. Automated checks use fake providers and make no paid
call. Section 3 makes real calls and costs a few cents.

## Prerequisites

1. Install the toolchain: `mise install`, then `mise run setup`.
2. For section 3 only: install Claude Code (`claude` on `PATH`) and sign in, or export
   `ANTHROPIC_API_KEY`.

## 1. Automated checks

1. Run all quality gates: `mise run check`.
2. Run the feature tests: `mise exec -- go test ./internal/queue/... ./internal/carder/... ./internal/store/... ./internal/app/...`.

| Spec item | Test evidence |
|---|---|
| US1 1–3, FR-002, FR-010 | queue packing table tests; carder test with the design example and `card.example.json` as the fake answer; search finds the card for "webhook timeout" |
| US1 4, edge cases | validator table tests (skip with cards, empty answer, > 5 cards, run rules) |
| US1 6, SC-006 | fixture `run_night.jsonl` of feature 004 with a fake answer of 1 `run` + 3 cards; a fake answer with 2 `run` cards is rejected |
| US2 1–3, FR-012, SC-008 | fake provider that is invalid twice, then down; injected clock steps 15 min → 1 h → 6 h; no 5th attempt |
| US2 4 | stop during a fake slow call; after start the segments are `pending`, no cards |
| US2 5, FR-011 | rebuild of a batch; one transaction; FTS integrity check |
| US3 1–5, SC-002 | `budget.daily_cards = 3`, 10 batches; one `budget.exhausted`; resume after the clock passes local midnight; a call that crosses the limit is stored |
| FR-013a | fake provider returns `LimitError`; no attempt is counted; state `paused_limit` |
| US4, FR-022 | two cards with shared entities; one link with weight 2 |
| US5, SC-005 | rebuild with equal text; the fake provider has 0 calls |
| US6, FR-014–FR-017 | `claudecli` with a fake command and recorded outputs; `anthropicapi` with `httptest.Server`; not-ready cases |
| SC-007 | secrets fixture of feature 003 in a segment and in a fake answer; 0 secrets in the provider input, the cards, `llm_calls.error` and the log |
| Drift guard | test compares the validator constants with `docs/design/card.schema.json` |

## 2. Daemon with a fake provider (no cost)

1. Build the daemon: `mise run build`.
2. Run the end-to-end test: `mise exec -- go test ./internal/app/ -run TestCarderEndToEnd -v`.
3. Expect: the test passes. The test daemon collects a fixture session, the fake provider makes a
   card, the daemon stops with exit code 0, and `search` finds the card (one `error_fix` row).
4. Run the status tests: `mise exec -- go test ./internal/app/ -run "TestBuildStatusCarderJSON|TestStatusReportCarderText" -v`.
   Expect: both pass. They check the `carder` block of `memortex status --json` (`state`, `today`).

## 3. Real provider (manual, small cost)

> **Caution**: On the first start, the backfill sends old sessions to the LLM. The default limits
> (300 cards, $1.00 per day) bound the cost of one day. Stop the daemon after step 5 if you only
> want a short check.

1. Start the daemon: `bin/memortex run`.
2. Work in Claude Code for a few messages, then wait 30 minutes or start a new message.
3. Run `bin/memortex status`.
4. Expect: the `carder` block shows `today` with cards and a cost of at most $1.00.
5. Run `bin/memortex search "<a word from your session>"`. Expect: a card of your session.
6. Check that no new transcript folder appeared for the LLM working folder under
   `%USERPROFILE%\.claude\projects\`.

## 4. Provider measurement (optional, PRD §7)

1. Put ~20 redacted batches in `internal/carder/testdata/measure/` (local only, git-ignored).
2. Run `mise exec -- go test ./internal/app/ -tags measure -run Measure -v`.
3. Record cost per card, time per card and validity rate for each provider in a new section
   "R16 Measurement result" of `specs/005-card-generation/research.md`.
