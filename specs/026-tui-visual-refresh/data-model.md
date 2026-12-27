# Data Model: TUI Visual Refresh

No stored data changes. The entities below are in-memory types of `internal/tui`.

## Role

A named use of color. Fixed set of 13: `fg`, `dim`, `line`, `accent`, `onAccent`, `selBg`,
`selDim`, `chipBg`, `ok`, `warn`, `bad`, `project`, `path`. Values: `contracts/ui-visual.md`.

## Theme

| Field | Meaning |
|---|---|
| `profile` | `colorprofile.Profile`: TrueColor, ANSI256, ANSI, Ascii/NoTTY |
| one style per role | foreground style of the role |
| derived styles | `tabActive` (accent bg, onAccent bold), `selRow` (selBg, or reverse on ANSI), `chip` (chipBg, none on ANSI), `title` (bold), `sectionTitle` (accent bold), `key` (fg bold) |
| `glyphs` | the glyph set in use |

Rules:

- Profile Ascii or NoTTY → every style empty (no-color mode, FR-005).
- `newModel` builds the theme with the no-color profile; `tea.ColorProfileMsg` replaces it.

## Glyph set

| Field | Unicode | ASCII |
|---|---|---|
| decision | `◆` | `*` |
| note | `○` | `o` |
| errorFix | `▲` | `!` |
| task | `▣` | `+` |
| howto | `◈` | `?` |
| idea | `△` | `~` |
| person | `◎` | `@` |
| run | `►` | `=` |
| outcome | `◉` | `v` |
| on | `●` | `*` |
| paused | `◇` | `-` |
| warning | `▲` | `!` |
| meterOn / meterOff (score) | `▮` / `▯` | `#` / `.` |
| boxOn / boxOff (importance, queue) | `■` / `□` | `#` / `.` |
| selected | `▌` | `>` |

Frame glyphs (`╭╮╰╯─│┃╌▏▾`) are the same in both sets. The connection glyphs `●`, `◌`, `✕` follow
the contract and are not replaced (they are part of the contract text).

State: ASCII set is chosen once at start (`MEMORTEX_TUI_ASCII=1` or a CJK locale, research R4).

## Card type mapping

| Type | Glyph | Role |
|---|---|---|
| decision | decision | `warn` |
| note | note | `path` |
| error_fix | errorFix | `bad` |
| task | task | `accent` |
| howto | howto | `path` |
| idea | idea | `warn` |
| person | person | `project` |
| run | run | `ok` |
| outcome | outcome | `ok` |
| other | none (name only) | `fg` |
