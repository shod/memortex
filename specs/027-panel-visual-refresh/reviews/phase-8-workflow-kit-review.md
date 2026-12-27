# Code Review: Phase 8

**Date**: 2026-11-17
**Feature**: specs/027-panel-visual-refresh
**Scope**: git diff 027-panel-visual-refresh...HEAD (T050, T051, T052; T053 and T055 have no file changes; T054 is a manual check, not done)
**Files reviewed**: 3 (`internal/panel/markup_test.go`, `specs/009-panel/contracts/routes.md`, `docs/design/panel-visual.md`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

`go test ./internal/panel -run TestMarkup -count=1 -p 1` passes.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 3 | 4 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The three states are rendered, but the test does not prove it

- **Category**: Test quality
- **File**: `internal/panel/markup_test.go:149`
- **Problem**: The states really differ today. `OnStatus` is a value field, so `fb.OnStatus.V.Paused = true` reaches `summary.html:32` (the "Syncing is paused." notice), `sources.html:5` (the `sync-bar`) and `side.go:33`. `markupDown` uses `errors.New("connection refused")`, and `isDown` (`views.go:177`) maps it to `bannerDaemonDown`, so every page shows the daemon-down banner with status 200. But the test only checks the forbidden markup. It never checks that the paused notice or the down banner is in the body. If a later change to the shared fixtures (`sourcesBackend`, `searchBackend`) or to `markupBackend` makes the states equal, the test stays green and the paused and down markup is no longer checked (R10 asks for the three fixtures).
- **Recommendation**: Add one marker check per state, for example: paused → `/` contains `Syncing is paused.` and `/sources` contains `sync-bar`; down → `/` and `/parts/status-banner` contain the `bannerTexts[bannerDaemonDown]` text; running → neither marker.

### [WARNING] Some HTML responses are not covered

- **Category**: Test quality
- **File**: `internal/panel/markup_test.go:125`
- **Problem**: The 8 GET paths match the GET page routes in `handler.go:91-95`, `page_sources.go:209`, `page_queue.go:184` and `page_settings.go:530`. The 9 parts match `partsHandler` (`page_summary.go:187-199`). But these HTML responses use other template branches or blocks and are not rendered:
  - the "Card not found" 404 page for a bad id and for an unknown id (`page_card.go:56`, `page_card.go:63`, the `NotFound` branch of `card.html:2`);
  - the settings 422 page with field errors (`page_settings.go:420`, after `POST /settings` with a bad value);
  - the `HX-Request` partial of `/search` (`page_search.go:229`, block `search-results`) and of `/feed` (`page_feed.go:113`, block `feed-page`);
  - the `HX-Request` answer of `POST /sync`, `/pause`, `/resume` (`page_sources.go:158`, `sources-list` with a message: paused, down, refused);
  - the Queue page with the carder paused for the budget (`queue.html:34`), see the INFO below.
  The login error page and the guard 401 page are static strings (`auth.go:200`); see the INFO below.
- **Recommendation**: Add cases: `GET /cards/abc` and an unknown id (fake `OnCard.Err` = `APIError{Code: CodeNotFound}`), expect 404 and check the body; `POST /settings` with a bad value, expect 422; `GET /search?q=sqlite` and `GET /feed` with `HX-Request: true`; `POST /sync` with `HX-Request: true` in the paused and down states.

### [WARNING] The checker misses some URL attributes and unquoted values

- **Category**: Test quality
- **File**: `internal/panel/markup_test.go:32`
- **Problem**: `markupRefRe` checks only `src` and `href` with a quoted value. What works: single quotes, upper case (`(?i)`), `STYLE=`, `<link href>` and `<a href>` (the `\shref` match). What it misses:
  - unquoted values: `<img src=//cdn.example/x.png>` and `<link href=//cdn.example/a.css>` pass (`http(s)://` is still caught by `markupURLRe`, but `//host` is not);
  - `srcset=` (the regex needs `=` right after `src`), `action=`, `formaction=`, `poster=`, `xlink:href=` (no whitespace before `href`), and the htmx attributes `hx-get`/`hx-post`.
  `action` and `formaction` matter most: the CSP (`guard.go:12`) has no `form-action`, so `default-src 'self'` does not stop a form that posts to `//other.host`.
- **Recommendation**: Match `(?:^|[\s"'])(?:src|srcset|href|xlink:href|action|formaction|poster|hx-get|hx-post)\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)` and check every URL in a `srcset` list. Add self-test cases for an unquoted `src=//x`, `srcset`, `action="//x"` and `formaction`.

### [INFO] The Queue carder "paused for budget" state is not exercised

- **Category**: Test quality
- **File**: `internal/panel/markup_test.go:104`
- **Problem**: `markupBackend` takes `OnQueue` and `OnCosts` from `queueBackend()`, but the status comes from `sourcesBackend()`. So the "paused" state only pauses syncing; the carder never has `CarderPausedBudget`, and the `Carder paused until` notice (`queue.html:34`, `page_queue.go:98`) is never rendered.
- **Recommendation**: In the paused state also set `fb.OnStatus.V.Carder = apiproto.CarderStatus{State: apiproto.CarderPausedBudget, ResumeAt: &t}`.

### [INFO] The down state still answers the project list

- **Category**: Test quality
- **File**: `internal/panel/markup_test.go:112`
- **Problem**: Possible gap: `markupDown` sets every `On*.Err` but leaves `ProjectsErr` nil, so `/search` and `/feed` still render the project filter with data. A real down daemon fails `Projects` too, and that branch (empty filter list) is not rendered.
- **Recommendation**: Set `fb.ProjectsErr = down` in `markupDown`.

### [INFO] The checker self-test does not cover the robust cases

- **Category**: Test quality
- **File**: `internal/panel/markup_test.go:183`
- **Problem**: The self-test has no case for a single-quoted value, an upper-case `STYLE=` attribute, a `<link href>` to another host, or a single-quoted script `src`. Also, `markupScriptSrcRe` (line 35) reads only double-quoted `src`, so `<script src='/static/live.js'>` is reported as an inline script. This fails closed (a false alarm), which is safe, but it is not documented.
- **Recommendation**: Add these cases, and accept single quotes in `markupScriptSrcRe`.

### [INFO] The login and guard 401 pages are not checked

- **Category**: Test quality
- **File**: `internal/panel/auth.go:200`
- **Problem**: `writeHTML` builds the `/login?c=<bad>` 401 page and the guard 401 page (`guard.go:87`) from fixed strings. They have no style and no URL now, so the risk is low, but they are HTML answers that the markup test does not render.
- **Recommendation**: Optional: run `markupProblems` on `GET /login?c=bad` and on a session page without a cookie.

### [INFO] routes.md says `fonts/*.woff2`, the handler serves any `.woff2`

- **Category**: Maintainability
- **File**: `specs/009-panel/contracts/routes.md:24`
- **Problem**: `staticHandler` (`internal/panel/handler.go:53`) switches on the extension only, so a `.woff2` file anywhere under `static/` is served. The contract says `fonts/*.woff2`. Today all woff2 files are in `fonts/`, so the behavior matches; the text is a little narrower than the code. The rest of the row (`.js`, `.css`, `font/woff2`, `max-age=86400`, other extensions → 404) matches the code and `contracts/ui.md:12`. The `/parts` row (line 37) matches `partsHandler` (`page_summary.go:187-199`).
- **Recommendation**: Optional: write "embedded `.js`, `.css` and `.woff2` files (today only in `fonts/`)".

### [INFO] The "Spec Kit input" section still names the font choice as open

- **Category**: Maintainability
- **File**: `docs/design/panel-visual.md:297`
- **Problem**: The "Decisions" section (lines 271-281) is correct and matches spec Clarifications (session 2026-11-17), FR-023, FR-038 and the Edge Cases: IBM Plex Sans 400/500/600 and Mono 400/500, Latin and Cyrillic, `error_fix`, no range for the text field. But line 297 still says the choice "(vendored IBM Plex or system stacks) is taken in clarify". It is the historical Spec Kit input, but a reader can see two answers.
- **Recommendation**: Optional: add "(closed: vendored IBM Plex, see Decisions)" to that line.

## Positives

- The 8 GET paths are the real set of GET page routes, and the 9 parts are exactly the `partsHandler` cases, including the new `side-status`.
- The test builds a new panel per state, so the view cache cannot leak data from the running state into the down state.
- The URL rule is strict (the whole body, not only attributes) and the `//host` case is caught for quoted `src`/`href`.
- The script check counts open `<script` tags against complete elements, so a broken or unclosed script tag cannot hide.
- The checker has a self-test, so a regex that matches nothing fails the build.
- The font half of SC-001 is already covered by `arch_test.go:113` (CSS `url()` and `@import`) and `handler_test.go:9` (woff2 type and cache).
- The doc changes are short and point to the spec instead of copying it.

REVIEW_RESULT: critical=0 warning=3 info=6 report=specs/027-panel-visual-refresh/reviews/phase-8-workflow-kit-review.md
