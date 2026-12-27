# Contract: Panel and TUI

## Panel page `/quality`

- Nav item "Quality" after "Feed". Reads only `GET /quality` through `internal/apiclient`.
- Filters: project (select from `GET /projects`) and namespace, kept in the URL query
  (`/quality?project=memortex`).
- Header line: "Built <relative time>" or "Not built yet", and a "Rebuild now" button
  (`POST /quality/rebuild` through the panel route `POST /quality/rebuild`, then a reload of the parts).
- Tiles: Total, Thin (count and %), Duplicate groups, Unused (older than N days), Marked wrong.
- Table "By origin": rows `llm`, `own`, `imported`; columns total, thin, in duplicates, unused, wrong.
- List "Worst cards": title (link to `/cards/{id}`), project, type chip, date, reason chips
  (`wrong`, `thin`, `unused`).
- List "Duplicate groups": per group the score and its cards side by side (title link, project, type,
  date); a `supersedes` link from feature 023 is shown as a small note.
- Empty database: "No cards yet." Daemon down: the usual unavailable state.
- Live: parts reload on `brain:quality.built`, `brain:feedback.recorded` and `brain:reload`.
- Visual rules follow `docs/design/panel-visual.md` (tokens, type colors, tiles); no JS beyond htmx.

## Panel card page `/cards/{id}` (delta)

- A "Feedback" block: counts `useful N · wrong M`; a warning chip "Marked wrong" when
  `marked_wrong`.
- A form: reason field (optional, max length from settings), buttons "Useful" and "Wrong". It posts
  to the panel route `POST /cards/{id}/feedback`; the panel calls `POST /feedback` with
  `source=user`, `client=panel`, then re-renders the block. A validation error shows inline.

## Panel search, feed and summary rows (delta)

A card row with `marked_wrong` shows a small "wrong" chip.

## TUI status screen (delta)

A new row `quality` after `mcp`, with the same text as the CLI status line. Card view shows the
`Marked wrong by feedback …` line for a marked card. The TUI has no feedback form in this feature.
