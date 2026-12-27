# Code Review: Phase 2

**Date**: 2026-11-05
**Feature**: specs/003-secret-redaction
**Scope**: git diff 003-secret-redaction...HEAD (tasks T003, T004, T005; commits 2c4b267, 509128f, cd11a34, 6797887)
**Files reviewed**: 4 (`internal/redact/redact.go`, `internal/redact/redact_test.go`, `internal/redact/rules.go`, `internal/redact/rules_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md, tasks.md (Phase 2), contracts/redact-api.md, research.md R2–R5,
constitution.md, CLAUDE.md, AGENTS.md. `go test ./internal/redact/ -count=1 -cover` passes;
coverage is 95.7% of statements.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Skip path of RegexpRule loses the leading context byte

- **Category**: Correctness
- **File**: `internal/redact/rules.go:40` (claim in the comment at `internal/redact/rules.go:13`)
- **Problem**: The normal restart (line 46) keeps one byte of context, so `^`, `\A` and `\b`
  do not match at the restart point. The skip path (`offset += loc[0] + 1`) moves the slice start
  to a byte with no context. On the new slice, `^`/`\A`/`\b` match at position 0 again, which is
  in the middle of a word. Example: rule `\b([A-Za-z0-9]{8})` on `"ABCD1234xEFGH5678"` gives
  spans `[0,8]` and `[8,16]`; `FindAll` on the full text gives only `[0,8]`. Example 2: rule
  `(?:^|[^A-Za-z0-9])([A-Z0-9]{8})` on `"ABCD1234EFGH5678"` gives two spans instead of one.
  The research R5 patterns cannot reach this path (their trailing classes or boundaries prevent a
  group start at `e-1`), so built-in rules are safe today. A future rule (US4, FR-013) can reach it.
  The effect is over-masking, not a leak, but the doc comment promises behavior that the code does
  not give.
- **Recommendation**: Keep one context byte on the skip path too. For example, restart at
  `offset + loc[0]` with a flag that rejects any match whose group starts before `minStart`, and
  advance by one byte while the group start stays below `minStart`. Or correct the comment to say
  that the guarantee holds only for the normal restart. Add a test with a group class that accepts
  the last byte of the previous group (for example `\b([A-Za-z0-9]{8})` on `"ABCD1234xEFGH5678"`).

### [INFO] Restart position differs from the wording in research R5 and T005

- **Category**: Spec compliance
- **File**: `internal/redact/rules.go:46`
- **Problem**: research.md R5 (line 77) and T005 say the search restarts "one byte/character
  after the end of group 1". The code restarts at the last byte of the group (`e-1`). The code
  choice is deliberate (commit 6797887, "keep context after restart") and is better: it keeps
  leading context for `^`/`\b`. But the design docs now describe a different algorithm.
- **Recommendation**: Update research R5 (and the T005 text, if tasks.md is still edited) to
  describe "restart at the last byte of the group and skip matches that start before the group
  end".

### [INFO] Possible: a rejected overlapping span leaves part of a secret visible

- **Category**: Correctness
- **File**: `internal/redact/redact.go:122-127`
- **Problem**: A candidate span that overlaps an accepted span is dropped in full. Its bytes
  outside the accepted span stay unmasked. Two cases: (1) a lower-priority secret that only
  partly overlaps a higher-priority one (the test at `internal/redact/redact_test.go:176` "total equals sum of ByType"
  shows `3` left visible); (2) a secret span that contains or touches an existing
  `[REDACTED:x]` marker is dropped completely. This matches contract C3 and C4, so it is not a
  spec violation. But spec Assumptions say "a missed secret is not acceptable; when in doubt, the
  rule masks". With real rules from later phases (for example `env_secret` value that contains a
  JWT plus a suffix) the suffix stays visible.
- **Recommendation**: Decide this in Phase 3–5 with real rules. Options: mask the uncovered rest
  of a rejected span, or add a corpus/fuzz property that no byte of any candidate span survives.
  If the current behavior stays, note it in research R2.

### [INFO] Possible: RegexpRule with nil regexp or a bad group silently never matches

- **Category**: Correctness
- **File**: `internal/redact/rules.go:20`
- **Problem**: When `re` is nil or `group` is out of range, `Find` returns nil on every call.
  `New` cannot see this, so the rule set is valid but the type never masks anything. For a
  redaction library a silently disabled rule is a missed secret. The FR-014 positive cases will
  catch it for built-in types, but not for a caller-built rule.
- **Recommendation**: Check `re` and `group` in `RegexpRule` and panic at build time (built-in
  rules are fixed in code), or return a `Rule` with `Find == nil` so that `New` reports the error
  (C7).

### [INFO] Possible: quadratic accept step for many spans

- **Category**: Performance
- **File**: `internal/redact/redact.go:128`
- **Problem**: `slices.Insert` moves the tail of `accepted` on each insert. Spans are sorted by
  priority first, so spans of later rules are inserted in the middle. The cost is O(R × A) in the
  worst case (R rule spans, A accepted spans), for example a re-run on a large, heavily redacted
  text where many protected markers are accepted first. Normal texts have few spans, so SC-004
  (1 MB under 1 s) is likely safe.
- **Recommendation**: Check this in T021 (`BenchmarkRedact1MB`), also with a 1 MB input that is
  already redacted. If needed, collect accepted spans per rule and merge, or use an interval
  bitmap of covered bytes.

### [INFO] Concurrency test does not run with the race detector

- **Category**: Test quality
- **File**: `internal/redact/redact_test.go:300` (`TestConcurrent`); `mise.toml:69` (`go test ./...`)
- **Problem**: `TestConcurrent` only compares results. Without `-race`, a data race in
  `Redact` (FR-012) can pass this test. The current code has no shared mutable state, so this is a
  guard for later rules (for example a custom `Find` with a cache).
- **Recommendation**: Run `go test -race ./internal/redact/` in CI, or add a separate race job
  when CGO is available.

## Positives

- The API matches `contracts/redact-api.md` exactly: `Result`, `Rule`, `RegexpRule`,
  `Redactor`, `New`, `Default`, `(*Redactor).Redact`, `(*Redactor).Types`, `Redact`.
- The engine follows research R2: one pass over the original text, sort by priority, start and
  length, accept non-overlapping spans, then one left-to-right build. Bytes outside spans are
  copied as is (C2).
- Existing markers get priority 0 and are not counted, so the step is idempotent (C4, FR-009).
- Invalid spans (out of range, `start >= end`) are dropped without a panic (C8). `ByType` is nil
  when `Total == 0` (C9).
- `New` errors contain only the rule index, name and reason, never text (FR-015, constitution II).
- `Default()` uses `sync.OnceValue`; the `Redactor` is immutable and safe for concurrent use.
- Tests are test-first (T003 red commit with a stub), cover C1–C9 with exact text and count
  assertions, and include CRLF, Cyrillic, emoji and invalid UTF-8 bytes. `RegexpRule` restart
  behavior has its own focused tests (adjacent matches, leading context, `\b`).
- No synthetic secret is written as one literal; markers are built with `marker(...)` (research R9).

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/003-secret-redaction/reviews/phase-2-workflow-kit-review.md
