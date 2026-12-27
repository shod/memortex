# Code Review: Phase 1

**Date**: 2026-11-17
**Feature**: specs/028-card-quality-feedback
**Scope**: git diff 028-card-quality-feedback...HEAD (commits 88a0b84, 9c8d080, c9f1b58; tasks T001, T002)
**Files reviewed**: 6 (`.go-arch-lint.yml`, `_typos.toml`, `internal/quality/doc.go`, `internal/quality/testdata/README.md`, `internal/quality/testdata/cards_labeled.json`, `internal/quality/testdata/reasons_secrets.json`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Verification done

- `go-arch-lint check`: OK, no warnings. `typos`: exit code 0.
- `quality` component: `in: internal/quality/**`, `mayDependOn: [store, redact]` (research R1). `app` has `anyProjectDeps: true`, so `app` can use `quality` without a new rule (T001).
- `cards_labeled.json` (checked with a script): 128 cards (T002 asks >= 120), 3 projects (46/42/40), 53 RU and 75 EN cards, unique ids, 22 thin (>= 20), 16 duplicate pairs (>= 15), 2 pinned `person` cards labeled `normal`. All `dup_of` links are symmetric and stay in one project and namespace.
- Jaccard with the R2 tokenizer (title + summary, words of 3+ runes): labeled pairs 0.875 without a stop list, 0.857 with a sample EN/RU stop list. Both are above the default threshold 0.8. No unlabeled pair in one project and namespace reaches 0.5. Near-miss pairs 33-42 are 0.07-0.25. Pairs 43-48 are identical, but in a different namespace or project.
- `reasons_secrets.json`: the 12 entries cover all 11 rule names of `internal/redact` (`private_key`, `jwt`, `anthropic_key`, `openai_key`, `github_token`, `gitlab_token`, `aws_key`, `telegram_token`, `db_url`, `env_secret`, `high_entropy`). For each entry, the joined secret matches its rule pattern from `fixed.go`, `dburl.go` or `envsecret.go`. The `high_entropy` value has 40 bytes with entropy 4.70 (> 4.0, length >= 32).
- The `_typos.toml` exclusion is narrow: one path, with a reason (AGENTS.md exception rule).

## Findings

### [INFO] README claims a Jaccard floor that depends on the stop list

- **Category**: Correctness
- **File**: `internal/quality/testdata/README.md:11`
- **Problem**: The README says "Jaccard is at least 0.86". The raw word sets give 0.875. With a stop list (R2 says the tokenizer drops a short EN/RU stop list), a sample list gives 0.857, which is below 0.86. Possible mismatch after T0xx adds the real stop list. The pairs stay above the 0.8 threshold, so SC-001 is not at risk.
- **Recommendation**: Write "at least 0.85" or "above the 0.8 default threshold". Or check the exact value with the final tokenizer when the duplicate tests land.

### [INFO] Boundary cases of the thin rule are not documented

- **Category**: Test quality
- **File**: `internal/quality/testdata/README.md:10`
- **Problem**: Cards 73-75 are `normal` but have very short summaries (18-23 characters) with one atom. Cards 63-64 are `thin` because the summary repeats the title, but they have one atom. These are good boundary cases for the thin rule. The README does not name them, so a later reader can think that the labels are wrong.
- **Recommendation**: Add one line to the README: "Ids 73-75: short summary but with atoms, normal (boundary). Ids 63-67: summary equals title, thin even with atoms."

## Positives

- The arch-lint component comes before any code, as research R1 and AGENTS.md require.
- The fixtures exceed every minimum in T002 and are internally consistent (symmetric `dup_of`, correct namespaces).
- The secret fixture splits every secret into parts, so the secret scanner and `typos` stay quiet without a broad exclusion.
- The near-miss and cross-namespace pairs give negative cases for duplicate detection, not only positive cases.
- All new text is in English.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/028-card-quality-feedback/reviews/phase-1-workflow-kit-review.md
