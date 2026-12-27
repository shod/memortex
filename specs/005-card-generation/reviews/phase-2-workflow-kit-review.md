# Code Review: Phase 2

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (tasks T005–T014, plus test fix c1f3fd3 for T009)
**Files reviewed**: 20
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Not verified: the review did not run tests or `mise run check` (read-only mode). The T012 coverage
target (`internal/queue` ≥ 80 %) was not measured.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 1 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 1 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **4** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Unknown `llm.provider` falls back to `claude-cli` instead of "not ready"

- **Category**: Spec compliance
- **File**: `internal/carder/settings.go:63` (also `internal/carder/settings_test.go:163`)
- **Problem**: `ReadSettings` maps an unknown provider name (for example `openai`) to the default
  `claude-cli` with a warning. FR-017 and US6 scenario 3 say that an unknown provider name must stop
  the carder with state `not_ready` and one clear error. T046 also expects
  `NewProvider(unknownName)` to give an `ErrNotReady` provider. With this code `NewProvider` never
  sees the unknown name, so the carder silently uses (and pays for) `claude-cli`. T014 and research
  R13 ("out-of-range values fall back to the default") conflict with FR-017 here, and the code
  follows T014.
- **Recommendation**: Resolve the spec/plan conflict first (project rule: stop and ask). Likely fix:
  keep the raw `llm.provider` value in `Settings.Provider` (fall back only when the key is missing
  or empty) and let `NewProvider` return a not-ready provider for an unknown name. Update the test
  case at `settings_test.go:163` and research R13.

### [WARNING] Split also cuts at non-speaker line boundaries

- **Category**: Spec compliance
- **File**: `internal/queue/split.go:62` (test `internal/queue/split_test.go:48`)
- **Problem**: FR-002, research R3 and T009 say the text is cut only before lines that start with
  `USER:` or `ASSISTANT:`, and a single line longer than the limit is cut at the limit. The code adds
  a third rule: a speaker block longer than `maxChars` is cut at any line end. This is new behavior
  that the spec does not describe. It is probably a better choice than a mid-line cut, but the spec
  and the code now disagree.
- **Recommendation**: Confirm the rule with the owner and record it in research R3 / FR-002, or
  remove the line-level step so that only a single too-long line is cut by runes.

### [WARNING] Synthetic secret written as one string literal

- **Category**: Security
- **File**: `internal/carder/settings_test.go:158`
- **Problem**: `const secret = "sk-ant-SECRET-pasted-by-mistake"` is a full `sk-ant-` token that
  matches the `anthropic_key` pattern of `internal/redact/fixed.go:14`. The tasks.md "Secret scanner
  rule" forbids a synthetic secret as one literal in a Go file; `betterleaks` or a future rule can
  flag it.
- **Recommendation**: Build the value from parts at run time, as in
  `internal/app/logsafety_test.go:66` (`"sk-ant-" + "api03-" + ...`) or with the `secretToken`
  builder of `internal/collector/claudecode/secrets_test.go`.

### [WARNING] Linter rule disabled without a recorded human decision

- **Category**: Maintainability
- **File**: `internal/carder/settings.go:78`
- **Problem**: `//nolint:containedctx` stores a `context.Context` in the `settingsReader` struct.
  The exception is narrow and has a reason, but constitution V and AGENTS.md also require a human
  decision for any linter exception. The exception is easy to avoid.
- **Recommendation**: Pass `ctx` as a parameter to `raw` / `text` / `enum` / `integer` / `float`
  and remove the `nolint` comment, or record the human approval (for example in plan.md
  Complexity Tracking).

### [INFO] Float budget comparison can miss the limit by a rounding error

- **Category**: Correctness
- **File**: `internal/queue/budget.go:52`
- **Problem**: Possible: `CostUSD` will be a SQLite `SUM` of many `REAL` values. A sum such as
  `0.9999999999` against `USD = 1.00` gives "not exceeded", so one more call can run. The overrun is
  at most one call, so the impact is small.
- **Recommendation**: Optionally compare with a small epsilon or round `CostUSD` to cents (or
  micro-dollars) before the check, and add a test case.

### [INFO] Missing-key warning repeats on every batch

- **Category**: Test quality
- **File**: `internal/carder/settings.go:92`
- **Problem**: `ReadSettings` runs before every batch (FR-020). A missing or bad key logs one
  warning per call, so the same warning repeats on each batch. The tests check "one warning per
  call" only. This is acceptable for T014 but can flood the log later.
- **Recommendation**: When the carder loop is built (US1/US6), log a bad key only when its value
  changes, or keep the last warned state in the carder.

### [INFO] Confusing `@modified-by` tags across features

- **Category**: Maintainability
- **File**: `internal/store/store.go:24`, `internal/store/schema_test.go:72`
- **Problem**: `SchemaVersion` now has `@created-by T006` and `@modified-by T006`; the first T006 is
  from an earlier feature. `TestMigrationMatchesDesignSchema` lists `@modified-by T049` and then
  `@modified-by T006`. Task IDs repeat across features, so the tags do not identify the change.
- **Recommendation**: Add the feature to the tag (for example `@modified-by 005/T006`) or follow the
  project convention for cross-feature tags.

### [INFO] Indexes of `llm_calls` have no direct test

- **Category**: Maintainability
- **File**: `internal/store/carder_test.go:94`
- **Problem**: T005/T006 name `idx_llm_calls_day` and `idx_llm_calls_batch`. The tests check
  columns and defaults, but not the indexes. `TestMigrationMatchesDesignSchema` covers them only
  because `docs/design/schema.sql` has the same indexes.
- **Recommendation**: Optionally assert both index names in `sqlite_master` in
  `TestLLMCallsColumnsAndDefaults`.

## Positives

- Migration `0003_carder.sql` matches data-model.md column by column (defaults, `CHECK` on
  `outcome`, `CHECK (id = 1)`, `ON DELETE SET NULL`, both indexes, `INSERT OR IGNORE` settings), and
  `docs/design/schema.sql` is kept in step and guarded by `TestMigrationMatchesDesignSchema`.
- `TestUpgradeV2ToV3KeepsData` checks a real v2 → v3 upgrade with data and a user-set value
  (constitution IV).
- Queue rules are small, pure functions with table tests for edge cases: empty input, oversize
  first segment, `run` first and in the middle, CRLF, Cyrillic runes, DST days in `Europe/Warsaw`,
  zero limits as a stop switch.
- The test fix c1f3fd3 is correct (11 + 16 = 27 > 24, 16 + 9 = 25 > 24); it fixes wrong test
  arithmetic and does not weaken the test, and the greedy case at `maxChars: 27` still covers packing.
- `settings.go` never logs a setting value, and the tests check that a secret-like bad value does
  not reach the log (FR-009, R15).
- Provider errors (`notReadyError`, `LimitError`, `CallError`) return fixed or safe texts only, and
  the fake provider is thread-safe with a blocking mode for slow-call tests.

REVIEW_RESULT: critical=0 warning=4 info=4 report=specs/005-card-generation/reviews/phase-2-workflow-kit-review.md
