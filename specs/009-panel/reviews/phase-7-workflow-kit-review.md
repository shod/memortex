# Code Review: Phase 7

**Date**: 2026-11-09
**Feature**: specs/009-panel
**Scope**: git diff 009-panel...HEAD (T034, T035, T036)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 1 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Save compares the form with the values read at POST time, not with the values the page showed

- **Category**: Correctness
- **File**: `internal/panel/page_settings.go:164` (and `internal/panel/settings.go:107`)
- **Problem**: The POST handler reads the settings again and gives them to `diff` as `shown`. But the form holds the values of the earlier GET. When the stored value changed between the GET and the POST (a second tab, the CLI, a later daemon default), every field the user did not touch differs from the new value. `diff` then sends the old value back and silently reverts the other change. FR-061 says "send only the changed values", and data-model.md §SettingsDiff compares with the *shown* value. The bool rule makes it worse: a bool setting that the old form did not render (a new key) is absent, so `parseField` returns `false` and the save turns it off.
- **Recommendation**: Put the shown value in the form, for example `<input type="hidden" name="shown.<key>" value="...">` per field (for a bool: `shown.<key>=on|off`). In `diff`, compare the entered value with `shown.<key>`, not with the fresh value, and skip a key (also a bool) that has no `shown.<key>`. Keep the fresh read for types, defaults and allowed values. Add a diff test: shown `workers=2` in the form, fresh value `4`, only `carder.model` changed → only `carder.model` is sent; and a test with a bool key that has no `shown.` field → no change.

### [INFO] An int above 2^53 is rounded and accepted

- **Category**: Correctness
- **File**: `internal/panel/settings.go:116`
- **Problem**: The int path parses with `ParseFloat` and rejects only `|f| > 2^53`. `"9007199254740993"` parses to exactly `2^53`, passes the check, and the panel sends a different number than the user typed. NaN, `Inf`, `1e400` and fractions are correctly rejected. `ParseFloat` also accepts hex floats such as `0x1p3` (gives 8); a number input never sends them, so this is only theoretical.
- **Recommendation**: Try `strconv.ParseInt(strings.TrimSpace(raw), 10, 64)` first. Fall back to `ParseFloat` only for forms like `2.0` or `1e3`, and use `math.Abs(f) >= maxExactInt` there. Add the cases `"9007199254740993"`, `"1e20"`, `"NaN"`, `"Inf"`, `"-Inf"`, `"1e400"` to `TestDiffBadNumberIsAFieldMessage`.

### [INFO] A daemon field message for a key that the page does not show is lost

- **Category**: Correctness
- **File**: `internal/panel/page_settings.go:193`
- **Problem**: Possible issue. The 422 `fields` map goes into `problems` by `fp.Name`. A name that is not one of the shown keys (for example a cross-field rule, or `reset`) has no block, so the page says "Check the marked fields." and no field is marked.
- **Recommendation**: When a `fp.Name` has no shown key, add a fixed form-level text, for example "The daemon refused a value that has no field on this page.". Do not print `fp.Problem` outside a field block. Add a test with `Fields: [{Name: "other", Problem: "x"}]`.

### [INFO] "Daemon is not running" shows twice on a failed save

- **Category**: Correctness
- **File**: `internal/panel/page_settings.go:170`
- **Problem**: On a failed read with the daemon down, `pv.BannerText()` already gives the banner, and `settingsFailure` puts the same banner text into `d.Msg`. The page shows the same sentence twice. Also, `ErrUnauthorized` is not an `APIError`, so `isDown` maps a token problem to 503 and "not running" (same as `loadView`, so not new).
- **Recommendation**: For `isDown(err)`, leave `d.Msg` empty (the banner is enough) or use a short fixed text such as "Not saved.". Keep `noticeFailed` for the other errors.

### [INFO] "Reset to default" saves at once, not "puts the default in the field"

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/settings.html:17`
- **Problem**: research R11 says "reset puts the default value in the field", and US5 scenario 5 says "chooses Reset … and saves". The button is a submit button: it saves the reset key and every other entered value in one request. Without JavaScript this is the only way, and it meets FR-062. But a user who edited other fields does not expect the reset button to save them too.
- **Recommendation**: Accept it and update R11 to say "reset is a submit button: it saves the default together with the other entered values". Or make the reset POST send only the reset key (ignore other changes when `reset` is present) and state it in contracts/routes.md.

### [INFO] routes.md does not list the 502 and 503 answers of POST /settings

- **Category**: Spec compliance
- **File**: `internal/panel/page_settings.go:222`
- **Problem**: `failureStatus` answers 503 (daemon down) or 502 (other daemon error) with the full page. contracts/routes.md for `POST /settings` names only 303, 422 and "No changes". The behavior is sensible, but the contract does not say it.
- **Recommendation**: Add "503 page with the banner when the daemon is down; 502 page with a fixed notice for other daemon errors; the entered values stay" to the `POST /settings` row.

### [INFO] A failed read on save calls the daemon again

- **Category**: Performance
- **File**: `internal/panel/page_settings.go:168`
- **Problem**: When `fetchWithRetry` fails, the handler calls `vs.settingsView`, which runs `fetchWithRetry` again. With the daemon down this is up to four requests and a second wait for each POST.
- **Recommendation**: On the error, read `vs.cache.get(settingsKey)` and build the `PageView` (stale data, banner from `isDown(err)`) without a new call. A small helper `staleView(key, err)` next to `loadView` keeps it in one place.

### [INFO] Failure tests do not check the status or the "no daemon text" rule

- **Category**: Test quality
- **File**: `internal/panel/page_settings_test.go:356`
- **Problem**: `TestSettingsSaveFailureOtherThanInvalidIsNotLost` checks only "not 303" and "no Saved". It does not check 503, the 502 path (`APIError{Code: "internal", Message: "secret detail"}`), that `Message` is not in the body, or that the entered values stay. There is no POST test for a failed `Settings` read, and no diff test for NaN, Inf or overflow (see above).
- **Recommendation**: Add `TestSettingsSaveRefusedIs502AndHidesDaemonText` (status 502, body has no "secret detail", `value="4"` kept), assert 503 in the existing test, and add `TestSettingsSaveWhenReadFails` (`OnSettings.Err = ErrNotRunning` → 503, no `UpdateSettings` call).

## Notes on the review focus

- **Spec and contract**: US5 scenarios 1–5 are covered: label, value, default, range or values (`TestSettingsShowsLabelValueDefaultAndRange`, golden file); two changes → one `UpdateSettings` with only these keys and 303 to `/settings?saved=1`; 422 with `fields` → message under each field, values kept; no change → "No changes" and no call; reset → default. The range check is left to the daemon (422), and the inputs carry `min`/`max`, so the browser also checks. This matches FR-061 ("when the daemon refuses any value").
- **Types and parsing**: Typed values are `int64`, `float64`, `bool`, `string`. `"2.0"` for an int and `"1.00"` for a float are "no change". NaN, `±Inf`, `1e400` and fractions for an int give a fixed field message. Enum input outside `values` gives a message before any call. An absent checkbox is `false`; reset wins over the entered text; an unknown reset key is ignored.
- **CSRF and origin**: `POST /settings` goes through `Guard`. `TestSettingsForeignOriginChangesNothing` checks 403 and no backend call. Only `r.PostForm` is read, so query values cannot inject a key.
- **No raw daemon text**: Notices are fixed constants (`noticeInvalid`, `noticeFailed`, banner text). `APIError.Message` is never printed. `fp.Problem` is printed under its field, because FR-061 asks to "show each daemon message next to its field"; `html/template` escapes it (`TestSettingsEscapesValues`).
- **PRG and status codes**: Good save → 303 `/settings?saved=1`. Bad input or daemon 422 → 422 page. Daemon down → 503, other daemon error → 502. "No changes" → 200. Bad form body → 400.
- **htmx and `hx-boost="false"`**: The choice is correct. The layout sets `hx-boost="true"` on `<body>`. A boosted POST that answers 422, 502 or 503 is not swapped by htmx by default, so the user would see nothing and lose the field messages. With `hx-boost="false"` the form is a plain browser POST: 422 pages render, 303 works, and the page works without JavaScript (FR-083). The cost is a full page load on save, which is fine for a rare action. A 422 page at the POST URL re-posts on reload; this is normal for this pattern.
- **CSP**: No `style=` attribute, `<style>` or inline script in `settings.html`. The new rules are in `panel.css`.

## Positives

- `diff` is pure and small, with a table test per R11 case; the field messages are fixed texts and never hold the input.
- The 422 page keeps every entered value, also for the fields without a problem.
- `formatSettingValue` shows `2` and not `2.000000` for JSON numbers, and `on`/`off` for bools.
- The golden file pins the full page. `go test ./internal/panel/ -run 'Settings|Diff'` passes.

REVIEW_RESULT: critical=0 warning=1 info=7 report=specs/009-panel/reviews/phase-7-workflow-kit-review.md
