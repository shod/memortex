# Code Review: Phase 6

**Date**: 2026-11-29
**Feature**: specs/032-bundles-and-profiles
**Scope**: git diff 032-bundles-and-profiles...HEAD (T040–T043, 4 commits)
**Files reviewed**: 5
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Context read: `tasks.md` Phase 6, `contracts/bundle-files.md` "Problems",
`contracts/status-output.md`, `AGENTS.md`, `CLAUDE.md`. No `.specify/memory/constitution.md` rules
were applied beyond `AGENTS.md`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Reserved id drops the file, the contract says "the profile is disabled"

- **Category**: Spec compliance
- **File**: `internal/bundle/catalog_problems_test.go:88`
- **Problem**: The contract table (`contracts/bundle-files.md`, "Problems") gives the effect
  "the profile is disabled" for a bad or reserved id. The test case is named "reserved id drops the
  file" and asserts only that the built-in `default` stays active. For `default` this is the only
  sensible outcome, but a bad (not reserved) id has no fixture row, so the effect for that case is
  not pinned.
- **Recommendation**: Possible gap. Align the contract wording with the "file is dropped" effect,
  or add a row for a bad id (for example `id: "Bad Id"`) that asserts the chosen effect.

### [INFO] Broken YAML message has no `yaml:` prefix that the contract example shows

- **Category**: Spec compliance
- **File**: `internal/bundle/catalog_problems_test.go:71`
- **Problem**: The contract example is `yaml: did not find expected key`. The test checks the prefix
  `did not find expected`, so the real message starts without `yaml: `. The contract marks it as an
  example, so this is a possible wording drift only.
- **Recommendation**: Update the example in `contracts/bundle-files.md` to the real text, or keep
  as is.

### [INFO] Problem column is not asserted in the app-level log test

- **Category**: Test quality
- **File**: `internal/app/profiles_test.go:554`
- **Problem**: The test checks `file` and `line` and the prefix `profiles/broken.yaml:5:` of the
  new `problem` attribute, but not the `column` value. A regression that logs column 0 or 1 would
  pass here (the bundle table test covers the catalog column, not the log attribute).
- **Recommendation**: Assert `rec["column"]` and the full `problem` string
  (`profiles/broken.yaml:5:<col>: card type "outage" is not declared`).

### [INFO] Scope state test does not prove much about coupling

- **Category**: Test quality
- **File**: `internal/app/profiles_test.go:612`
- **Problem**: Possible weak test. The scope runner does not read `profiles/` at all, so
  `reflect.DeepEqual(before, after)` holds even if profile problems were handled badly in the
  profile runner. The test guards against a future coupling, which is fine, but it runs no profile
  runner next to the scope runner.
- **Recommendation**: Optional: run the profile runner on the same bundle folder in the same test
  and check that it logs the problems while the scope input stays equal.

### [INFO] Redaction of status output is checked through the store only

- **Category**: Test quality
- **File**: `internal/app/profiles_test.go:637`
- **Problem**: T041 asks that problem messages "in the log and in `status`" are redacted. The test
  checks the log and the stored `ProfileState`. The `! profile error:` line in `status.go` reads
  from that store, and `status_profiles_test.go` covers the line format, so the chain is covered
  in two parts but not end to end. Also `recs[0]` assumes the first logged problem is the leaky
  one (true for the current fixture).
- **Recommendation**: Optional: render the status block from the stored state in this test and
  check that it has `[REDACTED:` and no token.

## Positives

- The T042 fix is small and correct: `Rule.Column` is set from the rule entry node in
  `loadRules` and used for the "rule profile is not active" problem, so the column now matches the
  other rule problems (column 5 in the fixture), not a fixed `1`.
- The `problem` log attribute builds the contract form `file:line:col: msg` from values that
  already went through `internal/redact`, and keeps the old structured fields for compatibility.
- The table test in `catalog_problems_test.go` covers every problem fixture with exact file, line,
  column and message, checks disabled, dropped and still-active items, rule fall-through, and that
  built-in types and the default profile always survive.
- Separate tests pin bundle-relative slash paths, ignored non-`.yaml` files and nested-folder
  warnings.
- App tests cover the main FR-021 behaviors: a broken profile still gives a profile function,
  disabled rules fall through to the next rule or `default`, and a broken `bundle.yaml` still loads
  the bundle's own `profiles/` and `card-types/`.

REVIEW_RESULT: critical=0 warning=0 info=5 report=specs/032-bundles-and-profiles/reviews/phase-6-workflow-kit-review.md
