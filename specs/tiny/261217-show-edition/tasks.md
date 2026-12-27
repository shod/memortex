# Tasks: Show the daemon version and edition in the UIs

**Spec**: [spec.md](spec.md)

## Phase 1: Show the daemon version and edition in the UIs

- [x] T001 Add `Status.Edition` (`json:"edition,omitempty"`), the constants `EditionCommunity` / `EditionEnterprise` and the helpers `EditionShort` (CE/EE) and `EditionLabel` (Community Edition (CE) / Enterprise Edition (EE)), empty for an unknown value, with unit tests in `pkg/apiproto/types.go`, `pkg/apiproto/edition_test.go`
- [x] T002 Add `editionOf(modules)` and use it in `editionLine` (`edition: community`); pass the edition through `apiControl` into `statusSource` so GET /status sets it; add end-to-end tests (daemon with a test module → `enterprise`, without → `community`) and update the tests that expect `edition: open-source` in `internal/app/version.go`, `internal/app/api.go`, `internal/app/run.go`, `internal/app/modules_start_test.go`, `internal/app/cli_test.go`, `cmd/memortex/main_test.go`, `ext/exttest/kit_test.go`
- [x] T003 Show the short edition after the version in the TUI status state line (`v9bd91e7 EE`; version only when the edition is empty), with tests in `internal/tui/status.go`, `internal/tui/status_test.go`
- [x] T004 Add a disabled tray menu item at the top: `Daemon <version> · <CE|EE>`, `Daemon <version>` without the edition, `Daemon: not available` without a connection; keep the version and edition in `State` from `reduceStatus`; one-line and length-limit the text; tests in `internal/tray/state.go`, `internal/tray/view.go`, `internal/tray/types.go`, `internal/tray/view_test.go`
- [x] T005 Add a first `daemon` line to the panel "Files and locations" block: `<version> · Enterprise Edition (EE)`, version only without the edition, plain escaped text; tests in `internal/panel/page_settings.go`, `internal/panel/page_settings_info_test.go`
- [x] T006 Update the docs: `version` output wording (`edition: community`), the `edition` field of GET /status, and the new TUI, tray and panel lines in `docs/prd.md`, `docs/features.md`, `docs/design/architecture.md`, the Enterprise install guide (`install.md`), `docs/openapi.yaml`, `docs/dashboard-api.md`
