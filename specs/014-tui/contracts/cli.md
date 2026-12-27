# Contract: `memortex-tui` command and keys

## Command line

```text
memortex-tui [--config PATH] [--data-dir PATH]
memortex-tui --version
memortex-tui --help
```

- `--config`, `--data-dir`: the same meaning, environment variables and defaults as for
  `memortex` (`config.Overrides`). They tell the TUI where `run.json` and `api.token` are
  (spec FR-003, research R12). There is no `--log-level`: the TUI writes no log (R11).
- `--version`: prints `memortex-tui <version> (<commit>, <build date>)` from `internal/version` and
  exits with code 0 (FR-062).
- Exit codes: `0` normal quit; `2` bad flag (message on stderr); `1` the terminal cannot start
  (message on stderr). A missing daemon is **not** an error exit: the TUI starts and shows the
  connection state (FR-004).

## Screens and keys

Global keys work on every screen, except while a text field has focus (then only `esc`, `enter`,
`ctrl+c` and `tab` are global).

| Key | Action |
|---|---|
| `1` / `/` | Search screen (`/` also focuses the query field) |
| `2` | Recent feed |
| `3` | Status screen |
| `r` | Retry the connection now (when not connected) or reload the current screen |
| `?` | Show or hide the full key help (the short help is always on the bottom line, FR-050) |
| `q`, `ctrl+c` | Quit at once; `ctrl+c` also works in a text field (FR-052) |

Search screen:

| Key | Action |
|---|---|
| `enter` (in query field) | Run the search (FR-011) |
| `tab` | Move focus between the query field and the result list |
| `p` / `t` | Open the project / type picker (FR-010) |
| `+` | Ask for more results: 8 → 20 → 50 (FR-012) |
| `↑` `↓` / `k` `j` | Move the selection |
| `enter` (in list) | Open the selected card |

Card view:

| Key | Action |
|---|---|
| `↑` `↓` `pgup` `pgdn` `home` `end` | Scroll (FR-014) |
| `tab` | Move the selection through related cards |
| `enter` | Open the selected related card |
| `esc` / `backspace` | Back to the previous card or list (FR-015) |

Recent feed:

| Key | Action |
|---|---|
| `p` | Project picker (FR-021) |
| `↑` `↓` / `k` `j` | Move the selection; at the last card, load the next page |
| `enter` | Open the selected card |

Status screen: read-only (FR-032); only global keys.

## Screen layout (80×24 minimum)

```text
╭─ memortex-tui  1 Search  2 Recent  3 Status  ───── ● connected 127.0.0.1:47821 ─╮
│ <screen body>                                                                │
│                                                                              │
╰─ enter search  tab focus  p project  t type  + more  ? help  q quit ─────────╯
```

- Look (colors, glyphs, frame parts): `specs/026-tui-visual-refresh/contracts/ui-visual.md`.
- The top line always shows the connection state (FR-004): `● connected`, `◌ connecting…`,
  `✕ daemon is not running — retry in 4 s (r)`, `✕ access refused — check <token path>`.
- Every "not connected" line ends with the retry time and the key: `— retry in 4 s (r)` (FR-005).
  When the line does not fit, the title `memortex-tui` goes first, then inactive tab names shrink to
  their numbers; only then a path in the line is cut.
- When data is stale (FR-008), the body title shows `(stale)`.
- The token never appears in any line (FR-007, SC-005).

## Messages shown to the user

| Case | Text (body) |
|---|---|
| `ErrNotRunning` | `The daemon is not running. Start it with: memortex run` + `Next retry in <n> s. Press r to retry now.` |
| `ErrUnauthorized` after a rediscover | `Access refused. The token in <path> does not match the daemon. Restart the daemon or check the file.` |
| Config folder or token file missing | `The daemon is not running or not set up. Expected files: <run.json path>, <api.token path>` |
| No hits | `No cards found.` (query and filters stay) |
| Card not found | `Card not found.` (returns to the list) |
| Window too small | `Window too small: need at least 80×24, now <w>×<h>.` |
