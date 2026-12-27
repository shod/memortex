# Research: Terminal Interface (memortex-tui)

Each item: Decision, Rationale, Alternatives considered. IDs R1…R12 are referenced from `plan.md`,
`data-model.md` and `contracts/`.

## R1. Terminal library

- **Decision**: Bubble Tea v2 (`charm.land/bubbletea/v2` v2.1.1), Bubbles v2
  (`charm.land/bubbles/v2` v2.2.1: `textinput`, `viewport`, `key`, `help`, `spinner`) and Lip Gloss
  v2 (`charm.land/lipgloss/v2` v2.0.6). All MIT license, maintained by Charm, frequent releases.
- **Rationale**: The choice is fixed in `docs/design/tui-decision.md` (Elm model, `Update` is a pure
  function that tests call without a terminal, FR-061). A probe on 2026-11-08 built a program with
  `textinput`, `viewport` and `lipgloss` with `CGO_ENABLED=0` for `GOOS=windows` and `GOOS=linux`
  with Go 1.27.3 (NFR-04, FR-060). The v2 line is the current major; v1 (`github.com/charmbracelet/
  bubbletea` v1.3.10) gets only fixes. The import path is the vanity domain `charm.land/...`, as the
  v2 README says.
- **Transitive modules** (15): `charmbracelet/ultraviolet` (pseudo-version), `x/ansi`, `x/term`,
  `x/termios`, `x/windows`, `colorprofile`, `clipperhouse/displaywidth`, `clipperhouse/uax29`,
  `mattn/go-runewidth`, `rivo/uniseg`, `muesli/cancelreader`, `xo/terminfo`,
  `lucasb-eyer/go-colorful`, `atotto/clipboard` (pulled by `textinput`), plus `golang.org/x/sys` and
  `golang.org/x/sync`, which the project already has. `govulncheck` in `mise run check` covers them.
- **Alternatives**: `rivo/tview` (callbacks, hard to test without a terminal); `gocui`/`termui`
  (few widgets, little activity); Bubble Tea v1 (old major, a later move to v2 costs a rewrite of
  every `View`).

## R2. Test approach without a terminal

- **Decision**: Test `Update` directly. A test builds the root model with a fake backend, sends
  messages (`tea.KeyPressMsg`, `tea.WindowSizeMsg`, answer messages), runs the returned `tea.Cmd`
  synchronously with a small helper, and feeds the result back. A few `View` golden files at 80×24
  with the color profile set to "no color" check the layout (`internal/tui/testdata/*.golden`).
  The backend adapter over `apiclient` has its own tests against an `httptest.Server`.
- **Rationale**: FR-061 and SC-006 ask for all acceptance scenarios as tests without a real
  terminal. Driving `Update` needs no extra module.
- **Alternatives**: `charmbracelet/x/exp/teatest` (no tagged releases, an experimental module; it
  runs a real program loop with timing, so tests get slower and flaky on Windows CI).

## R3. Package layout and architecture rules

- **Decision**: New component `tui` (`internal/tui/**`) that may depend on `apiclient` and
  `apiproto` (plus the common `config` and `version`). `cmd/memortex-tui/main.go` only calls
  `tui.Main(args, stdout, stderr, getenv)`. `.go-arch-lint.yml`: add the `tui` component and let
  `cmd` depend on `[app, tui]`.
- **Rationale**: `docs/design/tui-decision.md` step 3: the TUI depends only on the API client, not
  on `store` (FR-002, FR-076, NFR-05). After the clarification (spec FR-055) `tui` also does not
  depend on `redact`. `cmd` stays a thin entry point, as for `memortex`.
- **Alternatives**: put the TUI in `internal/app` (it would pull the whole daemon, the store and the
  SQLite driver into `memortex-tui`, and break FR-002); let `cmd/memortex-tui` hold the model (too much
  logic in `cmd`, which has no test layer today).

## R4. Backend seam

- **Decision**: `internal/tui` defines a small `Backend` interface with the calls the screens need:
  `Status`, `Search`, `Cards`, `Card`, `Events`, and `Rediscover`. The production type wraps
  `apiclient.Discover` + `apiclient.New`. Tests use a fake.
- **Rationale**: Two real users (the program and the tests, FR-061), so the interface is allowed by
  constitution VIII. `Rediscover` covers FR-006: after `ErrUnauthorized` or `ErrNotRunning`, the next
  retry reads `run.json` and `api.token` again.
- **Alternatives**: call `*apiclient.Client` directly (the tests then need an HTTP server for every
  `Update` test); an interface per screen (no second use).

## R5. Connection state machine and retry

- **Decision**: States `connecting`, `connected`, `not_running`, `refused`, `error`. On a failed
  call the TUI schedules a retry with `tea.Tick`: 1 s, 2 s, 4 s, 8 s, 15 s, then 15 s, with the next
  retry time on screen. The `r` key retries at once. Every retry calls `Rediscover` and then
  `Status`. Success resets the interval and opens the event stream. The data on screen stays and
  gets a "stale" mark (FR-008).
- **Rationale**: FR-004…FR-008, SC-003: the sum of the first intervals is 15 s, so a daemon that
  starts at any moment is found in ≤ 15 s plus one status call, inside the 20 s target.
- **Alternatives**: a fixed 1 s retry (busy loop for hours when the daemon is off); retry only on a
  key (spec asks for automatic retry).

## R6. Event stream handling

- **Decision**: After `Status` succeeds, the TUI opens one `Events` stream. A `tea.Cmd` waits for
  the next item of `Stream.C()` and returns it as a message; `Update` re-arms the wait after each
  event. When the channel closes, `Stream.Err()` decides: daemon gone → reconnect (R5); other error
  → read `/status` and open a new stream (FR-040). A `dropped` event marks the status and the open
  feed as dirty and reloads them. Unknown names are ignored (FR-041).
- **Reopen backoff**: a stream that lived less than 5 s and delivered no event is reopened after the
  R5 interval for the n-th quick close in a row (1, 2, 4, 8, 15 s); an event, a stream that lived
  5 s or more, or a lost connection resets the count. This stops a tight loop when the daemon
  closes every new stream at once.
- **Status refresh**: events that change the status (`sync.*`, `segment.queued`, `card.created`,
  `budget.exhausted`, `*.warning`) set a "status dirty" flag; one `/status` call runs at most every
  500 ms while the flag is set. This keeps SC-002 (≤ 2 s) and avoids one request per event.
- **Feed**: `card.created` carries `card_id`, `title`, `project`, `type` and `time`; the TUI builds a
  short card from it and puts it at the top of the feed if it matches the project filter (FR-022).
  The summary is empty until the user opens the card.
- **Alternatives**: poll `/status` every second (spec SC-002 can pass, but it wastes CPU and
  ignores the event stream that feature 007 built for this).

## R7. Stale answers and request order

- **Decision**: Each search and each feed load carries a sequence number. `Update` drops an answer
  whose number is lower than the latest request of that kind (FR-011). Search runs only on Enter.
- **Rationale**: Simple, testable, no cancellation race. The `context` of a dropped request is
  canceled too, so the HTTP call stops.

## R8. Project and type filters

- **Decision**: Type filter: a fixed list from `docs/design/card.schema.json` (`note`, `decision`,
  `task`, `error_fix`, `howto`, `person`, `idea`, `run`) plus "all types". Project filter: a list
  that the TUI builds from project slugs it has seen: the first `/cards` page (limit 100) after
  connect, search hits and feed pages; plus "all projects". Projects are sorted by name. A key on
  the search screen and on the feed opens a small picker.
- **Rationale**: The local API has no project list endpoint, and the spec forbids new endpoints in
  this feature. The 100 newest cards cover the active projects in practice; any project that a later
  answer shows joins the list.
- **Alternatives**: add `/projects` to the API (changes feature 007; can come later without TUI
  changes, because the picker reads one list); free text entry (typos give empty results without a
  hint).

## R9. Recent feed and day grouping

- **Decision**: The feed uses `/cards` (newest first, page size 50, cursor). The TUI groups cards by
  the local calendar day of `Date` (`time.Local`; the model takes a location for tests). Day heading
  format: `2026-11-08 (Sun)`, plus "today" and "yesterday". When the selection reaches the last
  loaded card and `NextCursor` is not empty, the TUI loads the next page.
- **Rationale**: FR-020, FR-021. `/cards` is the API form of the MCP `recent` tool.

## R10. Text safety and layout

- **Decision**: One function `sanitize` removes C0 and C1 control characters and the ESC character
  from every API text before it reaches a `View` (keeps `\n`, turns `\t` into spaces). Text wraps
  with Lip Gloss width rules, which count wide runes (Cyrillic, CJK, emoji) right. Minimum window:
  80×24; below it the view is only the "window too small" message (FR-053, FR-054).
- **Rationale**: Card text comes from Claude Code sessions and may hold escape sequences that could
  change the terminal. Masking of secrets is already done in the database (spec FR-055, clarified).

## R11. Logging and secrets

- **Decision**: `memortex-tui` writes no log file and no file at all. Errors go only to the screen.
  Before the program starts, a fatal setup error (bad flag) goes to stderr. Error texts come from
  `apiclient`, which never puts the token in an error; the TUI does not print `Endpoint.Token`
  anywhere. A test scans all `View` outputs of the acceptance tests for the test token (SC-005).
- **Rationale**: FR-007, FR-056; constitution II.

## R12. Build and command line

- **Decision**: `mise run build` already builds `./cmd/...`, so `bin/memortex-tui(.exe)` comes for
  free. `build:cross` gets two more tasks: `build:cross:tui:windows` and `build:cross:tui:linux`.
  Command line: `memortex-tui [--config PATH] [--data-dir PATH] [--version]`, the same override flags
  and environment variables as `memortex` (`config.Overrides`, FR-003).
- **Rationale**: NFR-04, FR-060, FR-062. `mise run check` depends on `build:cross`, so CI proves the
  CGO-free build on every change.
