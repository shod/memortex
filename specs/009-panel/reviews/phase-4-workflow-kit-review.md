# Code Review: Phase 4

**Date**: 2026-11-09
**Feature**: specs/009-panel
**Scope**: git diff 009-panel...HEAD (T024–T027, 4 commits)
**Files reviewed**: 14
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 1 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **2** | **5** |

Checks run by the reviewer (read-only):

- `go test ./internal/panel/ -count=1`: pass.
- htmx 2.0.11 defaults read from the vendored `internal/panel/web/static/htmx.min.js`:
  `historyRestoreAsHxRequest:true`, `refreshOnHistoryMiss:false`.

## Must fix (CRITICAL)

1. Browser Back to a search page replaces the whole page with the result list only — `internal/panel/page_search.go:179`

## Findings

### [CRITICAL] History restore of a search page gets only the result list partial

- **Category**: Correctness
- **File**: `internal/panel/page_search.go:179`
- **Problem**: The handler returns the `search-results` partial when `HX-Request: true` and
  `HX-Boosted` is not `true`. The layout sets `historyCacheSize: 0`, so every Back/Forward in htmx
  is a history cache miss. htmx 2.0.11 then sends `GET <url>` with `HX-Request: true`,
  `HX-History-Restore-Request: true` and no `HX-Boosted` (`historyRestoreAsHxRequest` defaults to
  true), and swaps the answer into `<body>`. Result: the user searches (boosted form, URL pushed),
  opens a card, presses Back, and the body becomes only `<section id="search-results">`. The nav,
  the banner and the search form are gone. The same happens after "More results"
  (`hx-push-url="true"`). This breaks the main flow of US2 (search, open, back) and SC-005.
- **Recommendation**: Return the partial only when `HX-Request == "true"`, `HX-Boosted != "true"`
  and `HX-History-Restore-Request != "true"`. Another option: set
  `"historyRestoreAsHxRequest": false` in the `htmx-config` meta of `layout.html`. Phase 5
  (`/feed` with `cursor` + `HX-Request`) needs the same rule, so a shared helper
  (for example `isPartialRequest(r)`) fits. Add a test with the restore headers that expects the
  full layout.

### [WARNING] Query length is counted in bytes, not in characters

- **Category**: Correctness
- **File**: `internal/panel/page_search.go:135`, `internal/panel/page_search.go:170`
- **Problem**: `len(in.Query)` counts UTF-8 bytes. The spec and `data-model.md` §Search say
  "≤ 1 000 chars", and the daemon checks characters (`internal/api/params.go:151`,
  `utf8.RuneCountInString`). A Cyrillic query (2 bytes per letter) of 501–1 000 characters gets
  "Query too long" and no search, although the API and the input `maxlength="1000"` accept it.
  Russian queries are a main use case (spec US2 scenario 1, "why SQLite").
- **Recommendation**: Use `utf8.RuneCountInString(in.Query) > searchMaxQuery` in both places
  (better: one helper used by `searchInput`, the handler and `searchView`).

### [WARNING] Tests miss the cases behind the two findings above

- **Category**: Test quality
- **File**: `internal/panel/page_search_test.go:179`, `internal/panel/page_search_test.go:274`
- **Problem**: `TestSearchQueryTooLong` uses only ASCII (`strings.Repeat("a", …)`), so the byte/character
  mix-up passes. `TestSearchHXReturnsOnlyList` checks only `HX-Request: true`; no test checks that
  `HX-Boosted: true` or `HX-History-Restore-Request: true` gets the full page.
- **Recommendation**: Add a 1 000-character Cyrillic query that must call `Search` once. Add
  table cases for the htmx headers: boosted and history restore → full layout with the form; plain
  `HX-Request` → partial.

### [INFO] Same URL returns two bodies without `Vary: HX-Request`

- **Category**: Correctness
- **File**: `internal/panel/page_search.go:179`
- **Problem**: Possible: `/search?...` answers a full page or a partial, depending on request
  headers, with no `Vary` header. A browser cache can serve the partial for a normal navigation to
  the same URL. htmx docs recommend `Vary: HX-Request` for this pattern.
- **Recommendation**: Set `w.Header().Add("Vary", "HX-Request")` (and the restore/boosted headers
  if they take part in the choice) before rendering, or send `Cache-Control: no-store`.

### [INFO] A query of only spaces runs a search

- **Category**: Correctness
- **File**: `internal/panel/page_search.go:135`
- **Problem**: Possible: `q="   "` is not empty, so the panel calls `Search` with only spaces. The
  daemon checks only `text == ""`, so the answer depends on how FTS treats blank text (an error
  shows the "refused" banner).
- **Recommendation**: Trim the query for the "should we search" check (keep the raw text in the
  form), and treat a blank query like an empty one.

### [INFO] Source reference has no position field

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/card.html:20`
- **Problem**: Possible gap: FR-033 asks for "source, file path and position". The template shows
  `Name`, `RecordKind`, `RecordTitle` and `PathOrURL`. `apiproto.CardSource` has no position field;
  `ExternalID` (the only other locator) is not shown.
- **Recommendation**: Confirm which field is the "position" (for example `ExternalID` or the record
  title). Show it, or note in `plan.md`/`research.md` that the API has no position.

### [INFO] Search page has no escaping test for API text (FR-080)

- **Category**: Test quality
- **File**: `internal/panel/page_search_test.go:288`
- **Problem**: FR-080 is tested on the card page only (`TestCardTextIsEscaped`). Hit titles,
  summaries, project names and the echoed query in `value="…"` are safe because of `html/template`,
  but no test pins this.
- **Recommendation**: Add one search test with `<img src=x onerror=alert(1)>` in a hit title and in
  `q`, and expect the escaped text.

### [INFO] Duplicate 404 code and a double heading on the 404 page

- **Category**: Maintainability
- **File**: `internal/panel/page_card.go:56`, `internal/panel/page_card.go:63`,
  `internal/panel/web/templates/card.html:1`
- **Problem**: The 404 `renderStatus` call is written twice with the same arguments. The page shows
  "Card not found" two times: the layout `<h1>` (from `Title`) and the template `<h2>`.
- **Recommendation**: Move the 404 render into one small function (for example `cardNotFound(w)`)
  and drop the `<h2>` in the `NotFound` branch.

## Positives

- All API text goes through `html/template`; `TestNoRawTemplateHTML` and the card escaping test
  keep FR-080 safe. `MoreURL` is built with `url.QueryEscape` and always starts with `/search`.
- Input validation matches `data-model.md` §Search: unknown `type` and bad dates are dropped with a
  message, `limit` is limited to {8, 20, 50}, an over-long query makes no `Search` call.
- The 404 handling is clean: a bad id (`abc`, `12x`, `-`, ≤ 0) makes no API call; a daemon
  `not_found` gives status 404 with a link to `/search`; other errors keep the cached card with
  the banner (FR-072) and do not turn into a false 404.
- `render`/`renderStatus` split keeps the "build first, then write" rule, so an error never leaves
  a half page.
- The form always shows the user input, while results come from the cached view, so a stale
  page does not lose the query.
- Tests follow the test-first flow (T024/T025 red stubs, then T026/T027 green) with goldens.

REVIEW_RESULT: critical=1 warning=2 info=5 report=specs/009-panel/reviews/phase-4-workflow-kit-review.md
