# Code Review: Phase 1 — 026-tui-visual-refresh

- **Scope**: `git diff 026-tui-visual-refresh...HEAD` (commits `55937be` T001, `595da0c` T002)
- **Base**: `026-tui-visual-refresh` (`1345216`)
- **Feature**: `specs/026-tui-visual-refresh`
- **Tasks**: T001, T002
- **Rules skills**: none configured (`.claude-project.json` → `review.rules` is absent)
- **Constitution**: not read (`.specify/memory/constitution.md` not used by this phase; no Go code changed)

## Changed files

| File | Change |
|---|---|
| `go.mod` | `github.com/charmbracelet/colorprofile v0.4.3` and `github.com/charmbracelet/x/ansi v0.11.9` moved from the indirect block to the direct `require` block. No version change. |
| `internal/tui/testdata/api/wide.json` | New fixture: 3 search hits (emoji title, CJK title, ASCII title) and one full card with an emoji + CJK title. |

`go.sum` did not change. This matches T001 ("no version change", "`go.sum` does not get new modules").

## Summary

| Severity | Count |
|---|---|
| CRITICAL | 0 |
| WARNING | 0 |
| INFO | 2 |

Both tasks do what `tasks.md` asks. The phase is a small setup phase with no production code.

## Findings

### INFO-1 — T001 verification step conflicts with the planned state of `go.mod`

- **Category**: Spec compliance / maintainability
- **File**: `specs/026-tui-visual-refresh/tasks.md:32`, `go.mod:11-12`
- **Problem**: T001 says "run `mise exec -- go mod tidy` and confirm that `go.sum` does not get new modules". No package of the module imports `colorprofile` or `x/ansi` yet (T005/T006 add the imports). So `go mod tidy` now puts the `// indirect` comment back on both lines. The direct requires survive only because nobody runs `tidy` before T006. This is planned, but a later task or hook that runs `go mod tidy` before T006 silently reverts T001.
- **Recommendation**: No code change. Keep T005/T006 before any `go mod tidy` run, or re-check at the end of the phase that adds the imports that both modules are direct requires. Optionally note in `tasks.md` that the `tidy` check of T001 is valid only after T006.

### INFO-2 — `wide.json` wraps both payloads in one object

- **Category**: Test quality
- **File**: `internal/tui/testdata/api/wide.json:1-2`, `:7`
- **Problem**: T002 asks for "a search answer in the shape of `search.json`" and "a full card in the shape of `card.json`". The file holds both under the top-level keys `search` and `card`. Each inner object matches the shape of the existing fixtures. But the fake API in `internal/tui/backend_test.go` (`readFile`) serves whole files as response bodies, so this file cannot be served as-is as a `/search` or card response. T028 renders views directly, so this is possibly fine.
- **Recommendation**: In T028, decode the wrapper (`struct{ Search ...; Card ... }`). If a later test needs the payloads through the fake API, split the file into `wide_search.json` and `wide_card.json`.

## Checks not repeated here

- Formatting, lint, architecture and tests are covered by `mise run check` (phase CHECKS).
- `go.sum` unchanged: confirmed by `git diff --stat`.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/026-tui-visual-refresh/reviews/phase-1-workflow-kit-review.md
