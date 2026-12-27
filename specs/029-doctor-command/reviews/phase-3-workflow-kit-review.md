# Code Review: Phase 3

**Date**: 2026-11-23
**Feature**: specs/029-doctor-command
**Scope**: git diff 029-doctor-command...HEAD (Phase 3, User Story 1: T011–T019)
**Files reviewed**: 22
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 3 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The collector check uses the last sync time, not the last collected session

- **Category**: Spec compliance
- **File**: `internal/app/doctor_deps.go:214`
- **Problem**: `doctorLastSession` takes `LastSync.FinishedAt` of any enabled source whose last sync has status `ok` or `partial`. It ignores `ItemsNew` and `SegmentsNew`. The daemon syncs on a timer, so a sync that found no new session still finishes "ok" every interval. The `collector` check then reports OK ("last session N minutes ago") even when no session was collected for weeks. This breaks FR-010 and the edge case "no sessions in the last 7 days gives WARN". Research R7 says: "WARN when no enabled source has a successful sync **with a processed session** in the last 7 days. If `SyncInfo` lacks a field for this, read the newest segment time from a read-only database query." `SyncInfo` holds only the latest sync, so it cannot tell when a session was last processed. The unit tests do not catch this, because they fake `LastSession` directly.
- **Recommendation**: Follow the fallback of research R7. Read the newest segment (or item) time with a read-only store open, the same way `doctorSchema` opens the store. Add a test with a database whose newest segment is older than 7 days and a fresh "ok" sync with zero new items. The expected result is WARN.

### [INFO] The `--llm` path returns a fixed error until Phase 5

- **Category**: Spec compliance
- **File**: `internal/app/doctor_deps.go:73`
- **Problem**: `Deps.LLM` always returns "the LLM provider check is not supported yet". So `memortex doctor --llm` always prints FAIL and exits 1. This is expected before T026 (Phase 5). It must not ship in this state.
- **Recommendation**: No change in Phase 3. Confirm that T026 replaces this function.

### [INFO] Phase 3 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/029-doctor-command/tasks.md:68`
- **Problem**: T011–T019 still have `[ ]`, but the commits implement them (T016–T019 commits are on the branch, and T019 notes are in `quickstart.md`). Phases 1 and 2 are marked `[x]`.
- **Recommendation**: Mark T011–T019 as `[x]` when the phase closes, if phase-runner does not do it.

### [INFO] An unrelated PRD change is in the phase diff

- **Category**: Spec compliance
- **File**: `docs/prd.md:180`
- **Problem**: The diff adds the `/speckit-specify` input for feature 013 (Codex collector). It is not part of feature 029 Phase 3 (commit a5ea245). It is harmless, but it mixes scopes in the phase merge.
- **Recommendation**: Keep it if the team accepts it. Otherwise move such changes to their own branch in the future.

### [INFO] Possible split of a multi-byte character when a message is cut

- **Category**: Correctness
- **File**: `internal/doctor/checks.go:423`
- **Problem**: `safe` cuts the text at byte 200 (`s[:maxMessageLen]`). For a non-ASCII text (for example a Cyrillic path or error), the cut can split a UTF-8 rune. The output then has an invalid byte sequence in text mode and a replacement character in JSON.
- **Recommendation**: Cut on a rune boundary, for example with `utf8.ValidString` and a loop back to the start of the rune, or by converting to `[]rune` for long texts.

### [INFO] Possible: agent detection runs outside the per-check recover and time limit

- **Category**: Correctness
- **File**: `internal/doctor/checks.go:76`
- **Problem**: `Checks` calls `d.Agents(ctx)` before `Run`, so a panic or a hang in agent detection is not covered by the per-check `recover` and time limit (FR-014, FR-015). The current reader only parses local JSON files and handles bad JSON, so the risk is low.
- **Recommendation**: Optional. Wrap the call in a small `recover` and a context with `DefaultLimit`, and treat a failure as "no agent detected" with a FAIL line.

## Positives

- The check engine stays free of `apiclient`, `store` and the MCP SDK. All outside calls go through `Deps`, as data-model.md requires.
- Dependent checks work as specified: when `daemon` fails, `write_probe` and `collector` return FAIL with the "start the daemon" hint and do not call the API. The handshake is SKIP when the entry check is not OK.
- Every outside text goes through `redact` in `safe`. The probe route sends only fixed safe texts and never the raw SQLite error.
- `WriteProbe` always rolls back and touches no card, event or FTS table. A test checks that the row counts stay the same.
- The hook runs in a fresh temporary folder with a time limit, a capped output buffer and `WaitDelay`, so a stuck grandchild cannot block the doctor.
- The MCP handshake always stops the child process and does not read its stderr.
- Tests cover each rule of the data-model table, the exit codes, the 401 case, and three end-to-end scenarios with a built binary and a fake home.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/029-doctor-command/reviews/phase-3-workflow-kit-review.md
