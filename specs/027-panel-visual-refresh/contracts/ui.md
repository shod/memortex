# Contract: panel markup, styles and static files

Spec: FR-001…FR-045. Design: `docs/design/panel-visual.md`. Base contract:
`specs/009-panel/contracts/routes.md` and `live.md` — they stay valid. This file lists only what
the refresh adds or changes.

## Routes (additive change)

| Change | Detail |
|---|---|
| `GET /parts/{name}` | new name `side-status`: the side status block (`id="side-status"`) |
| `GET /static/*` | also serves `fonts/*.woff2` with `Content-Type: font/woff2` and `Cache-Control: max-age=86400`; other new extensions answer 404 |

No other route, method, form field, htmx target, SSE event or existing text changes. The task
updates the parts list in `specs/009-panel/contracts/routes.md`.

## Live parts (unchanged ids and triggers)

| Part id | Triggers | Note |
|---|---|---|
| `status-banner` | as before | uses the notice style |
| `side-status` | `brain:daemon`, `brain:sync.started`, `brain:sync.finished`, `brain:reload` | new |
| `summary-sources`, `summary-cards`, `summary-cost` | as before | `summary-cost` renders the tile row |
| `feed-top`, `sources-list`, `queue-counts`, `cost` | as before | new inner markup |

## Static files

| Path | Content |
|---|---|
| `/static/panel.css` | all styles; tokens on `:root` and in `@media (prefers-color-scheme: dark)` |
| `/static/fonts/IBMPlexSans-{Regular,Medium,SemiBold}-{Latin1,Cyrillic}.woff2` | 6 files |
| `/static/fonts/IBMPlexMono-{Regular,Medium}-{Latin1,Cyrillic}.woff2` | 4 files |
| `VENDOR.md`, `fonts/OFL.txt` | records and license; not served |

File names may follow the names in the pinned package; `VENDOR.md` lists the final names.

## Markup rules

- No `style` attribute, no `<style>` element, no `http://` or `https://` URL, no new `<script>`.
- Inline `<svg>` uses `viewBox`, `aria-hidden="true"`, `fill`/`stroke` = `currentColor` or `none`.
- Every page renders and every form works without JavaScript.

## CSS classes (public names for templates and tests)

| Class | Use |
|---|---|
| `.shell`, `.side`, `.main` | layout row, side menu, content column |
| `.side-nav`, `.side-status` | menu links, status block |
| `.page-head` | header row with `h1` and the header form |
| `.panel`, `.panel-head`, `.panel-body` | panel and its parts |
| `.tiles`, `.tile`, `.tile-label`, `.tile-value`, `.tile-sub` | tile grid and tile |
| `.state`, `.state-ok`, `.state-warn`, `.state-fail`, `.state-none` | state badge |
| `.type`, `.type-<name>`, `.type-unknown` | card type label |
| `.card-row`, `.card-meta`, `.card-summary` | card row; `.card-summary` clamps to 2 lines |
| `.chip` | keyword chip |
| `.notice` | notice (paused, daemon banner) |
| `.primary`, `.ghost` | button variants; `disabled` attribute for the disabled look |
| `.table-wrap` | wrapper with horizontal scroll |
| `.cols`, `.col-main`, `.col-side` | two-column wrapping row (Summary, Card) |
| `.days` | the 30-day list in two CSS columns |
| `.faint`, `.muted`, `.mono` | text helpers |
| `.setting-row`, `.changed` | setting row; `.changed` on a changed input |

## Template functions (new)

| Name | Signature | Contract |
|---|---|---|
| `cardType` | `string → CardTypeStyle` | data-model.md |
| `stateOf` | `string → StateBadge` | data-model.md mapping |
| `hhmm` | `time.Time → string` | local `15:04`, `-` for zero |
| `weekday` | `time.Time → string` | local English weekday |

Sub-templates in `layout.html`: `card-type`, `state`, `side-status`, `side-nav`.
