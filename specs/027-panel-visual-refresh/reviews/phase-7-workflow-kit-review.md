# Code Review: Phase 7

**Date**: 2026-11-17
**Feature**: specs/027-panel-visual-refresh
**Scope**: git diff 027-panel-visual-refresh...HEAD (tasks T044–T049, User Story 5, FR-037…FR-039, research R9)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Note: the review ran read-only git commands only. It did not run `go test` or `mise run check`;
phase-runner runs the checks.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Reset is enabled but has no effect after a 422 or 502/503 re-render

- **Category**: Correctness
- **File**: `internal/panel/page_settings.go:338` (with `internal/panel/web/templates/settings.html:34`, `internal/panel/settings.go:54`)
- **Problem**: `Changed` uses `f.Input`, which is the entered form value after a re-render with the
  form overlay. `diff` resets a key against the stored daemon value (`s.Value`), not the entered
  value. Case: the stored value equals the default (300), the user types 500 and another field is
  bad, so the page answers 422. The row now shows the `changed` badge and an enabled Reset. A Reset
  click sends no change for that key (stored == default). The other bad field gives 422 again, or,
  without other edits, the page shows "No changes". In both cases `settingsPageOf(pv, form, …)`
  overlays the entered 500 again, so the row still shows 500, the badge and an enabled Reset. The
  user sees a Reset button that never resets. The same happens on the 502/503 path
  (`settingsPageOf(pv, form, nil)`). The reverse case (stored ≠ default, entered = default after a
  422) gives a disabled Reset; Save still applies the default there, so it is acceptable.
- **Recommendation**: Decide the meaning of "the value" in FR-038 for a re-render. Either base the
  Reset `disabled` state on the stored value (keep a separate `StoredChanged` flag), or, when the
  form has `reset=<key>`, drop the entered value for that key from the overlay so the re-render
  shows the default. Add a handler test for this case.

### [WARNING] No test covers `Changed` / Reset state on a re-render with entered values

- **Category**: Test quality
- **File**: `internal/panel/page_settings_test.go:581`, `internal/panel/page_settings_test.go:613`
- **Problem**: `TestSettingFieldChangedComparesByType` and `TestSettingsPageChangedCount` call
  `settingsPageOf(…, nil, nil)` only, so they check the stored value. No test checks the badge,
  the `class="changed"` control, the count and the Reset `disabled` attribute when the form overlay
  is present (422 path), nor a bool field changed by the overlay (checkbox unchecked against a
  default "on"). `settings.golden` has 0 changed fields; `settings-groups.golden` covers only text
  and int. Edge cases of `settingChanged` (empty input, " 100 ", "1e2" vs "100", "-0", "abc") have
  no test either.
- **Recommendation**: Add table cases with a form overlay: empty input (changed), whitespace
  around the default (not changed), "1e2" vs default 100 (not changed), "-0" vs 0 (not changed),
  "abc" (changed), bool overlay off vs default on (changed), enum overlay. Assert the rendered
  `disabled` on Reset for one changed and one unchanged row.

### [INFO] Entered value that is a number equal to the default hides the badge while the input text differs

- **Category**: Correctness
- **File**: `internal/panel/page_settings.go:78`
- **Problem**: `settingChanged` trims and parses ints with `ParseFloat`, so " 100 ", "1e2" and
  "100.0" equal 100, and "-0" equals 0. This matches `parseInt`/`parseFloat` in
  `internal/panel/settings.go:149`/`:167`, which accept the same forms, so save and badge agree.
  Empty input does not parse and compares by string, so it is "changed" (correct, the save gives a
  field error). "NaN"/"Inf" parse in `settingChanged`; NaN != NaN gives "changed", and Inf
  differs from any default, so both are "changed" and the save rejects them. No bug found; noted
  for completeness. Bool compares `Checked` with `Default == "on"`; `formatSettingValue` gives
  "on"/"off" for bool, so this is correct. Enum and text compare by exact string, as R9 says.
- **Recommendation**: None beyond the test cases in the warning above.

### [INFO] Reset button text is "Reset to default", the mockup and FR-038 say "Reset"

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/settings.html:34`
- **Problem**: FR-038 and `docs/design/panel-visual/settings.html` use "Reset". The code keeps
  "Reset to default" because FR-040 keeps the user texts of `specs/009-panel/contracts/routes.md`
  and a test depends on it. This is a conflict between FR-038 and FR-040.
- **Recommendation**: Record the decision in the spec (FR-038 note or research) so the next
  review does not report it again.

### [INFO] Range with only one bound prints an empty side

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/settings.html:24`
- **Problem**: `ShowRange` is true when Min or Max is set (`page_settings.go:339`), and the
  template prints `Range: {{.Min}} to {{.Max}}`. A setting with only `min` gives "Range: 0 to ".
  The case "float with min only" exists in `TestSettingFieldShowRange`. No current daemon key has
  one bound (fixture `settings_all_keys.json`), and the old template had the same behavior.
- **Recommendation**: Optional: print "at least {{.Min}}" / "at most {{.Max}}" for a one-bound range.

### [INFO] Checked areas with no findings

- **Category**: Correctness
- **File**: `internal/panel/page_settings.go:107`
- **Problem**: Not a problem. Checked and found correct:
  - `settingGroupTable` matches research R9 exactly (4 groups, keys and order); "Other" is last and
    absent when empty (`groupSettingFields`, tests at `page_settings_test.go:526`, `:556`, `:569`).
  - Fixture keys equal the daemon registry (`internal/api/settings_test.go`
    `TestPanelSettingsFixtureHasEveryKey`); the panel does not import `internal/api`.
  - Form field names `<key>`, hidden `shown.<key>` and `reset=<key>` stay; the save, 303, 422,
    502 and 503 handler code did not change (only `settingsPageOf` gained fields).
  - Template matches the mockup: info panel first, count row with primary Save above and under the
    form, one panel per group, `Default: … · Range: …` (no range for text), `changed` badge before
    the control, ghost Reset disabled when unchanged.
  - CSS uses tokens only (`--accent`, `--line`, `--faint`, `--muted`, `--mono`, `--sans`); no
    hex colors. `input.changed, select.changed` border rule already exists (`panel.css:383`);
    the checkbox gets an outline. At 360 px the `.setting` and `.setting-control` rows wrap
    (`flex-wrap`, `min-width: 0`, `input { max-width: 100% }`), so badge + 170 px control + Reset
    wrap without horizontal scroll. The removed `.setting` rules were used only by
    `settings.html` (no other template uses `class="setting"`).
- **Recommendation**: None.

## Positives

- The group table is small, ordered and guarded twice: a panel test against the fixture and an
  API test that keeps the fixture equal to the registry, without breaking `.go-arch-lint.yml`.
- `settingChanged` uses the same number parsing rules as the save path, so the badge and the save
  agree on what is a change.
- The no-JS flow stays: Reset is a real submit button, and every existing settings handler test
  still covers save, 422, 502 and 503.
- The new golden `settings-groups.golden` shows the full grouped page with two changed rows.

REVIEW_RESULT: critical=0 warning=2 info=4 report=specs/027-panel-visual-refresh/reviews/phase-7-workflow-kit-review.md
