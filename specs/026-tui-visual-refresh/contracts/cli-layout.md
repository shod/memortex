# Contract change: `specs/014-tui/contracts/cli.md`, "Screen layout"

Only the example block of "Screen layout (80×24 minimum)" changes. The bullet rules under it stay.
Replace the old block with:

```text
╭─ memortex-tui  1 Search  2 Recent  3 Status  ───── ● connected 127.0.0.1:47821 ─╮
│ <screen body>                                                                │
│                                                                              │
╰─ enter search  tab focus  p project  t type  + more  ? help  q quit ─────────╯
```

Add one line after the block:

- Look (colors, glyphs, frame parts): `specs/026-tui-visual-refresh/contracts/ui-visual.md`.

No key, screen, message or connection state text changes.
