# Code Review: Phase 4

**Date**: 2026-11-05
**Feature**: specs/003-secret-redaction
**Scope**: git diff 003-secret-redaction...HEAD (tasks T008, T009, T010, T011)
**Files reviewed**: 5 (`internal/redact/cases_dburl_test.go`, `internal/redact/cases_env_test.go`, `internal/redact/dburl.go`, `internal/redact/envsecret.go`, `internal/redact/rules.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Note: `docs/design/architecture.md`, `docs/design/tui-decision.md` and `docs/prd.md` have uncommitted changes in the working tree. They are not part of this phase and were not reviewed.

Verification: `mise exec -- go test ./internal/redact/ -count=1` passes. The findings below were confirmed with a scratch copy of the package outside the repository (no project file changed).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 2 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `db_url` does not mask a password with an empty user name

- **Category**: Security
- **File**: `internal/redact/dburl.go:9`
- **Problem**: The user part is `[^\s:/?#@]+`, so it needs at least one character. The common Redis form with an empty user (`redis://`, then `:`, the password, `@localhost:6379/0`) is not masked (confirmed: output unchanged, `ByType` empty). `env_secret` does not catch it either, and a short password is below the `high_entropy` threshold. The pattern follows research R7 exactly, so this is a gap in the design.
- **Recommendation**: Allow an empty user (`[^\s:/?#@]*`) in R7 and in `dbURLRe`. Add a positive case `redis://:<pw>@host` to `cases_dburl_test.go`. Keep the negative case for an empty password.

### [WARNING] `env_secret` misses assignments that are not at the start of a line

- **Category**: Security
- **File**: `internal/redact/envsecret.go:28`
- **Problem**: Form 1 is anchored to the line start (`^[ \t]*(?:export[ \t]+)?`). Common agent commands leak the value: `docker run -e POSTGRES_PASSWORD=<pw> postgres`, `env API_TOKEN=<pw> ./run`, `A=1 DB_PASSWORD=<pw> cmd`, and PowerShell `$env:DB_PASSWORD = "<pw>"` (confirmed: all unchanged). This matches research R6, so the implementation is correct against the plan. But Bash and PowerShell commands are the main input of the collector.
- **Recommendation**: Decide in R6 if form 1 should also match after a word boundary (for example after whitespace, `-e `, `--env `, or `$env:`). If the gap is accepted, record it as a known limitation in the spec edge cases.

### [WARNING] `db_url` greedy password crosses quotes and removes text outside the secret

- **Category**: Correctness
- **File**: `internal/redact/dburl.go:9`
- **Problem**: Group 1 is `[^\s/?#]+` and runs to the last `@` before a host character. It does not stop at quotes or commas. Example: a JSON line with two fields, `"a"` holds a Redis URL with user `u` and host `h1`, and `"b"` holds `u2@h2`. The password group runs from the first password up to `@h2`, so the output keeps only `"a"` with the marker followed by `@h2`. The host `h1` and the JSON key `b` are lost. This breaks FR-006 (the host must stay) and FR-010 (no change outside the secret). The case is rare and fails in the safe direction (over-masking).
- **Recommendation**: Exclude `"`, `'` and `` ` `` from the password class (for example `[^\s/?#"'`]+`). Add a test with two URLs in one JSON line without whitespace.

### [INFO] An unquoted `env_secret` value stops at a quote character

- **Category**: Security
- **File**: `internal/redact/envsecret.go:15`
- **Problem**: The unquoted value is `[^\s'"]+`. For a value `abc"def` after `PASSWORD=`, only `abc` is masked, so part of the value (`"def`) stays visible. A value that starts with an unterminated quote does not match at all. Possible partial leak, rare in practice.
- **Recommendation**: Consider letting an unquoted value run to whitespace (`[^\s]+`) when it does not start with a quote. Add a test for the chosen behavior.

### [INFO] Code lines and boolean flags give `env_secret` false positives

- **Category**: Correctness
- **File**: `internal/redact/envsecret.go:47`
- **Problem**: Form 4 masks the next argument after any long flag with a secret word: `tool --no-password-prompt file.txt` becomes `tool --no-password-prompt [REDACTED:env_secret]`. Form 1 also matches code: in a Python line that assigns `os.environ["X"]` to a variable `password`, the text up to the first quote is replaced with the marker. Research R6 accepts false positives ("when in doubt, mask"), and SC-002 measures the rate.
- **Recommendation**: No change now. Watch these shapes in the SC-002 control set (Phase 5). If the rate is high, skip flag names that start with `no-` or end with `-file`/`-prompt`.

### [INFO] A raw `/`, `?` or `#` in a URL password is not masked

- **Category**: Correctness
- **File**: `internal/redact/dburl.go:9`
- **Problem**: Possible leak. `postgres://u:p/ss@host/db` is unchanged, because the password class excludes `/?#`. Correct URLs percent-encode these characters, so this is mostly a malformed-input case.
- **Recommendation**: Keep as is, or document it in R7 as a known limit.

### [INFO] No CRLF case for the colon form of `env_secret`

- **Category**: Test quality
- **File**: `internal/redact/cases_env_test.go:49`
- **Problem**: Form 2 has explicit `\r?$` handling (`internal/redact/envsecret.go:35`), but no table case uses CRLF line endings. The behavior is correct now (confirmed: `password: x\r\nuser: y\r\n` keeps `\r\n`), but a later change can break it without a failing test. FR-010 requires line endings to stay.
- **Recommendation**: Add one positive case with `\r\n` for form 2 and one for form 1.

## Positives

- Both rules follow research R6 and R7 closely: the pattern, the name normalization, the value exceptions and the rule order in `builtinRules()` (R4: after `telegram_token`, `db_url` then `env_secret`).
- `db_url` reuses `RegexpRule` and only sets `Marker = "password"`. So the count goes to `db_url` and the text gets the password marker, as FR-006 asks.
- `envForms` keeps the name and value group indexes next to each regexp. `firstGroup` and the sort plus `slices.Compact` keep `findEnvSecrets` short and clear.
- The test cases cover every item of T008 and T009: all four forms, `#` handling, name normalization, the placeholder, all listed negative cases and the `anthropic_key` overlap (FR-008).
- Test secrets are built at run time from parts and low entropy values (R9, FR-016), so later rules do not change the expected output.
- `fixedRules()` returns a new slice on each call, so the `append` in `builtinRules()` does not change shared state.

REVIEW_RESULT: critical=0 warning=3 info=4 report=specs/003-secret-redaction/reviews/phase-4-workflow-kit-review.md
