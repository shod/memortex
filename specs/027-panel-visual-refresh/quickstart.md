# Quickstart: validate the panel visual refresh

## Prerequisites

1. Run `mise install`.
2. Run `mise run build`.

## Automated checks

1. Run `mise exec -- go test ./internal/panel -p 1`. All tests pass, golden files included.
2. Run `mise run check`. All gates pass.

The tests cover: no inline style and no other host on every page (contracts/ui.md "Markup
rules"), token contrast (research R11), the card type labels, the state mapping, the changed flag
and count, `hhmm`, the score meter maximum, the font MIME type and the setting group table.

## Golden files

1. Run `mise exec -- go test ./internal/panel -update`.
2. Review the diff of `internal/panel/testdata/*.golden` against the mockups in
   `docs/design/panel-visual/`.
3. Run the tests again without `-update`. They pass.

## Manual check (both themes)

1. Start the daemon: `memortex run`.
2. Open the panel from the tray, or run `memortex-panel`.
3. Set the system theme to dark. Open all seven pages. Compare each page with its mockup.
4. Set the system theme to light. Open Summary and compare it with `summary-light.html`.
5. In the browser developer tools, check the Network tab: every font loads from the panel host
   with the type `font/woff2`.
6. Make the window 360 px wide. Every page shows without horizontal page scrolling; only tables
   scroll inside their frame.
7. Turn off JavaScript in the browser. Open every page and save the Settings form once. All pages
   work; the side status block shows the state of the page load.
8. Pause syncing on Sources. The status block shows `Sync` `paused`; Summary shows the notice.
9. Stop the daemon. Within a few seconds the status block shows `Daemon` `down` and the banner
   shows the notice with a fail dot.
