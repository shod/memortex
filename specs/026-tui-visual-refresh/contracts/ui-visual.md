# Contract: memortex-tui visual rules

Source of the look: `docs/design/tui-visual.md` ("Color roles", "Glyphs", "Shared parts",
"Screens", "Width rules"). This contract lists the checkable rules; the design doc holds the
mockups. Behavior and texts: `specs/014-tui/contracts/cli.md` (unchanged except "Screen layout").

## Color roles (values per profile)

The table in `docs/design/tui-visual.md` "Color roles" is normative: 13 roles × 3 profiles.
Special cases:

| Role | ANSI-16 rule |
|---|---|
| `fg` | no color (terminal default foreground) |
| `selBg` | reverse video instead of a background |
| `chipBg` | no background |

No color profile (`Ascii`, `NoTTY`, or `NO_COLOR` set): no escape sequences at all.

## Line rules (all screens)

| # | Rule |
|---|---|
| L1 | Every output line has display width = window width. |
| L2 | Line 1 starts with `╭─ memortex-tui` (or `╭─` when the title does not fit, contract order) and ends with `─╮`. |
| L3 | The last line starts with `╰─` and ends with `─╯`. |
| L4 | Body lines start with `│` and end with `│` or `┃` (Card scrollbar). |
| L5 | Active tab text is ` N Name ` (one space each side); no `[` `]`. |
| L6 | Help hints are `key label`, separated by two spaces; no `·` separators. |
| L7 | A list row starts with one margin space, then `▌` and a space (selected) or two spaces. |
| L8 | A cut text ends with `…`; a wide character is never split. |
| L9 | Connection state texts are those of `cli.md`, unchanged. |

## Screen rules

| Screen | Rule |
|---|---|
| Search | Query in an inner rounded box; count `N results` right-aligned in the box. Chips `project: <v> ▾` and `type: <v> ▾`; hint `p / t filter` right-aligned. Header `TITLE PROJECT TYPE DATE SCORE`. Row: title, project, type glyph + name, date, meter (5 cells) + score `0.00`. `+ N more` line when more results exist. |
| Recent | Header line: `project` + chip, `N cards` right-aligned. Day heading: label + space + `╌` to the edge. Row: title, project (or `—`), type glyph + name, time `HH:MM`. |
| Card | Line 1: title, `◆ pinned` right-aligned when pinned. Line 2: type glyph + name `·` project `·` date `·` `importance` + meter. Sections: Summary, Atoms, Related, Source; label column 13 cells. Right frame edge is the scrollbar. Help line position: `top`, `NN%`, `end`, or none when the card fits. |
| Status | Line 1: `● running` (or the state), version, `up since <time>`, `updated N s ago` right-aligned. Sections: Pipeline (cards, queue, carder, paused, syncing), Interfaces (api, mcp, exchange), Warnings N (or Info when `i` is on). |

## Glyph modes

Unicode set and ASCII set: `data-model.md` "Glyph set". ASCII mode: `MEMORTEX_TUI_ASCII=1`, or a
locale that starts with `zh`, `ja`, `ko` in `LC_ALL`, `LC_CTYPE`, `LANG` (first non-empty).
