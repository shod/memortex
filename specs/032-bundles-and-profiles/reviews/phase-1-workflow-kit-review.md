# Code Review: Phase 1

**Date**: 2026-11-28
**Feature**: specs/032-bundles-and-profiles
**Scope**: git diff 032-bundles-and-profiles...HEAD (commits 9405c87 T002, 6869f21 T003)
**Files reviewed**: 71 (66 YAML bundle fixtures in `internal/bundle/testdata/profiles-*`, 5 JSON answer fixtures in `internal/carder/testdata/profiles/`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 4 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Unknown-key fixture also lacks a required key

- **Category**: Test quality
- **File**: `internal/bundle/testdata/profiles-unknown-key/profiles/typo.yaml:4`
- **Problem**: Possible ambiguity. The file has the unknown key `instruction` and so it also has no required key `instructions`. A loader can report two problems for this file (unknown key and missing key). The T040 table test expects one message, `unknown key "instruction"`, at line 4.
- **Recommendation**: In T040, either assert only that the `unknown key "instruction"` problem is present, or define in the loader that an unknown key stops the checks of that file (the contract says "the file is disabled").

### [INFO] No rule routes to the custom-type profile

- **Category**: Test quality
- **File**: `internal/bundle/testdata/profiles-custom/profiles/rules.yaml:3`
- **Problem**: Possible gap. `profiles-custom/` declares profile `incident-review` with type `incident`, but `rules.yaml` has only the `runbooks/*.md → runbook` rule. An end-to-end test of US2 (T027) that resolves a markdown path to a profile that allows `incident` cannot use this fixture through `Resolve`.
- **Recommendation**: If T027 needs path resolution, add a rule such as `incidents/*.md → incident-review` when T027 starts. If T027 builds the profile directly, no change is needed.

### [INFO] No fixture for a rule that points to a disabled profile

- **Category**: Test quality
- **File**: `internal/bundle/testdata/profiles-bad-yaml/profiles/rules.yaml:3`
- **Problem**: Possible gap. T041 checks that "a markdown path that matches the rule of the disabled profile gets the next rule or `default`". In every problem fixture, the rules point only to the valid `runbook` profile. No rule points to the disabled profile (`broken`, `typo`, `default`, `outage-notes`, `empty`, `uses-bad-type`, `leaky`).
- **Recommendation**: When T041 starts, add a rule to a disabled profile (for example `broken/*.md → broken` in `profiles-bad-yaml/`), or create the bundle in a temp folder inside the test.

### [INFO] No fixture for non-.yaml files and nested folders

- **Category**: Test quality
- **File**: `specs/032-bundles-and-profiles/tasks.md:163`
- **Problem**: Possible gap. T040 checks that "files that are not `.yaml` are ignored" and that "a nested folder inside `profiles/` gives a warning" (contracts/bundle-files.md "Layout"). No fixture from T002 has a non-`.yaml` file or a nested folder. T002 does not require them, so this is not a T002 defect.
- **Recommendation**: In T040, create these cases in `t.TempDir()`, or add them to one fixture folder (for example `profiles-valid/profiles/README.txt` and `profiles-valid/profiles/nested/x.yaml`) and check that other tests do not depend on the exact file list.

## Positives

- All 14 fixture folders from T002 exist with the names, keys and values that T002 and contracts/bundle-files.md require (`packs: [base]`, `profile_version: 3` over pack version 1, the two rules in `profiles-valid/`, `instruction` typo, reserved id `default`, undeclared type `outage`, `packs: [meetings]` without a folder, rule to profile `x`, `source: email` before a valid rule, broken `card-types/` file used by a profile).
- Every problem fixture also has a valid `runbook` profile and rule, so T040 can check that "the other items stay active".
- `sources.yaml` in every folder is a byte copy of `testdata/valid/sources.yaml`, as T002 requires.
- All ids match the data-model rules (profile id `^[a-z0-9][a-z0-9-]{0,62}$`, card type id `^[a-z][a-z0-9-]{1,39}$`).
- The token in `profiles-secret/profiles/leaky.yaml:5` is clearly fake and matches the `anthropic_key` pattern in `internal/redact/fixed.go:14`, so the redaction test (FR-022, constitution II) has a real target.
- The five carder answer fixtures follow the existing `testdata/answers/` shape and pass the field limits of `internal/carder/validate.go` (title, summary, keyword and question counts). `run-mode.json` has one `run` card and one `decision` card, as T003 requires.
- No Go code changed, so the phase has no risk for the runtime.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/032-bundles-and-profiles/reviews/phase-1-workflow-kit-review.md
