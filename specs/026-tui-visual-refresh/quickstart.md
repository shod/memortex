# Quickstart: validate the TUI visual refresh

## Prerequisites

- Toolchain from `mise install`.
- For the manual check: a running daemon (`memortex run`) with some cards.

## Automated checks

1. Run the TUI tests:
   `mise exec -- go test ./internal/tui/...`
   Expected: all pass, including the golden tests, the width tests and the theme tests.
2. Run all quality gates:
   `mise run check`
   Expected: exit code 0.

To regenerate golden files after an intended layout change:

1. Run `mise exec -- go test ./internal/tui/ -run Golden -update`.
2. Review every changed `internal/tui/testdata/*.golden` against `docs/design/tui-visual.md`.

## Manual check

1. Build the TUI: `mise exec -- go build -o bin/memortex-tui.exe ./cmd/memortex-tui`.
2. Open Windows Terminal at 80×24 and run `bin/memortex-tui.exe`.
3. Visit Search, Recent, a Card and Status. Compare each with the mockups in
   `docs/design/tui-visual.md`.
4. Resize the window to 120×40. Check that the right frame edge stays in the last column.
5. Run `$env:MEMORTEX_TUI_ASCII="1"; bin/memortex-tui.exe`. Check the ASCII glyphs.
6. Run `$env:NO_COLOR="1"; bin/memortex-tui.exe`. Check that the screens show no color.
7. Run the TUI in the old console (`conhost.exe`). Check that the selected row uses reverse video.

Expected results: rules of `contracts/ui-visual.md`; keys and messages as in
`specs/014-tui/contracts/cli.md`.
