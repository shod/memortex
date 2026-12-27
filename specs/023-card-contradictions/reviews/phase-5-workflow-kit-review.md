# Code Review: Phase 5

**Date**: 2026-11-15
**Feature**: specs/023-card-contradictions
**Scope**: git diff 023-card-contradictions...HEAD (T025-T027, User Story 3, FR-011)
**Files reviewed**: 13
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] No event after a rejected link

- **Category**: Correctness
- **File**: `internal/app/outcomeapi.go:196`
- **Problem**: Possible stale views. `linkRejecter.RejectLink` changes `card_links` but publishes no hub event, unlike `noteRecorder`/`outcomeRecorder`. A UI that listens on `GET /events` keeps the old "Superseded by" mark until its next full reload. The spec does not require an event, so this is not a contract break.
- **Recommendation**: If the UI caches card marks, pass the hub to `newLinkRejecter` and publish a cards-changed event after a 200.

### [INFO] Card without a uid in markRejected (pre-existing store code)

- **Category**: Correctness
- **File**: `internal/store/contradiction.go:578`
- **Problem**: Possible edge case. `markRejected` uses `COALESCE(uid, '')`. For two uid-less cards it writes or updates a pair row `('', '')` that all uid-less pairs share. Auto links are only created from uid pairs (`recordPair` via `cardIDByUID`), so this path is practically unreachable.
- **Recommendation**: Return an error (or skip the pair row) when a uid is empty, instead of storing `''`.

### [INFO] Misleading message for a late `--json=true`

- **Category**: Correctness
- **File**: `internal/app/reject_cli.go:133`
- **Problem**: `reject-link 1 2 --json` gets the clear "put flags before the ids" message, but `reject-link 1 2 --json=true` gets "the ids must be positive numbers", because the flag-name check does not strip `=value`. Exit code 2 is still correct.
- **Recommendation**: Cut the word at the first `=` before `env.Flags.Lookup(name)`.

### [INFO] Phase 5 tasks not ticked

- **Category**: Spec compliance
- **File**: `specs/023-card-contradictions/tasks.md:109`
- **Problem**: T025-T027 are still `- [ ]`, while the code and tests are committed.
- **Recommendation**: Tick T025-T027 when the phase merges (phase-runner step).

## Verified (no finding)

- `POST /links/reject` (`internal/api/handlers_agent.go:106`): 200 with `{removed, card_a, card_b}`, 404 when the store returns 0 or `store.ErrNotFound`, 400 with field `card_a`/`card_b` for missing, non-positive or equal ids, 413/400 through `decodeBody`, 503 when `Deps.Links` is nil. Matches contracts/http-api.md.
- No error text leaks: the 404 message is built from the request ids only; other errors go to `logInternal`, which logs only the error type, and the answer is a generic `internal`.
- The route sits behind the same token/Origin middleware as all routes (`internal/api/server.go:104`, `:143`). It does not check the user pause, as documented.
- `store.RejectContradiction` runs in one transaction: delete auto `supersedes`/`conflicts` links in both directions, then `markRejected`; 0 removed means no write (404 changes nothing). A missing card rolls back the delete.
- A scan that races with a reject cannot bring the link back: `recordPair` checks for a `rejected` row in both directions and the upsert has `WHERE verdict != 'rejected'` (`internal/store/contradiction.go:278-306`); `reapplyCandidates` also skips rejected pairs.
- Single-writer rule: the CLI has no store access (`needsConfig` only), it calls the daemon through `apiclient.RejectLink`; the daemon adapter uses the read-write store `ctl.outcomes` (`internal/app/api.go:203-206`), while the API read store stays read-only.
- CLI exit codes and texts match contracts/cli.md: 2 for bad arguments (count, non-numeric, non-positive, equal, late flag), 1 for no link / no daemon / API error, errors on stderr, the "Removed N link(s) ... The pair will not be linked again." line, and `--json` prints the API answer.
- Tests: handler cases (200, 404, missing card, five bad-id cases, bad body, 503, 500), client, adapter, CLI outputs, and the end-to-end test from T027 (auto link, reject-link, re-scan, link stays gone, second reject gives exit 1).

## Positives

- Clear separation: handler validation, a thin adapter, and the CLI mapping through the shared `mapDaemonError`.
- The CLI refuses flags after the ids instead of silently dropping them.
- The end-to-end test proves the FR-011 "never again" rule through the real daemon.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/023-card-contradictions/reviews/phase-5-workflow-kit-review.md
