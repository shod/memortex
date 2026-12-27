# Code Review: Phase 1

**Date**: 2026-11-09
**Feature**: specs/009-panel
**Scope**: git diff 009-panel...HEAD (branch phase/1-009-panel, tasks T001–T004)
**Files reviewed**: 9 (plus `internal/panel/web/static/htmx.min.js`: hash and URL scan only, vendored file)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] VENDOR.md in the embedded static folder will fail the planned T038 "no URL" test

- **Category**: Correctness
- **File**: `internal/panel/web/static/VENDOR.md:6` (embedded by `internal/panel/web/embed.go:10`)
- **Problem**: `//go:embed templates static` embeds every file in `static/`, so `VENDOR.md` is part
  of the program. Line 6 has `https://registry.npmjs.org/...`. Task T038 (Phase 8) adds a test that
  "no template or static file contains `http://` or `https://`" (FR-084). That test will fail on
  this file. `htmx.min.js` itself has no URLs (checked).
- **Recommendation**: Decide this before T038. Options: move `VENDOR.md` out of `static/` (for
  example to `internal/panel/web/VENDOR.md`, and update T003/plan text), or narrow `embed.go` to
  `static/*.js static/*.css`, or let the T038 test skip `*.md` files. Keep the source URL in the
  record either way.

### [INFO] Non-asset files are embedded and may be served under /static/

- **Category**: Security
- **File**: `internal/panel/web/embed.go:10`
- **Problem**: Possible: if a later task serves `static/` with `http.FileServer(http.FS(...))`,
  `/static/VENDOR.md` becomes reachable. The risk is low (public license text only), but the
  route contract lists only the panel assets. `templates/README.md` is also embedded; it is
  harmless if templates parse with a `*.html` pattern.
- **Recommendation**: When the static route is built (Phase 2), serve only the listed asset files,
  or embed only `*.js`/`*.css` from `static/`. The same change also fixes the WARNING above.

### [INFO] Phase 1 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/009-panel/tasks.md:48`
- **Problem**: T001–T004 are implemented and committed, but lines 48–51 still show `- [ ]`.
- **Recommendation**: Mark T001–T004 as `- [x]` when the phase merges, if phase-runner does not
  do it.

## Positives

- All four Phase 1 tasks match `tasks.md` exactly: the arch-lint component and deps
  (`panel: [apiclient, apiproto, platform]`, `cmd` may depend on `panel`), the `doc.go` package
  comment, the `cmd/memortex-panel` entry point with the same `Main(args, stdout, stderr, getenv)`
  shape as `memortex-tui` and `memortex-tray`, and the cross builds wired into `build:cross` and `build`.
- The vendored htmx file is verified: its SHA-256 (`d6fdc75f…f717`) matches `VENDOR.md`, the
  version (2.0.11) matches research R1, and the 0BSD license text is included.
- The `typos` exclusion is narrow (one path) and has a reason comment, as AGENTS.md requires.
- `memortex-panel` is built without the Windows GUI flag, which is correct for a server process.
- The stub `Main` is minimal and clearly marked; no dead code or unused abstractions.

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/009-panel/reviews/phase-1-workflow-kit-review.md
