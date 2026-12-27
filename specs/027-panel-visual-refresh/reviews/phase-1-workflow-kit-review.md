# Code Review: Phase 1

**Date**: 2026-11-17
**Feature**: specs/027-panel-visual-refresh
**Scope**: git diff 027-panel-visual-refresh...HEAD (T001-T004, commits 1d96ee9..4fdb7a7)
**Files reviewed**: 5 text files (`internal/panel/arch_test.go`, `internal/panel/handler.go`, `internal/panel/handler_test.go`, `internal/panel/web/static/VENDOR.md`, `internal/panel/web/static/fonts/OFL.txt`) plus 10 binary `woff2` files checked by SHA-256 only
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Phase 1 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/027-panel-visual-refresh/tasks.md:36`
- **Problem**: T001-T004 (lines 36-39) still show `- [ ]`, but the code for all four tasks is on the phase branch. Possible process gap, if phase-runner does not mark them later.
- **Recommendation**: Mark T001-T004 as `[x]` when the phase merges.

### [INFO] Font test does not check a missing woff2 file or the body

- **Category**: Test quality
- **File**: `internal/panel/handler_test.go:22`
- **Problem**: The test checks status and headers for one existing font. It does not check that an unknown `.woff2` path answers 404, or that the body equals the embedded file. The current code is correct for both cases (`http.FileServer` answers 404 and `http.Error` replaces the `font/woff2` type), so this is only possible future regression cover.
- **Recommendation**: Optionally add `GET /static/fonts/missing.woff2` -> 404 and compare `rec.Body` length with the embedded file.

## Notes

- Approved exception: the `static/fonts/OFL.txt` entry in `embeddedURLNotes` (`internal/panel/arch_test.go:129-132`) is user-approved. It is narrow (one path), has a reason, and `TestStaticFonts` pins that the handler answers 404 for it. Not reported as a finding.
- Checks were not run by this review (read-only mode). Run `mise run check` before merge.

## Positives

- All 11 SHA-256 values in `VENDOR.md` match the committed files (checked with `Get-FileHash`).
- `staticHandler` sets `Content-Type: font/woff2` in the handler, not through the global MIME table, as research R3 decides; other extensions keep the 404.
- `.woff2` gets the same `max-age=86400` cache as js and css; the doc comment and `@modified-by T004` tag are updated.
- The test is table-like, uses `t.Context()`, and covers both the served font and the two private notes (`OFL.txt`, `VENDOR.md`).
- The vendor record gives package versions, tarball URLs and hashes, the license, and the reason (offline panel, CSP `default-src 'self'` unchanged).
- Latin-1 and Cyrillic split files keep the binary growth small (about 195 KB for 10 files).

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/027-panel-visual-refresh/reviews/phase-1-workflow-kit-review.md
