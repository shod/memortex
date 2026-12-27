# Code Review: Phase 5

**Date**: 2026-11-08
**Feature**: specs/014-tui
**Scope**: git diff 014-tui...HEAD (tasks T025–T028, Phase 5 "User Story 3 - See what is new: the recent feed")
**Files reviewed**: 13 (`internal/tui/feed.go`, `feed_group_test.go`, `feed_test.go`, `feed_window_test.go`, `view_feed_test.go`, `testdata/feed.golden`, `card.go`, `conn.go`, `events.go`, `keys.go`, `model.go`, `search.go`, `view.go`)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` list)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 2 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A "dropped" event does not reload the open feed

- **Category**: Spec compliance
- **File**: `internal/tui/events.go:242`
- **Problem**: The spec edge case says: "The event stream sends a dropped marker: the TUI reads the status and the open feed again". FR-040 says the TUI MUST refresh the open screen after a "dropped" marker, and research R6 says a `dropped` event "marks the status and the open feed as dirty and reloads them". The `EventDropped` case is still empty, with the comment `The feed screen reloads here (later task)`. No later task in `tasks.md` covers it (Phase 6 is the status screen, Phase 7 is polish). When the hub drops events because the buffer is full, lost `card.created` events never reach the feed, and the feed stays incomplete until the user presses `2` again.
- **Recommendation**: In the `EventDropped` case, return `m.reloadFeed()` when the feed was loaded (`m.feed.seq > 0`); at least when `m.screen == screenFeed`, or mark the feed dirty and reload it on the next `openFeed`. Batch the command with `m.wait(m.stream)`. Add a test: open the feed, send a `dropped` event, check one new `Cards` call with `Limit` 50, no cursor and the same project.

### [WARNING] A live card that arrives while a feed card is open breaks the selection after esc

- **Category**: Correctness
- **File**: `internal/tui/feed.go:219` (with `internal/tui/card.go:157`)
- **Problem**: `openFeedCard` stores the feed selection as an index in `m.card.history`. `onFeedCardCreated` runs on every screen while the feed is loaded, so it also runs while the card screen is open. It shifts `m.feed.selected` by one, but not the stored `cardBack.selection`. On `esc`, `cardBackKey` writes the old index back, so the selection lands on the card above the one that the user opened (one card off for each event). Task T026 and US3 ask that `esc` returns to the feed "with the same selection". The current test `TestFeedEnterOpensCardAndEscReturns` does not send an event while the card is open.
- **Recommendation**: Keep the selected card id, not only the index: store `cardID` in the feed `cardBack` entry and, on back, find the index of that id in `m.feed.cards` (fall back to the stored index when the id is gone). Or shift the stored selection in `onFeedCardCreated` when the top history entry is the feed. Add a test: open a feed card, send `card.created`, press `esc`, check that the selected id is the opened id.

### [WARNING] A deleted card opened from the feed goes to the search screen

- **Category**: Correctness
- **File**: `internal/tui/card.go:190`
- **Problem**: On a `not_found` answer, `onCardMsg` clears the history and sets `m.screen = screenSearch`. Before Phase 5 only search could open a card, so this was correct. Now the feed opens cards too. The spec edge case says the TUI "shows card not found and stays on the list". For a card from the feed, the user lands on the search screen, loses the feed context, and the feed body has no "card not found" text.
- **Recommendation**: Return to the screen of the first history entry (`m.card.history[0].screen`, with its selection) before the history is cleared, and show the "card not found" text on the feed body too. Add a test: the fake `Card` returns `not_found` for a feed card; check `screen == screenFeed`, the same selection, and the message in the view.

### [INFO] A live card gets the event time, a loaded card gets occurred_at

- **Category**: Spec compliance
- **File**: `internal/tui/feed.go:212`
- **Problem**: `onFeedCardCreated` sets `Date` from the event `time` (the moment the carder created the card). Cards from `/cards` carry `date` = `occurred_at` (`internal/apiproto/types.go:111`), the time of the work. The same card can therefore show under "today" at 11:30 when it arrives live and move to "yesterday" at 22:10 after a reload. Research R6 asks for this field, so the code follows the design; possible confusion only. If the event has no `time`, `Date` is the zero time and the card is drawn under a `0001-01-01` heading at the bottom while its index is 0, so the selection and the hint `card 1 of N` do not match the display.
- **Recommendation**: Note in `research.md` §R6 that a live card shows the creation time until the next reload, or add `date` (`occurred_at`) to the `card.created` data in a later API change. Fall back to `m.now()` when `d.Time` is zero.

### [INFO] A feed reload resets the selection to the first card

- **Category**: Correctness
- **File**: `internal/tui/feed.go:166`
- **Problem**: Every first-page answer (reconnect reload, `2` on the feed) sets `selected` and `offset` to 0. After a reconnect the user loses the position, while `reloadCard` keeps the scroll. This is the same behavior as the Phase 4 Info item for `reloadSearch`.
- **Recommendation**: In a reload, keep the selection on the card with the same id when it is still in the new page; otherwise clamp the old index.

### [INFO] The feed regroups all loaded cards several times per key and per event

- **Category**: Performance
- **File**: `internal/tui/feed.go:311`
- **Problem**: `feedEntries` copies, sorts and groups all of `m.feed.cards` and builds an id index. It runs in `feedScroll` (each key, each page, each `card.created`) and again in `feedLines` (each `View`, and the redraw tick also renders). `feed.cards` has no upper limit: each page adds 50 cards and each live event adds one. With a few thousand cards this is still fast, so the impact is small.
- **Recommendation**: Cache the entries in `feedState` and rebuild them only when `cards` change (page, event, reload), or cap the number of kept cards. No change is needed for the current page sizes.

### [INFO] Field names in the code differ from data-model.md

- **Category**: Maintainability
- **File**: `internal/tui/feed.go:79` (and `internal/tui/feed.go:101`)
- **Problem**: `data-model.md` §FeedState names the field `cursor` and §Messages names the flag of `feedMsg` `append`. The code uses `nextCursor` and `more`. The code also adds `offset` and `cancel`, which the document does not list. The meaning is the same, but the design document and the code now use different terms.
- **Recommendation**: Update `data-model.md` to the names in the code (`nextCursor`, `more`, `offset`, `cancel`). No code change is needed.

## Positives

- `groupByDay` sorts a copy, groups by the local calendar day in the given location and has table tests for the `23:30Z` → next local day case (FR-020, R9).
- Feed loads use one helper, `startFeedLoad`, with `seq`, a cancel of the previous request and a timeout, so the duplicated request code of the Phase 4 Info item does not repeat here (R7).
- The picker code is shared: `newPicker`, `pickerKey` and `pickerLinesFor` serve both screens, and `onPickerKey` of the search screen keeps its behavior.
- The `seen` set stops duplicates from both live events and later pages, and a live insert keeps the selection on the same card on the feed screen (FR-022).
- `feed_window_test.go` checks that the selected card stays visible and that every line fits 80 columns for 40 steps, and the stale reload keeps the project filter (FR-008, FR-021).
- All card text goes through `cleanShort` or the sanitized event before it reaches the view.

REVIEW_RESULT: critical=0 warning=3 info=4 report=specs/014-tui/reviews/phase-5-workflow-kit-review.md

## Resolution

- The three Warning findings are fixed in commit `ac57966` (`fix(phase-5): reload feed on dropped events and keep feed selection on back`).
- New tests in `internal/tui/review_phase5_test.go` cover the fixes. A live card with no event time now uses the current time.
- The other Info findings stay open for later phases.
