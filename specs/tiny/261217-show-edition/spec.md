# Tiny Fix: Show the daemon version and edition in the UIs

**Date**: 2026-12-17
**Type**: feat
**Branch**: feat/show-edition
**Scope**: large — user chose tiny-fix

## What

The user cannot see which daemon build runs: Community Edition (CE, the open-source build)
or Enterprise Edition (EE, a build with modules). GET /status gets an `edition` field. The TUI,
the system tray and the web panel show the daemon version and the edition. The `version`
command says `edition: community` instead of `edition: open-source` (user decision, 2026-12-17).

## Context

| File | Role |
|------|------|
| `pkg/apiproto/types.go` | Change — `Status.Edition`, edition constants and display helpers |
| `internal/app/version.go` | Change — one helper maps the module names to the edition |
| `internal/app/api.go`, `internal/app/run.go` | Change — the status source gets the edition of the build |
| `internal/tui/status.go` | Change — the state line shows `v<version> CE` or `v<version> EE` |
| `internal/tray/state.go`, `internal/tray/view.go`, `internal/tray/types.go` | Change — a disabled menu line with version and edition |
| `internal/panel/page_settings.go` | Change — a `daemon` line in the "Files and locations" block |
| `docs/prd.md`, `docs/features.md`, `docs/design/architecture.md`, the Enterprise install guide (`install.md`), `docs/openapi.yaml`, `docs/dashboard-api.md` | Change — new wording and the new field |

## Requirements

1. GET /status has `"edition": "community"` in a build without modules and
   `"edition": "enterprise"` in a build with modules (all built-in modules, enabled or not —
   the same list as `memortex version`).
2. The field uses `omitempty`. A client that reads a status without the field (an old daemon)
   shows the version only and no edition. It does not guess.
3. `apiproto` has one place for the display text: short form `CE` / `EE`, long form
   `Community Edition (CE)` / `Enterprise Edition (EE)`. Unknown or empty value gives an empty text.
4. `memortex version` prints `edition: community`, or `edition: enterprise (<modules>)`.
5. TUI status state line: `v9bd91e7 EE` (version, a space, the short form).
6. Tray: a new disabled menu item at the top: `Daemon 9bd91e7 · EE`. Without the edition:
   `Daemon 9bd91e7`. Without a daemon connection: `Daemon: not available`.
   Text from the status passes `oneLine` and has a length limit.
7. Panel info block: a first line `daemon` with `9bd91e7 · Enterprise Edition (EE)`; without the
   edition only the version. The value is plain text (escaped).
8. An end-to-end test starts the daemon through the real path with a test module and reads
   `enterprise` from GET /status; a test without modules reads `community`.

## Plan

1. Add the field and the helpers to `apiproto`, with unit tests.
2. Add `editionOf(modules)` in `internal/app/version.go`; use it in `editionLine` and pass the
   edition into `statusSource` through `apiControl`. Update the tests that expect `open-source`.
3. Show the edition in the TUI, the tray and the panel, each with tests.
4. Update the docs and the API contract.

## Out of Scope

- A badge in the panel header or side bar.
- The version of the tray, panel and TUI programs themselves (they are core builds).
- Old specs (`specs/044-open-core-split/`): they record history and stay as they are.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
