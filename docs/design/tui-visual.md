# memortex: TUI visual design (memortex-tui)

Date: 2026-11-16

Visual design for the four `memortex-tui` screens: Search, Recent, Card and Status. It changes only the
look: colors, glyphs, the frame, layout of the body and the help line. Screens, keys, messages and
connection states stay as in `specs/014-tui/contracts/cli.md`; only its "Screen layout" example
changes to the new frame and tab style.

Design canvas (owner only): <https://claude.ai/artifact/EnkgNuQH4FTia1nZ2m9nDs>, row "Final".

## Principles

- One rounded frame per screen (`╭╮╰╯`). No inner vertical dividers: two columns side by side break
  when a cell holds a wide or ambiguous-width glyph (see "Width rules").
- Hierarchy comes from color and weight, not from extra boxes.
- The terminal background is never painted. Only the selected row, chips and the active tab get a
  background.
- Unicode box and geometric glyphs only. No Nerd Font glyphs, no emoji.
- 80×24 is the minimum size (contract `cli.md`, "Screen layout").

## Color roles

Each role has three values. The renderer picks one by the terminal color profile (`colorprofile`):
truecolor, xterm-256 or ANSI-16. The no-color mode (golden tests) keeps every style empty, as now.

| Role | Use | Truecolor | 256 | 16 |
|---|---|---|---|---|
| `fg` | body text, values | `#D5D8DF` | 253 | default fg |
| `dim` | labels, hints, dates, secondary text | `#7C8294` | 245 | 8 |
| `line` | frame, section rules, empty meter cells | `#3B4150` | 238 | 8 |
| `accent` | active tab bg, focus, section titles, `▌`, meters, scrollbar thumb | `#7AA2F7` | 111 | 12 |
| `onAccent` | text on the active tab | `#16181D` | 234 | 0 |
| `selBg` | background of the selected row | `#26304A` | 236 | reverse video |
| `selDim` | `dim` text inside the selected row | `#A9B0C2` | 249 | 7 |
| `chipBg` | chips: filters, keywords | `#222734` | 235 | no bg |
| `ok` | running, connected, no failures | `#9ECE6A` | 149 | 2 |
| `warn` | paused, warnings, `decision` type, pinned | `#E0AF68` | 179 | 3 |
| `bad` | errors, failed, `fix` type | `#F7768E` | 210 | 9 |
| `project` | project names | `#BB9AF7` | 141 | 5 |
| `path` | file paths, commands, `note` type | `#7DCFFF` | 117 | 6 |

`dim` on the terminal background has a contrast of about 4.6:1. Inside the selected row `dim`
becomes `selDim`, so labels stay readable on `selBg`.

## Glyphs

| Glyph | Meaning |
|---|---|
| `╭─╮ ╰─╯ │` | screen frame; inner query box on Search |
| `┃` | scrollbar thumb on the right frame edge (Card); the track is `│` |
| `▌` | selected row marker, `accent` |
| `◆` `○` `▲` `▣` `◈` `△` `◎` `►` `◉` | card type, see "Card types" |
| `●` `◇` | state: on / ok, paused |
| `▲` | warning line marker (`warn`) |
| `▮▯` | search score meter, 5 cells |
| `■□` | importance (5 cells); queue counts on Status |
| `╌` | date group rule on Recent |
| `─` | section rule after a section title |
| `▏` | text cursor in the query field |
| `▾` | chip that opens a choice (project, type) |

The connection states of the contract keep their glyphs: `● connected` (`ok`), `◌ connecting…`
(`dim`), `✕ …` (`bad`).

### Card types

Every card type of the store has its own glyph. The ASCII glyph replaces it in ASCII mode.

| Type | Glyph | ASCII | Color |
|---|---|---|---|
| decision | `◆` | `*` | `warn` |
| note | `○` | `o` | `path` |
| error_fix | `▲` | `!` | `bad` |
| task | `▣` | `+` | `accent` |
| howto | `◈` | `?` | `path` |
| idea | `△` | `~` | `warn` |
| person | `◎` | `@` | `project` |
| run | `►` | `=` | `ok` |
| outcome | `◉` | `v` | `ok` |

An unknown type shows its name only, in `fg`. The type column is 11 cells wide, so
`▲ error_fix` fits.

## Shared parts

- **Top line**: `╭─ memortex-tui` (`accent`, bold), then the tabs. The active tab is `1 Search`, padded with one space on each side, with
  `accent` bg and `onAccent` bold text; inactive tabs are `dim`. The rest of the line is `─` in
  `line`; the connection state sits on the right.
- **Help line**: `╰─` then hints separated by two spaces: key in `fg` bold, label in `dim`. An
  optional position (`1/20`, `top · 60%`) sits on the right in `dim`.
- **Section title**: title in `accent` bold, then `─` in `line` to the frame. A warning section uses
  `warn` and a count chip.
- **List row**: two-cell gutter (`▌` and a space when selected), title, then fixed columns. The selected row
  has `selBg` across the full inner width and a bold title.

## Screens

The mockups below are plain text, as the golden files show them without color. Sample data is
illustrative; golden files keep the data from `internal/tui/testdata`.

### Search

```text
╭─ memortex-tui  1 Search  2 Recent  3 Status  ───── ● connected 127.0.0.1:47821 ─╮
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ / sqlite▏                                                     8 results  │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│  project: all ▾   type: all ▾                                  p / t filter  │
│                                                                              │
│    TITLE                        PROJECT    TYPE        DATE       SCORE      │
│ ▌ Choose SQLite FTS5 ranking   alpha      ◆ decision  2026-11-06 ▮▮▮▮▯ 0.90  │
│   WAL busy error on writes     memortex ▲ error_fix 2026-11-05 ▮▮▮▮▯ 0.84  │
│   bm25 weights: title vs body  memortex ◆ decision  2026-11-04 ▮▮▮▮▯ 0.77  │
│   FTS5 trigram tokenizer trial alpha      ○ note      2026-11-03 ▮▮▮▯▯ 0.69  │
│   Migrate cards schema to v3   memortex ◆ decision  2026-11-02 ▮▮▮▯▯ 0.58  │
│   Vacuum schedule for cards.db memortex ○ note      2026-10-30 ▮▮▯▯▯ 0.44  │
│   Backup before migration      alpha      ○ note      2026-10-29 ▮▮▯▯▯ 0.31  │
│   Index jsonl line offsets     memortex ○ note      2026-10-28 ▮▯▯▯▯ 0.22  │
│                                                                              │
│    + 12 more                                                                 │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
╰─ enter search  tab list  + more  ? help  ctrl+c quit ───────────────── 1/20 ─╯
```

- The query box border is `accent` while the field has focus, `line` otherwise.
- `8 results` and the `+ 12 more` line are `dim`; `+` is `fg` bold.
- Column header (`TITLE … SCORE`) is `dim`. Score: meter in `accent`/`line`, number in `dim`.

### Recent

```text
╭─ memortex-tui  1 Search  2 Recent  3 Status  ───── ● connected 127.0.0.1:47821 ─╮
│ project  all projects ▾                                              6 cards │
│                                                                              │
│   today ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌ │
│ ▌ Fix WAL busy error                   memortex   ▲ error_fix        11:30 │
│   Plan the TUI feed                    memortex   ○ note             09:15 │
│   yesterday ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌ │
│   Review the redact package            memortex   ○ note             16:00 │
│   Choose SQLite FTS5 ranking           alpha        ◆ decision         10:45 │
│   Fri 6 Nov ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌ │
│   Write the first spec                 alpha        ○ note             15:20 │
│   Set up the repository                —            ○ note             09:05 │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
╰─ ↑↓ move  enter open  p project  ? help  q quit ─────────────────────── 1/6 ─╯
```

- The project filter is a chip; `6 cards` and `1/6` are `dim`.
- Date groups: label in `dim` bold, rule `╌` in `line`.
- A card with no project shows `—` in `dim`.

### Card

```text
╭─ memortex-tui  1 Search  2 Recent  3 Status  ───── ● connected 127.0.0.1:47821 ─╮
│ Use SQLite FTS5 for card search                                   ◆ pinned   ┃
│ ◆ decision · memortex · 2026-11-06 · importance ■■■■□                      ┃
│                                                                              ┃
│ Summary ──────────────────────────────────────────────────────────────────── ┃
│ Cards live in SQLite with an FTS5 index over title, summary and              ┃
│ keywords; bm25 ranking weights the title three times higher.                 ┃
│                                                                              ┃
│ Atoms ────────────────────────────────────────────────────────────────────── ┃
│   command      go test ./...                                                 ┃
│   decision     use SQLite FTS5                                               ┃
│   keywords      sqlite   search   fts5                                       ┃
│   entities     SQLite tool  ·  Alex person                                   ┃
│                                                                              ┃
│ Related tab ──────────────────────────────────────────────────────────────── │
│ ▌ Choose SQLite FTS5 ranking  ◆ decision  alpha       2026-11-06             │
│   WAL busy error on writes    ▲ error_fix memortex  2026-11-05             │
│                                                                              │
│ Source ───────────────────────────────────────────────────────────────────── │
│   from         claude-code · session · Work session                          │
│   file         C:/work/proj/session.jsonl:42                                 │
│   id           ext-abc-123                                                   │
│                                                                              │
╰─ ↑↓ scroll  tab related  enter open  esc back  ? help ─────────── top · 60% ─╯
```

- Title in `fg` bold; `◆ pinned` in `warn` on the right.
- Meta line: type glyph and name in the type color, separators `·` and labels in `dim`, importance
  in `accent`/`line`.
- Atom and source labels are `dim` in a fixed 13-cell column; commands and paths are `path`.
- Keywords are chips (`chipBg`, one space of padding on each side).
- The right frame edge is the scrollbar: `┃` in `accent` for the visible part, `│` in `line` for
  the rest. The help line shows `top`, `NN%` or `end`.

### Status

```text
╭─ memortex-tui  1 Search  2 Recent  3 Status  ───── ● connected 127.0.0.1:47821 ─╮
│ ● running   v0.3.1   up since 2026-11-08 09:30              updated 0 s ago  │
│                                                                              │
│ Pipeline ─────────────────────────────────────────────────────────────────── │
│   cards          128                                                         │
│   queue          ■■■■■ 5 pending   ■■ 2 processing   ■ 1 failed              │
│   carder         ◇ paused · budget — resumes 2026-11-09 00:00                │
│   paused         no                                                          │
│                                                                              │
│ Interfaces ───────────────────────────────────────────────────────────────── │
│   api            ● on  127.0.0.1:47821                                       │
│   mcp            ● 0 failures in 24 h                                        │
│                                                                              │
│ Warnings 1 ───────────────────────────────────────────────────────────────── │
│   ▲ claude format: unknown line type seen                                    │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
│                                                                              │
╰─ 1 search  2 recent  3 status  i info  ? help  q quit ───────────────────────╯
```

- First line: `● running` in `ok` bold, version and start time in `dim`, `updated … ago` on the
  right.
- Queue: `■` per item, at most 5 per group: pending `warn`, processing `accent`, failed `bad`.
- Carder paused: `◇ paused` in `warn`, reason in `fg`, resume time in `dim`.
- MCP failures above zero: `● N failures` in `bad` bold, then `last: <tool> at <time> — <error>`,
  cut to the frame width.

## Width rules

- Measure every string with `lipgloss.Width` or `ansi.StringWidth`, never `len`.
- Cut every body line to the inner frame width (78 at 80 columns) with `ansi.Truncate` and `…`.
  The right frame edge must stay in the last column on every line.
- Wide characters in user data (emoji, CJK) take two cells; padding and truncation must count them.
- `◆ ○ ● ■ □ ▲` and the other card type glyphs have East Asian Ambiguous width. Most terminals draw them in one cell, but a CJK
  locale or some fonts use two. Keep them out of fixed-width columns where a shift would break the
  layout, or fall back to ASCII (`*`, `o`, `#`) when the width check fails.
- Add a golden test with an emoji and a CJK title in a list row and in the card title.

## Spec Kit input

Input for `/speckit-specify`:

«Visual refresh of memortex-tui by docs/design/tui-visual.md: color roles with truecolor, xterm-256 and
ANSI-16 values chosen by the terminal color profile; a rounded frame; the active tab as a filled
label; the selected row with a background and a ▌ marker; card type glyphs; a score meter on
Search; date group rules on Recent; section titles and a scrollbar on the right frame edge on Card;
queue meters and colored states on Status; the help line as key plus label. Screens, keys, messages
and connection states stay as in specs/014-tui/contracts/cli.md; its Screen layout example is updated
to the new frame. Every body line is cut to the
frame width with display-width measurement, so wide and ambiguous-width characters never shift the
frame. The no-color mode stays plain text for golden tests; golden files are regenerated and a new
golden test covers emoji and CJK titles. Covers FR-75.»
