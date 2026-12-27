# Code Review: Phase 2

**Date**: 2026-11-17
**Feature**: specs/027-panel-visual-refresh
**Scope**: git diff 027-panel-visual-refresh...HEAD (tasks T005–T017, 13 commits)
**Files reviewed**: 30
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 1 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 1 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **3** | **3** |

## Must fix (CRITICAL)

1. The hidden daemon banner is visible on every page — `internal/panel/web/static/panel.css:237`

## Findings

### [CRITICAL] The hidden daemon banner is visible on every page

- **Category**: Spec compliance
- **File**: `internal/panel/web/static/panel.css:237` (with `internal/panel/web/templates/layout.html:2`)
- **Problem**: T014 changed the `status-banner` class from `banner` to `notice`. The template still hides the empty banner with the `hidden` attribute. `.notice { display: flex; ... }` is an author rule, so it overrides the user-agent rule `[hidden] { display: none }`. The only hide rule is `.banner[hidden] { display: none; }` (`panel.css:172`), and it no longer matches. Result: when the daemon is fine, every page shows an empty yellow notice box with dots above the page header. This breaks FR-013 and the design "Shell" (the banner shows only when the daemon has a problem). The goldens do not catch it, because they check markup and not CSS.
- **Recommendation**: Add `.notice[hidden] { display: none; }` (or a global `[hidden] { display: none !important; }`) after the `.notice` rule. Add a CSS test that checks the hide rule for `.notice[hidden]` exists.

### [WARNING] The daemon banner shows two dots: a warn dot and a fail dot

- **Category**: Spec compliance
- **File**: `internal/panel/web/static/panel.css:241`, `internal/panel/web/templates/layout.html:2`
- **Problem**: `.notice::before` draws a dot in `--warn`. The banner markup also adds `<span class="state state-fail" aria-hidden="true"></span>`, and `.state::before` draws a second dot in `--fail`. FR-013 and the design say "the notice style with a fail dot", so the banner must have one dot in `--fail`.
- **Recommendation**: Give the banner a modifier (for example `class="notice notice-fail"` with `.notice-fail::before { background: var(--fail); }`) and remove the extra span. Or hide `.notice::before` when the notice contains a `.state` dot. Keep the class names in `contracts/ui.md` in sync.

### [WARNING] No test covers the visible/hidden state of the banner or the shell CSS rules

- **Category**: Test quality
- **File**: `internal/panel/contrast_test.go:1`, `internal/panel/nojs_test.go:86`
- **Problem**: The contrast test parses `panel.css` for tokens only. No test checks that a `hidden` banner stays hidden, or that the shell rules of T015 exist. This let the CRITICAL finding above pass `mise run check` and the regenerated goldens.
- **Recommendation**: Extend the CSS test with a check for the `[hidden]` rule of `.notice`. Optionally check the key shell values (`flex: 1 1 208px`, `flex: 999 1 560px`).

### [WARNING] Dead CSS rules for the old banner class

- **Category**: Maintainability
- **File**: `internal/panel/web/static/panel.css:171`
- **Problem**: `.banner { ... }` and `.banner[hidden] { ... }` no longer match any markup, because T014 renamed the class to `notice`. They are kept under "Old rules kept for the current templates", but no template uses them.
- **Recommendation**: Remove the two `.banner` rules when you add the `.notice[hidden]` rule.

### [INFO] Possible problem: `Page.Header` is a plain string, but the slot is for a form

- **Category**: Spec compliance
- **File**: `internal/panel/render.go:32`, `internal/panel/web/templates/layout.html:38`
- **Problem**: The design and FR-010 put a quick search form or the project filter into the page header. `html/template` escapes a `string`, so a form in `Header` will show as text. T019 fills it later, so this is not a bug now, but the type will force a change.
- **Recommendation**: In T019, use a sub-template (for example `{{block "page-head" .}}{{end}}`) instead of a string field. Or change the type before pages start to use it.

### [INFO] One more `Status` call on every page render

- **Category**: Performance
- **File**: `internal/panel/side.go:27`
- **Problem**: `vs.side()` calls `Backend.Status` on every full page and on each `side-status` part refresh. The Summary page already calls `Status` in `summaryView`, so it now calls it twice. When the daemon is down, each call can also run `rediscover`. The calls are local and cheap, so the impact is small.
- **Recommendation**: Optional. Reuse a fresh `side` cache entry (for example younger than one second) or share the status answer within one request.

### [INFO] Possible accessibility gap: the `h1` is outside the `<main>` landmark

- **Category**: Maintainability
- **File**: `internal/panel/web/templates/layout.html:35`
- **Problem**: The new `<header class="page-head">` with the `h1` sits before `<main>`. A "skip to main content" jump lands after the page title. The design does not say where the landmark starts, so this is only possible.
- **Recommendation**: Consider moving `<main>` up so it wraps `.page-head` and the content, or keep it and record the choice.

## Checks requested by the caller

- **Shell markup vs. design "Shell" and `contracts/ui.md`**: Matches, except the two banner findings above. `.shell` > `.side` + `.main`; the name `brain` + `panel` in mono; six links, each with a 16 px stroke SVG (`viewBox`, `aria-hidden="true"`, `stroke="currentColor"`, `fill="none"`); `aria-current="page"` on the active link; the sub-templates `side-nav`, `side-status`, `state` and `card-type` exist; `side-status` has `id="side-status"` and the four triggers `brain:daemon`, `brain:sync.started`, `brain:sync.finished`, `brain:reload`; `status-banner` keeps its id, htmx attributes and place above the content. No `style` attribute, no `<style>`, no external URL, no new script.
- **Regenerated goldens** (`internal/panel/testdata/*.golden`): All seven goldens show the same shell, the active link of each page, the fixed test address `127.0.0.1:47900`, and the `hidden` banner. They are consistent with `layout.html`. They do not reveal the CSS problem.
- **CSS cascade order** (`panel.css`): Correct. The nine light `.type-<name>` rules (lines 113–121) come before `@media (prefers-color-scheme: dark)` (line 123), which redefines the same selectors (lines 143–151), so the dark values win in the dark theme. The light `:root` tokens (line 87) come before the dark `:root` block (line 124). All rules after the media block use `var(--token)` only, so none of them overrides a dark value. `.type-unknown` (line 218) uses `var(--muted)` and does not conflict.
- **Shell CSS vs. design**: `.side { flex: 1 1 208px }`, `.main { flex: 999 1 560px; min-width: 0; padding: 0 28px 40px }`, content and header max 1240 px, menu items `min-height: 34px`, active item `--raised` + weight 600 + `--accent` icon — all match T015 and the design. Narrow-window rules are left for a later task, as the CSS comment says.

## Positives

- Test-first order is clean: T005–T008 add failing tests, T009–T013 make them pass.
- `cardType` glyphs are constant strings, so `template.HTML` never wraps collected text; the unknown type falls back safely.
- `sideStatus` reuses `loadView` and its cache, so the Sync badge survives a down daemon, and a test covers this case.
- The contrast test parses the real CSS and checks both themes, all 17 tokens and the nine type colors.
- The no-JS test checks the side status block on all seven pages.
- `Addr` comes from the real listener (`ln.Addr()`), and tests use a fixed address, so the goldens stay stable.

REVIEW_RESULT: critical=1 warning=3 info=3 report=specs/027-panel-visual-refresh/reviews/phase-2-workflow-kit-review.md
