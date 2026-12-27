# Code Review: Phase 5

**Date**: 2026-11-13
**Feature**: specs/019-complete-project-list
**Scope**: git diff 019-complete-project-list...HEAD (tasks T015–T019, User Story 3)
**Files reviewed**: 13
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Accepted design points, not reported: `searchView` adds the hit-card projects only when the `Projects` read failed (on success the list is already complete); the T018 test `TestStreamCardCreatedAddsProjectOnSearchScreen` was corrected in the T019 commit to use `focusList` (a key-sequence setup bug).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Possible duplicate picker entry: the event project is sanitized, the list project is raw

- **Category**: Correctness
- **File**: `internal/tui/events.go:276`; `internal/tui/model.go:345-352`
- **Problem**: Possible. `onEvent` runs `sanitizeEvent` first, so `addEventProject` adds the sanitized project name to `m.projects`. The `projectsMsg` branch stores the raw names from the daemon, and the picker sanitizes only at render time (`search.go:366`). For a project name with control characters, the list then holds two values (raw and sanitized) that render the same. A choice of the sanitized entry filters by a name that the store does not have. T019 makes this reach every screen; before it, only the feed (and the search hits, `search.go:154`) did the same. Real project slugs with control characters are very unlikely, so the impact is small. The display stays safe: every picker option goes through `sanitize`.
- **Recommendation**: Optional. Keep one form in `m.projects` (for example, skip an event project when `sanitize(p)` of a list entry equals it), or accept and note it as an edge case.

### [INFO] `lastProjects`: an older successful read can overwrite a newer one

- **Category**: Correctness
- **File**: `internal/panel/views.go:135-139`
- **Problem**: Possible. The mutex makes `lastProjects` free of data races, and all reads return copies, so there is no aliasing. But the `Projects` call runs outside the lock. With two concurrent requests, a slow older answer can store its list after a newer answer. The fallback list can then miss a project for one error window. The next successful read fixes it, and the view also adds the projects of the loaded cards and the selected project, so FR-008 still holds.
- **Recommendation**: No change needed now. If it matters later, store a sequence number with the list and keep only the newest answer.

### [INFO] `live.js` option logic has only a static source check

- **Category**: Test quality
- **File**: `internal/panel/livejs_test.go:15-30`; `internal/panel/web/static/live.js:35-59`
- **Problem**: The test checks that the source has `textContent`, `createElement('option')` and no `innerHTML`, as T017 asks. It does not run the logic: the duplicate check, the sorted insert after "all projects", and the skip of a non-string or empty project are not tested. Note also that JavaScript `<` compares UTF-16 code units and Go `sort.Strings` compares bytes, so the order can differ for rare non-BMP names until the next page load.
- **Recommendation**: Optional. Add a browser smoke check of the filter after a `card.created` event in the Phase 6 manual validation (quickstart).

## Positives

- `projectList` stores a copy under `projMu` and returns a new copy on both paths, so callers never share the stored slice; `v.be == nil` is handled.
- `feedView` and `searchView` no longer fail on a `Projects` error, so the page renders its cards without a failed view or a stale banner from the list read (FR-008). The selected project is always passed to `projectsFrom` (FR-006).
- `live.js` is XSS-safe: the option is built with `createElement`, `option.value` and `option.textContent` only; there is no `innerHTML`; a non-string or empty `project` is skipped; an existing option is not added twice; the current selection does not change.
- `addEventProject` runs on every screen after `sanitizeEvent`, and bad event data adds nothing; `onFeedCardCreated` no longer adds the project twice.
- The `dropped` branch: `tea.Batch(reload, projectsCmd(m.backend))` is safe when `reload` is nil, because `tea.Batch` drops nil commands; the result is batched again with `m.wait`. A failed `projectsCmd` goes through the existing `projectsMsg` error branch, which keeps the list.
- `newPicker` adds the selected project of the current screen on a copy, so `m.projects` is not changed, and sorts the result (FR-006).
- The tests cover each task scenario: selected project missing from the list (panel and TUI, feed and search), `Projects` failure after and without an earlier success, the `dropped` event, a store with no project, and a picker name with control characters.
- `go test ./internal/panel/ ./internal/tui/` passes.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/019-complete-project-list/reviews/phase-5-workflow-kit-review.md
