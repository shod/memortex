# Code Review: Phase 1

**Date**: 2026-12-28
**Feature**: specs/043-codex-cli-provider
**Scope**: git diff 043-codex-cli-provider...HEAD (branch `phase/1-043-codex-cli-provider`, tasks T001 and T002)
**Files reviewed**: 14
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] No fixture has two `agent_message` items

- **Category**: Test quality
- **File**: `internal/carder/codexcli/testdata/ok.jsonl:3`
- **Problem**: The contract (`contracts/codex-command.md`) says "the last one wins" for
  `agent_message`. Task T005 tests this rule with "one test per fixture". Each fixture of T002 has
  at most one `agent_message` item, so possible that no fixture can prove the rule. The list of
  fixtures in T002 does not ask for this file, so the phase is complete.
- **Recommendation**: In Phase 2 (T005), add a fixture with two `agent_message` items, or build
  the input in the test.

### [INFO] Each error fixture has both an `error` line and a `turn.failed` line

- **Category**: Test quality
- **File**: `internal/carder/codexcli/testdata/limit.jsonl:3`
- **Problem**: The contract accepts `error` **or** `turn.failed` as a failure. The fixtures
  `limit.jsonl`, `auth.jsonl`, `schema_error.jsonl` and `provider_error.jsonl` always hold both
  lines. A possible reader that handles only one of the two event types passes all fixture tests.
- **Recommendation**: In Phase 2 (T005), add one case with only `turn.failed` and one case with
  only `error`.

### [INFO] `fakecodex` copies the body of `fakeclaude`

- **Category**: Maintainability
- **File**: `internal/carder/codexcli/testdata/fakecodex/main.go:21`
- **Problem**: The `main` function repeats the code of
  `internal/carder/claudecli/testdata/fakeclaude/main.go` with other variable names. The new parts
  are `FAKECODEX_STDERR` and `recordSchema`. T002 asks for this model ("after the model of
  fakeclaude"), and the code is test data, so this is accepted. A possible later change of the
  record format needs an edit in two files.
- **Recommendation**: No change now. Keep the two fake commands in step when one of them changes.

## Positives

- T001 is a pure move. The bodies of `KillTree`, `SafeText`, `SafeToken` and `IsLimitText` in
  `internal/carder/cliproc.go` are the same as the removed code. `claudecli.go` calls the shared
  functions and has no unused import.
- No test file of `internal/carder/claudecli` changed. `go test ./internal/carder/
  ./internal/carder/claudecli/` passes, and that package still covers `KillTree` through
  `TestCallTimeoutKillsProcess` and `TestCallCanceled`.
- Constitution principle II holds: `SafeText` still redacts before it cuts the text, and the
  test "masks a secret" goes red when the redaction is removed. The test builds the secret at run
  time, so the file holds no secret.
- The table tests cover each case that T001 names, and also a cut by characters (not bytes) and
  the 64-character limit of `SafeToken`.
- No new architecture exception: `carder` already may depend on `redact` in `.go-arch-lint.yml`
  (research R11).
- `fakecodex` has every behavior of T002: `FAKECODEX_OUT`, `FAKECODEX_RECORD` (`args.json`,
  `stdin.txt`, `cwd.txt`, `schema.json`), `FAKECODEX_STDERR`, `FAKECODEX_SLEEP` and
  `FAKECODEX_EXIT`. `go vet` passes for it.
- All nine fixtures of T002 exist and match the rows of `contracts/codex-command.md`. `ok.jsonl`
  holds the tokens 11941 and 208. The fixtures use LF line ends and demo data only.
- The phase adds no config key, limit, migration, parser or port, so the wiring, data safety and
  parser rules of `memortex-review` have nothing to check here. Phase 1 has no User Story, so no
  end-to-end test is due.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/043-codex-cli-provider/reviews/phase-1-workflow-kit-review.md
