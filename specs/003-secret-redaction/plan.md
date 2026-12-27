# Implementation Plan: Secret Redaction

**Branch**: `003-secret-redaction` | **Date**: 2026-11-05 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/003-secret-redaction/spec.md`

## Summary

Add the package `internal/redact`. It masks secrets in free text and returns the masked text plus
counts per type. The package has 11 built-in rules in a fixed priority order. Eight fixed-format
types use RE2 regexps from the standard library. `db_url` masks only the password. `env_secret`
covers assignment lines, YAML and JSON keys, long CLI flags and URL query parameters, with value
exceptions. `high_entropy` uses Shannon entropy over tokens that paths and URLs split. All rules run
on the original text. Spans that do not overlap are picked by priority. Then the output is built
in one pass. This gives "count once", idempotency and byte-exact text outside secrets. Tests build
synthetic secrets at run time, so the secret scanner needs no exception. Details:
[research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: standard library only (`regexp`, `math`, `strings`, `sort`/`slices`;
`math/rand/v2` in tests)

**Storage**: N/A. No schema change; feature 004 writes `Result.Total` to `segments.redactions`

**Testing**: `go test`; table tests per type (≥ 3 positive and ≥ 3 negative cases); a meta test
for type coverage; a clean-text corpus in `internal/redact/testdata/`; a benchmark and a 1 MB timing
test (skipped in CI); a parallel-use test

**Target Platform**: Windows 11 (primary), Linux (CI)

**Project Type**: library package inside the single Go binary `memortex`

**Performance Goals**: 1 MB of text in < 1 s (SC-004); expected tens of milliseconds

**Constraints**: `CGO_ENABLED=0` (NFR-04); linear-time matching (RE2); no I/O and no logging in
the package (FR-011, FR-015); coverage ≥ 80% (NFR-08)

**Scale/Scope**: 11 built-in types; inputs from a few bytes to several MB per call

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | How the plan complies |
|---|---|---|
| I. Local-first | PASS | Pure function; no network, no files |
| II. Secrets | PASS | This feature is the redaction step itself. Table tests with positive and negative cases for every type, plus a meta test that fails when a type has no cases (R10). `Result` never holds secret text (FR-015) |
| III. Cheap by design | PASS (n/a) | No LLM calls; deterministic code |
| IV. Single writer | PASS (n/a) | No database access |
| V. Quality gates | PASS | `internal/redact` already exists in `.go-arch-lint.yml` as a leaf; no linter or scanner exception (R9) |
| VI. Test-first | PASS | Redaction is core logic: table tests and `testdata/` come first, then the rules |
| VII. Traceable | PASS | Spec Traceability filled; tasks reference spec FR/US IDs |
| VIII. Simplicity | PASS | No new module; one `Rule` struct and one constructor instead of an interface hierarchy |
| IX. Input drift | PASS | Any string, also invalid UTF-8, is a valid input; bad rule spans are ignored, not a panic (contract C6, C8) |
| X. Windows-first | PASS | CRLF in private key blocks and in line rules; Windows paths are not masked (R8) |

### New third-party modules (constitution VIII)

None.

Post-design re-check: PASS. No violations, Complexity Tracking stays empty.

## Project Structure

### Documentation (this feature)

```text
specs/003-secret-redaction/
├── plan.md              # This file
├── research.md          # Phase 0
├── data-model.md        # Phase 1
├── quickstart.md        # Phase 1
├── contracts/
│   └── redact-api.md    # Phase 1: Go API of internal/redact
├── checklists/
│   └── requirements.md  # spec quality checklist
└── tasks.md             # Phase 2 (/speckit-tasks)
```

### Source Code (repository root)

```text
internal/redact/
├── doc.go               # package overview, marker format, link to the spec
├── redact.go            # Result, Rule, Redactor, New, Default, Redact, Types; span selection (R2)
├── rules.go             # built-in rule list in priority order (R4); RegexpRule
├── fixed.go             # fixed-format patterns (R5)
├── envsecret.go         # env_secret forms, name check, value exceptions (R6)
├── dburl.go             # db_url (R7)
├── entropy.go           # high_entropy tokens, exclusions, Shannon entropy (R8)
├── redact_test.go       # API, overlap, idempotency, CRLF, Unicode, empty input, New errors
├── cases_test.go        # per-type table cases built at run time (R9) + meta test (R10)
├── corpus_test.go       # clean-text false-positive rate (SC-002)
├── perf_test.go         # benchmark + 1 MB timing test, skipped in CI (R11)
└── testdata/
    └── clean_corpus.txt # ≥ 200 lines of normal developer text, no secrets
```

**Structure Decision**: One leaf package `internal/redact`, already declared in
`.go-arch-lint.yml`. No other package changes in this feature. Callers connect it in features
004, 005 and 010 (spec Traceability, research R12).

## Complexity Tracking

No violations.
