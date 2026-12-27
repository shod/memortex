# Quickstart: validate memortex-tui

This guide proves the feature end to end. Contracts: [contracts/cli.md](contracts/cli.md),
[contracts/backend.md](contracts/backend.md). State: [data-model.md](data-model.md).

## Prerequisites

- Feature 007 (local API) is in the branch.
- `mise install` is done.
- A test data folder with cards, for example the one from `specs/007-local-api/quickstart.md`.

## 1. Automated checks

1. Run `mise run check`. Expect a green result. It includes the CGO-free cross build of
   `memortex-tui` for Windows and Linux (FR-060, SC-006).
2. Run `mise exec -- go test ./internal/tui/... -v`. Expect the tests for all acceptance scenarios
   of User Stories 1–4 to pass without a terminal (FR-061).
3. Run `mise exec -- go-arch-lint check`. Expect no violation: `internal/tui` imports only
   `apiclient`, `apiproto`, `config` and `version` (FR-002).

## 2. Build and version

1. Run `mise run build`.
2. Run `bin/memortex-tui --version`. Expect the version line and exit code 0 (FR-062).

## 3. Daemon not running (User Story 2)

1. Make sure that no daemon runs for the test data folder.
2. Run `bin/memortex-tui --data-dir <test folder>`.
3. Expect the message "The daemon is not running" and a retry countdown (FR-004, FR-005).
4. In a second terminal, run `bin/memortex run --data-dir <test folder>`.
5. Expect the TUI to connect in 20 s or less without a key press (SC-003).
6. Stop the daemon. Expect "connection lost, reconnecting" and the old data marked `(stale)`.
7. Delete `api.token` and start the daemon again. Expect the TUI to connect with the new token.

## 4. Search and card (User Story 1)

1. Press `/`, type `why SQLite`, press `enter`. Expect at most 8 cards with scores in 500 ms or
   less (SC-001).
2. Press `p` and choose a project. Press `t` and choose `decision`. Press `enter` again. Expect
   only matching cards.
3. Press `tab`, select a card, press `enter`. Expect the full card with atoms and the source
   reference. Scroll with `pgdn`.
4. Press `tab` to a related card and `enter`. Press `esc` twice. Expect the result list with the
   same selection.
5. Search for `!!!`. Expect "No cards found."

## 5. Recent feed and live update (User Story 3)

1. Press `2`. Expect cards under day headings, newest first.
2. Keep the feed open. Let the daemon create a card (run a sync on a source with new sessions).
3. Expect the new card at the top in 2 s or less (SC-002).

## 6. Status (User Story 4)

1. Press `3`. Expect state, version, counts, carder state, pause flag and warnings.
2. In another terminal, start a sync through the API (or wait for a scheduled one).
3. Expect the running sync and then new counts in 2 s or less.

## 7. Resources and secrets

1. Keep the TUI open on the status screen for 10 minutes with the daemon idle.
2. Read the memory and CPU of `memortex-tui` in Task Manager. Expect ≤ 50 MB and < 1 % CPU (SC-007).
3. Search the terminal output history for the token value from `api.token`. Expect no match
   (SC-005).
