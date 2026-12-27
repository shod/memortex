# Research: Panel Visual Refresh

Feature: `specs/027-panel-visual-refresh/spec.md`. Design: `docs/design/panel-visual.md`.

All unknowns of the Technical Context are resolved below. Clarify (2026-11-17) took the two open
points of the design doc: vendored IBM Plex, and the label `error_fix`.

## R1. Color tokens and theme

- **Decision**: Define the 17 tokens on `:root` with the light values; repeat them with the dark
  values inside `@media (prefers-color-scheme: dark) { :root { … } }`. Keep
  `color-scheme: light dark`. Every other rule uses only `var(--token)`; no literal color outside
  the two token blocks and the nine card type rules.
- **Rationale**: FR-001, FR-002. One source of the values; a test can parse the two blocks.
- **Alternatives**: `light-dark()` function — newer, harder to test by parsing, and it needs
  `color-scheme` on each element. A theme switch — out of scope (FR-002).

## R2. Vendored IBM Plex fonts

- **Decision**: Vendor the `woff2` files of IBM Plex Sans (400, 500, 600) and IBM Plex Mono (400,
  500) from the npm packages `@ibm/plex-sans` and `@ibm/plex-mono` (exact versions and SHA-256 per
  file go to `VENDOR.md` in the task). Use the split files for the Latin-1 and the Cyrillic subsets:
  10 files, about 25 KB each. Each `@font-face` has `font-display: swap` and the `unicode-range` of
  its subset. Files live in `internal/panel/web/static/fonts/`; the license text (SIL OFL 1.1) goes
  to `VENDOR.md` and to `static/fonts/OFL.txt`.
- **Rationale**: Clarify answer. Split files keep the binary growth near 250 KB instead of about
  1 MB for the complete files. `swap` shows the system fallback at once, so a page never waits.
  The CSP `default-src 'self'` already allows fonts from the panel host; no CSP change.
- **Alternatives**: Complete files (all scripts) — four times larger. Variable fonts — IBM Plex
  Sans has a variable build, Plex Mono does not; two different setups are not worth it. System
  stacks only — rejected in clarify.
- **Fallback when the split layout differs**: if the pinned package has no Cyrillic split, use the
  complete `woff2` of the five weights and record the reason in `VENDOR.md`.

## R3. Serving the fonts

- **Decision**: Extend `staticHandler` (`internal/panel/handler.go`) to serve `.woff2` with
  `Content-Type: font/woff2` set by the handler and `Cache-Control: max-age=86400`. Other
  extensions keep the 404.
- **Rationale**: Go's built-in MIME table has no `.woff2`; the system table on Windows is not
  reliable, and the panel sends `X-Content-Type-Options: nosniff`, so a wrong type blocks the font.
- **Alternatives**: `mime.AddExtensionType` at start — global state for one handler; rejected.

## R4. Card type label

- **Decision**: A template function `cardType` returns a value with `Class` (`type-note` …),
  `Name` (the store name, FR-023) and `Glyph` (`template.HTML`, a fixed SVG from a table of nine
  constant strings). A sub-template `card-type` in `layout.html` renders
  `<span class="type type-…"><svg …>…</svg>name</span>`. An unknown type gets class
  `type-unknown`, the `note` glyph and its own name as escaped text.
- **Rationale**: FR-022, FR-024. The SVG strings are constants, never user data, so
  `template.HTML` is safe. One function and one sub-template serve every page.
- **Alternatives**: SVG sprite file with `<use href>` — one more static file and harder to color in
  some browsers; CSS `mask-image` with data URIs — fine for the CSP, but the shapes then live in CSS
  and the tests cannot see them in the golden files.

## R5. Status block in the side menu

- **Decision**: `Page` gets a `Side sideStatus` field. A new loader `views.sideStatus(ctx)` reads
  `Backend.Status` through `loadView` with the cache key `side`. The layout renders the block as the
  sub-template `side-status` with `id="side-status"`, `hx-get="/parts/side-status"`,
  `hx-trigger="brain:daemon from:body, brain:sync.started from:body, brain:sync.finished from:body,
  brain:reload from:body"` and `hx-swap="outerHTML"`. `partsHandler` adds the name `side-status`.
- **States**: Daemon: answer → ok `running`; down → fail `down`; refused → fail `error`. Sync: not
  paused → ok `running`; paused → warn `paused`; no data → none `unknown`.
- **Rationale**: FR-012. The block has the right state without JavaScript at page load, and it
  refreshes on the events of `specs/009-panel/contracts/live.md`; no new SSE event. A pause or a
  resume in the panel ends with a redirect to `/sources`, so the full page shows the new state.
- **Contract impact**: one new value `side-status` in the `/parts/{name}` list of
  `specs/009-panel/contracts/routes.md`. It is additive: no existing route, form, target, event or
  text changes. The task updates that contract line.
- **Cost**: one more local API call (`GET /status`) per full page. The summary page already makes
  it; the cache key `side` keeps the last answer for a down daemon.
- **Alternatives**: out-of-band swap inside the `status-banner` part — the banner does not listen
  to sync events, and mixing two blocks in one part makes the tests harder. A status read in each
  page view — six copies of the same call.

## R6. Meters

- **Decision**: All data bars are `<meter min="0" max="…" value="…">` with no `low`, `high` or
  `optimum`, so browsers use one fill state. CSS styles `meter`, `::-webkit-meter-bar`,
  `::-webkit-meter-optimum-value` and `::-moz-meter-bar`: 6 px high, radius 3 px, track
  `--line`, fill `--accent`. Text beside the meter carries the number (a meter is never the only
  signal).
- **Rationale**: FR-006 and the CSP. `<progress>` means "task progress" to screen readers.
- **Alternatives**: width classes in 5 % steps — ugly markup and rounding; rejected.

## R7. Search score meter maximum

- **Decision**: The search view gets `TopScore`: the largest score of the hits on this page. The
  meter uses `max = TopScore` when it is above 0, else `max = 1`. The "More results" part computes
  its own `TopScore` for its page.
- **Rationale**: FR-032 and the edge case "all scores zero".

## R8. Feed time and weekday

- **Decision**: Template functions `hhmm` (local `15:04`, `-` for the zero time) and `weekday`
  (local English weekday name). The day panel title uses the existing day label for the date.
- **Rationale**: FR-033; same local zone as `formatDate`.

## R9. Setting groups and the changed flag

- **Decision**: The panel keeps a fixed table `settingGroups` (order and keys):
  - LLM: `llm.provider`, `llm.model`, `llm.timeout_s`, `llm.max_card_chars`;
  - Cost and limits: `llm.price_in_usd_per_mtok`, `llm.price_out_usd_per_mtok`,
    `budget.daily_cards`, `budget.daily_usd`, `contradict.daily_usd`;
  - Search: `search.top_k`, `search.half_life_days`;
  - Sessions and cards: `cc.idle_minutes`, `cc.min_user_turns`, `cc.min_chars`,
    `cc.run_min_tool_calls`, `cc.run_min_minutes`, `contradict.max_pairs`.
  A key that is not in the table goes to a last group "Other", so a new daemon setting is never
  hidden (principle IX). `settingField` gets `Changed bool`; the page gets `ChangedCount`.
- **Changed rule**: compare the shown value with the default after normalizing by type: `int` and
  `float` by parsed number, `bool` by value, `enum` and `text` by exact string.
- **Range**: a `text` field shows no range (the daemon sends `min`/`max` as a length limit; the
  form keeps them for validation, the page does not print "Range").
- **Rationale**: FR-037…FR-039, FR-045. The daemon setting DTO has no group; the panel owns the
  layout. The panel may not import `internal/queue` (architecture layers), so it uses the literal
  keys; a test checks that every key of the daemon setting table (`internal/api/settings.go`) has a
  group, so a renamed key fails the test instead of landing in "Other". The test sits where
  `.go-arch-lint.yml` allows the import (for example an external test package); if no place
  allows it, the panel fixture `testdata/api` carries the full key list and the test checks that.
- **Alternatives**: a `group` field in the API — a daemon change for a pure layout matter;
  rejected.

## R10. No inline style and no other host

- **Decision**: A test renders all seven pages and all parts with fixtures and fails on
  `style=`, `<style`, `http://`, `https://` (except the `xmlns` of inline SVG, which the panel
  does not need: inline SVG in HTML needs no `xmlns`) and on `src`/`href` values that do not start
  with `/`, `#` or `?`.
- **Rationale**: FR-003, FR-004, FR-043, SC-001.

## R11. Contrast check

- **Decision**: A Go test parses the two token blocks and the type color rules of `panel.css`,
  computes the WCAG contrast ratio, and checks: text tokens (`--text`, `--muted`, `--faint`,
  `--accent`, `--ok`, `--warn`, `--fail`) ≥ 4.5 on `--bg`, `--surf`, `--raised`; `--on-accent` on
  `--accent` ≥ 4.5; type colors ≥ 4.5 on `--surf`; in both themes.
- **Rationale**: SC-002 becomes an automated check instead of a manual one.

## R12. Layout and narrow windows

- **Decision**: Shell as in the design: a wrapping flex row (menu `flex: 1 1 208px`, main
  `flex: 999 1 560px`, `min-width: 0`). Tables sit in `.table-wrap` with `overflow-x: auto`.
  Long words wrap with `overflow-wrap: anywhere` on titles and summaries; the summary clamp is
  `display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden`.
- **Rationale**: FR-014, FR-025, SC-006. `-webkit-line-clamp` works in current Chrome, Edge and
  Firefox.

## R13. Golden files and no-JS

- **Decision**: Regenerate `internal/panel/testdata/*.golden` with `go test ./internal/panel
  -update` after each page task, and review the diff. `nojs_test.go` stays; it gains a check that
  the side status block is present with a state on a full page.
- **Rationale**: FR-041, FR-042.

## R14. Dependencies

- **Decision**: No new Go module. New static files: 10 `woff2` files and `OFL.txt`. Binary growth
  about 250 KB.
- **Rationale**: Principle VIII.
