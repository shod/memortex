# Contract: tray icon, tooltip, menu and messages

Data model: [../data-model.md](../data-model.md). Spec: FR-010…FR-030, FR-040…FR-043.

## Icon states

| State | Shape (R14) | When |
|-------|-------------|------|
| `idle` | filled circle | connected, no warning, no running sync |
| `syncing` | circle with arrow ring | connected, at least one running sync, no warning |
| `warning` | triangle with "!" | connected and (warning active or carder `paused_budget`/`paused_limit`) |
| `not_available` | circle with a cross | not connected (any reason) |

## Tooltip examples

```text
memortex: idle
cards 1312 · queue 3 · today $0.07
```

```text
memortex: warning (paused)
claude-code: unknown line format +1 more
cards 1312 · queue 0 · today $1.00
```

```text
memortex: daemon not available
daemon is not running
```

## Menu

```text
Sync now
Pause | Resume
──────────────
Open interface
Open logs
──────────────
Restart daemon | Start daemon
──────────────
Exit
```

Enabled rules: data-model "Menu".

## Actions

| Item | Call / effect | On error |
|------|---------------|----------|
| Sync now | `Client.Sync(ctx, "")` | message: cause; 409 `paused` → "The daemon is paused. Choose Resume first." |
| Pause / Resume | `Client.Pause` / `Client.Resume`; State.Paused from the answer | message |
| Open interface | panel `memortex-panel open` (panel-open.md) → else TUI in a new console → else message | message lists names and searched folders |
| Open logs | open `LogDir` (or nearest existing parent) in Explorer / `xdg-open` | message with the path |
| Restart daemon | `Client.Shutdown` → wait (≤ 15 s, lock free) → start (R7, R8) | message; no second daemon |
| Start daemon | lock probe → start (R7) | message: "memortex not found in …" or start error |
| Exit | stop the loop, remove the icon, release `tray.lock`, exit 0 | — |

## Messages

Title `memortex`. One or two short sentences: what failed and what to do. Never the token, card
text or session text (FR-014). On Windows a message box on a separate goroutine; on Linux stderr and
the tray log (R10).
