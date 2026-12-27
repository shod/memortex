# Code Review: Phase 3

**Date**: 2026-11-08
**Feature**: specs/014-tui
**Scope**: git diff 014-tui...HEAD (tasks T015–T020, Phase 3 "User Story 1 - Search cards and read one card")
**Files reviewed**: 11 (7 Go files and 3 golden files in `internal/tui/`, plus `internal/tui/keys.go`)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` list)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 2 | 1 |
| Correctness | 0 | 1 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **3** | **4** |

## Must fix (CRITICAL)

1. The result list does not scroll, so hits after row 19 are not visible after `+` — `internal/tui/search.go:290`

## Findings

### [CRITICAL] The result list does not scroll: hits after row 19 are never visible

- **Category**: Spec compliance
- **File**: `internal/tui/search.go:290` (with `internal/tui/view.go:136`)
- **Problem**: `hitLines` returns one line for every hit, and the list has no scroll window. `bodyLines` keeps only the first `height-2` lines and drops the rest. At 80×24 the body has 22 lines; the query line, the filter line and a blank line use 3, so only 19 hits fit. After `+` the limit is 20 or 50 (FR-012), but hits 20–50 never appear. `down` still moves `search.selected` past row 19, so the `▸` marker leaves the screen, and `enter` opens a card that the user cannot see. FR-012 says the user MUST be able to ask for more results; the request runs, but the user cannot read the extra results at the minimum window size (FR-053). No test sends `+` and then checks the view; `TestSearchPlusRaisesLimit` checks only the `SearchParams`.
- **Recommendation**: Draw only a window of the hits that keeps `selected` visible (an offset that follows the selection, or a `viewport` like the card screen). Show a position hint such as `21–39 of 50`. Add a test: 50 hits at 80×24, press `down` 30 times, and assert that the selected title is in the view and that the view has exactly 24 lines.

### [WARNING] The bottom help line shows only the global keys, not the keys of the search screen

- **Category**: Spec compliance
- **File**: `internal/tui/keys.go:76` (with `internal/tui/view.go:117` and `internal/tui/testdata/search_list.golden:24`)
- **Problem**: `contracts/cli.md` §Screen layout shows a bottom line with the keys of the search screen: `enter search · tab focus · p project · t type · + more · ? help · q quit`. FR-050 says the user MUST be able to see the keys of the current screen on the screen. `shortHelp` returns the same five global keys on every screen, so all three golden files show `1 search · 2 recent · 3 status · ? help · q quit`. On the search screen, the keys `tab`, `p`, `t` and `+` are visible only after `?`. The card screen works around this with a hint line inside the body (`internal/tui/card.go:285`), so the two screens now use two different ways to show their keys. The full help (`internal/tui/keys.go:84`) also has no card keys (`esc`, `pgup`, `pgdn`, `home`, `end`), and `?` on the card screen therefore does not list them. Also, while the query field has focus, the line offers `q quit`, but `q` types a letter. T020 asked to check the golden files "by eye for the layout of `contracts/cli.md`"; the goldens now lock the different layout. FR-050 is met only in part (through `?`), so this is a WARNING, not a CRITICAL.
- **Recommendation**: Make the short help depend on the screen and the focus, for example `shortHelp(screen, inputFocused)`. Use the contract line on the search screen (it is 72 cells and fits in the 75 free cells at 80 columns). Use `↑↓ scroll · tab related · enter open · esc back · ? help · q quit` on the card screen, and remove the hint line from the card body. Add the card keys to the full help. Then rewrite the three golden files with `-update` and check them against the contract. If the global line is the wanted design, change `contracts/cli.md` §Screen layout first (spec, plan and contract must agree, AGENTS.md).

### [WARNING] Back to the previous card does not restore the related-card selection

- **Category**: Spec compliance
- **File**: `internal/tui/card.go:110` (with `internal/tui/card.go:82`)
- **Problem**: FR-015 says that "back" returns to the previous card or list "with the same selection". `openRelated` stores `selection: m.search.selected` in the history entry. That value is the list selection, and it never changes on the card screen, so it adds nothing. The related-card selection (`m.card.related`) is not stored, and `loadCard` resets it to 0. Example: on card A the user presses `tab` twice and `enter` (opens the third related card), then `esc`: card A comes back with the first related card selected, not the third. The scroll position is restored, but the selection is not. `TestCardEscGoesBackToPreviousCardThenToList` opens the first related card only, so it cannot detect this.
- **Recommendation**: Store `m.card.related` in `cardBack.selection` for card entries (or add a separate field) and restore it in `onCardMsg` after the card arrives. Extend the test: select the second related card, open it, go back, and assert `m.card.related == 1` and the `▸` marker on that line.

### [WARNING] The filter picker does not scroll: options after about 17 projects are hidden

- **Category**: Correctness
- **File**: `internal/tui/search.go:271`
- **Problem**: `pickerLines` draws every option. Above the options the body has the query line, the filter line, a blank line and the picker title, so at 80×24 only 18 options are visible ("all projects" plus 17 projects). Research R8 fills the project list from the first 100 cards and from every later answer, so more than 17 projects is a normal case. The cursor moves into the hidden part, and the user picks a project without seeing it. The type picker (9 options) is not affected.
- **Recommendation**: Use the same scroll window as the result list (see the CRITICAL finding), so that the cursor line is always visible. Add a test with 30 projects that moves the cursor to the last one and checks the view.

### [INFO] Every `bad_request` answer is shown as "No cards found."

- **Category**: Correctness
- **File**: `internal/tui/search.go:114`
- **Problem**: Possible problem: `onSearchMsg` maps any `bad_request` to an empty result. The local API answers a query of only special characters with `200` and no hits (`internal/search/match.go:17`, and the TUI test fakes the same answer), so this branch does not serve the FR-013 case. `handleSearch` returns `bad_request` for real request errors (for example a bad `type` or `limit`), and the TUI then hides a defect as "No cards found.".
- **Recommendation**: Remove the branch, or limit it to the field problem that the API really returns for such a query, and show other `bad_request` answers as an API error.

### [INFO] A card answer that arrives after `esc` still changes the state

- **Category**: Correctness
- **File**: `internal/tui/card.go:121`
- **Problem**: Possible problem: when the history is empty, `cardBackKey` goes to the list but does not cancel `m.card.cancel` and does not clear `m.card.wantID`. If the user presses `esc` while a card loads, the late answer still passes the `wantID` check. A `not_found` answer then shows "Card not found." on the list long after the user left the card, and a connection error changes the phase.
- **Recommendation**: In `cardBackKey`, cancel the pending request and set `wantID` to a value that drops the late answer.

### [INFO] Back to a previous card calls the API again

- **Category**: Correctness
- **File**: `internal/tui/card.go:132`
- **Problem**: Possible problem: `cardBackKey` reloads the previous card with `Backend.Card`. If the daemon stops between the two steps, "back" shows a connection error instead of the card that the user already read, and each back step costs one HTTP call.
- **Recommendation**: Optional: keep the sanitized `FullCard` in the history entry and show it at once; reload only on `r`.

### [INFO] The search shows static text, not a spinner

- **Category**: Spec compliance
- **File**: `internal/tui/search.go:240`
- **Problem**: `data-model.md` §SearchState says that `loading` "shows a spinner", and T015 asks for "a `searching` spinner". The view shows the fixed text `Searching…`. The user sees that a search runs, so the effect is small.
- **Recommendation**: Optional: use `bubbles/spinner` (already named in research R1), or change the data model text to "shows `Searching…`".

## Positives

- Stale answers follow research R7 exactly: each search takes a new `seq`, the previous context is canceled, and an old answer is dropped without any state change; the tests cover the "first answer arrives last" case and a kept spinner.
- Every text field of a hit and of a full card goes through `sanitize` before it is stored (`cleanCard`, `cleanShort`), and a test checks that an ESC sequence in a title never reaches the view (FR-054, R10).
- The card view uses `viewport` with Lip Gloss width wrapping; a test checks long Cyrillic lines and a 300-character word against the window width, and the golden card file shows all FR-014 fields, including the source path and external id.
- Filters, limits and pickers match R8 and FR-010/FR-012: the type list is the fixed schema list, the project list is sorted and grows from hits, and `+` stops at the API maximum of 50.
- The tests are behavior tests with a fake backend, and the golden files run at 80×24 in no-color mode with an `-update` flag, as T017 asks.

REVIEW_RESULT: critical=1 warning=3 info=4 report=specs/014-tui/reviews/phase-3-workflow-kit-review.md

## Resolution

- The Critical finding and the three Warning findings are fixed in commit `9cbb00b` (`fix(phase-3): scroll long lists, keep card selection and show screen keys`).
- New tests in `internal/tui/review_phase3_test.go` cover the fixes. The golden files were made again and checked at 80 columns.
- The Info findings stay open for later phases.
