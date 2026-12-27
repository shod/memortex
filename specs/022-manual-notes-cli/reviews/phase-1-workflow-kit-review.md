# Code Review: Phase 1

**Date**: 2026-11-14
**Feature**: specs/022-manual-notes-cli
**Scope**: git diff 022-manual-notes-cli...HEAD (task T001)
**Files reviewed**: 12
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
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

### [INFO] Fixture README does not describe the new `notes/` fixtures

- **Category**: Maintainability
- **File**: `internal/outcome/testdata/README.md:3`
- **Problem**: The README says the folder holds `POST /outcomes` request bodies and lists only `valid.json`, `strings.json`, `limits/` and `secrets.json`. The new `notes/` folder (note inputs, its own `limits/` set and `secrets.json` with placeholders) is not mentioned. A reader can confuse `notes/limits/*.json` with the outcome limits.
- **Recommendation**: Add a short section for `notes/`: what the files are (note/decision inputs for feature 022), that each `notes/limits/*.json` breaks exactly one rule of data-model.md, and that `notes/secrets.json` uses the same `{{SECRET:kind}}` placeholders that the T029 helper expands. This can go in a later task of the phase that touches this folder.

### [INFO] Secret fixture source differs from the task text

- **Category**: Spec compliance
- **File**: `specs/022-manual-notes-cli/tasks.md:32`
- **Problem**: T001 says to use "the secret test set of `internal/redact/testdata`". That folder holds only `clean_corpus.txt`. `internal/outcome/testdata/notes/secrets.json` instead uses the `{{SECRET:kind}}` placeholder set of `internal/outcome/testdata/secrets.json` (all 8 kinds of `secretKinds` in `internal/outcome/secrets_helper_test.go:28`). This choice is correct and safe (no literal secrets in git), but the task text is not exact.
- **Recommendation**: No code change needed. Optionally correct the task wording, and make sure the later note tests expand these placeholders with the existing helper (`placeholderRe`, `fakeSecret`).

## Positives

- Every limit fixture breaks exactly one rule of data-model.md: text length 0 and 2001, reason length 1001, reason on a `note`, type `idea`, 11 tags, a tag with a space, a 51-character tag, a project with `\`. All other fields stay valid (lengths checked).
- `decision.json` matches the T001 values exactly (type, text, reason, project, tag `module:search`).
- `note.json` omits `type` and has a two-line text, so it covers the default type and the "first line = title" rule.
- `secrets.json` covers all 8 secret kinds in `text` and `reason`, and puts only kinds without spaces (`github_token`, `aws_key`) in `tags`, so the tag rule "no spaces" stays valid after expansion.
- No literal secrets are committed; the secret-scanner convention of the package is kept.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/022-manual-notes-cli/reviews/phase-1-workflow-kit-review.md
