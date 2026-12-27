# Contract: `memortex-panel open` (implemented by feature 009)

Research: R9. Spec: FR-041. This file fixes the interface between the tray and the panel, so that
feature 009 can implement it without a change in the tray.

```text
memortex-panel open [--config <path>] [--data-dir <path>]
```

## Behavior that feature 009 must provide

1. When no panel server runs for this data folder, start it in the background (no console window).
2. Make a one-time login token, build the URL `http://127.0.0.1:<panel port>/login?t=<token>`, and
   open it in the default browser. The panel exchanges the token for a session cookie.
3. Exit 0 when the browser open command started; exit 1 with a short stderr line when it could not
   start the server or the browser.

## What the tray does

- Starts `memortex-panel open` with its own `--config` / `--data-dir` overrides, detached, without a
  window. It waits for that command to exit (at most 10 s), not for the browser.
- Does not create, read or log the one-time token.
- Exit code ≠ 0 → message "The panel did not open: <stderr first line>" (the line must not contain
  the token; feature 009 tests it).
