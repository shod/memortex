# Quickstart: validate the panel (memortex-panel)

Spec: [spec.md](spec.md) · Contracts: [contracts/](contracts/) · Data model: [data-model.md](data-model.md)

## Prerequisites

1. Complete feature 008 first (the tray and `platform.StartDetached`).
2. Run `mise install` and `mise run setup` once.
3. Use Windows 11 with Edge, Chrome or Firefox for the manual checks.
4. Use a test profile: `$env:MEMORTEX_DATA_DIR = "$env:TEMP\memortex-panel-test"`.

## 1. Automated checks

1. Run `mise run check`. It must pass.
2. Run `mise run test`. The tests of `internal/panel`, `internal/config` and `internal/platform`
   must pass.
3. Run `mise run build:cross`. The panel must build for Windows and Linux with `CGO_ENABLED=0`.

Expected: the acceptance scenarios of US1–US5 run as tests without a real browser (SC-006).

## 2. Open from the tray (User Story 1)

1. Run `mise run build`. Start `bin\memortex.exe run` and `bin\memortex-tray.exe`.
2. Choose "Open interface" in the tray. Expected: the browser shows the summary page in 3 s or less
   (SC-001), without a password prompt; the address bar has no login code.
3. Copy the first login address from the browser history and open it again. Expected: "This link
   is no longer valid".
4. Open `http://127.0.0.1:47822/` in a private window. Expected: the "open from tray" page, no data.
5. Choose "Sync now" in the tray. Expected: the summary shows the sync result without a reload.

## 3. Search and card (User Story 2)

1. Search a known topic with a project and type filter. Expected: scored results; the address keeps
   the filters; reload shows the same page.
2. Open a card, open a related card, press Back. Expected: the previous card.
3. Open `/cards/999999999`. Expected: "Card not found".

## 4. Feed (User Story 3)

1. Open the feed, choose a project, load older cards. Expected: day headings in local time.

## 5. Sources, queue and cost (User Story 4)

1. Press "Sync now" for one source. Expected: "syncing", then the result.
2. Press "Pause". Expected: "Paused", "Resume" button, sync buttons disabled. Press "Resume".
3. Open queue and cost. Expected: counts, failed segments, 30 days of spend.

## 6. Settings (User Story 5)

1. Change `budget.daily_usd` and `search.top_k`; save. Expected: "Saved".
2. Enter `search.top_k = 999`; save. Expected: the message under the field; nothing stored.

## 7. Daemon down and safety

1. Stop the daemon with an open page. Expected: the banner and old data marked "possibly old";
   start the daemon; the page recovers in 20 s or less.
2. Search the browser page source, the cookies and `logs\memortex-panel.log` for the API token.
   Expected: 0 matches (SC-004).
3. Disable JavaScript in the browser and repeat §3. Expected: pages and forms work with full loads.

## 8. Cleanup

1. Stop the daemon, the tray and the panel (wait 60 min or stop `serve` with Ctrl+C when you ran it
   in a terminal; or end the process).
2. Remove `$env:TEMP\memortex-panel-test` and the variable `MEMORTEX_DATA_DIR`.
