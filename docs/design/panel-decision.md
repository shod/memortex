# memortex: panel (memortex-panel)

Date: 2026-11-05

## Decision

Build the panel (feature 009) as a **local web interface** in the browser: a separate Go binary `memortex-panel`.
The server renders the pages (`html/template`). **htmx** does the partial updates. No `node`, React or TS.

`memortex-panel` is a thin client of the local daemon API, like `memortex-tui` ([tui-decision.md](tui-decision.md)).
The browser does not call the daemon API directly. The daemon token stays on the `memortex-panel` side.

**The card graph (FR-74) is postponed.** It is not needed yet. Come back to it after M2.

## Links

- htmx: <https://htmx.org>, releases: <https://github.com/bigskysoftware/htmx/releases>
- `go-webview2`: <https://github.com/jchv/go-webview2>
- Wails: <https://github.com/wailsapp/wails/releases>
- templ: <https://github.com/a-h/templ>

## What was checked (2026-11-05)

| Library | State |
|---|---|
| Wails v3 | stable: v3.0.0 was released on 2026-10-26, v3.1.0 on 2026-11-01 |
| htmx | two branches: v2.0.11 and v4.0.1 (both 2026-11-01). In 4.x SSE moved to a separate extension |
| templ | v0.3.1100 (2026-10-26); needs the code generation step `templ generate` |
| `go-webview2` | pure Go without CGO, Windows only. No releases; check the activity by commits |

## 5 options

**1. Web UI: Go `html/template` + htmx (chosen).** One Go stack. Files are embedded with `embed`. Tests use
`httptest`. SSE for live updates. Downside: the interface lives in a browser tab, there is no own window.

**2. Web UI in a `go-webview2` window.** The same pages in a WebView2 window. Windows only, no releases.
It can be added later on top of option 1.

**3. Wails v3 + React/TS.** Own window, a mini-window near the tray. Wails v3 is now stable. Downside: a second stack
(`node`, React, TS, own linters and tests). This is the main cost, not the maturity of Wails.

**4. Fyne / Gio.** Fyne needs CGO (breaks NFR-04). Gio works without CGO only on Windows. Few ready-made widgets.

**5. Tauri / Electron.** Tauri is Rust, one more language. Electron is heavy. Both are not suitable.

## Why a web UI on Go

- The whole project stays on one stack: daemon, TUI, tray and panel.
- `CGO_ENABLED=0` on Windows and Linux (NFR-04).
- The local API client is shared with `memortex-tui`.
- Go tests without a browser: `httptest` and HTML checks. This fits the test-first rule.
- The way back is open: if the browser is not enough, the same pages can be shown in a window (`go-webview2` or Wails).

## How it works

1. `memortex-panel` listens on `127.0.0.1` on its own port.
2. The tray opens a link with a one-time token in the browser. `memortex-panel` exchanges it for a session cookie.
3. `memortex-panel` calls the daemon REST API with the token from the config file (FR-62).
4. `memortex-panel` subscribes to the daemon SSE `/events` and passes the events to the browser through its own SSE.
5. There is no second masking: the text is already masked before it is written to the database (collector 004 and card builder 005); the local
   API (007) returns it as is. The panel shows it as is and does not import `internal/redact`. Decision: clarification 2026-11-08 in
   [`specs/009-panel/spec.md`](../../specs/009-panel/spec.md).

## Decisions for plan 009

- htmx branch: 2.x is chosen, version 2.0.11 (more examples, easier for code generation). We do not take branch 4.x.
  File record: `internal/panel/web/static/VENDOR.md`.
- Templates: start with the standard `html/template`. Use `templ` only if the number of templates grows.
- Put htmx in the repository as a file and embed it with `embed`. No CDN.
- Live updates: own `live.js` (`EventSource` on `/live`), not the SSE extension for htmx. The extension is not in the
  repository, and `live.js` turns messages into htmx events on `body`.

## Steps before /speckit-specify

1. ~~Update `docs/prd.md` §3.8 (FR-72…FR-74) and the input for 009.~~ Done 2026-11-05.
2. ~~Update the constitution: the line about "Tray and panel: Wails v3" (through `/speckit-constitution`).~~
   Done 2026-11-08: constitution v1.0.1.
3. Add the `panel` component to `.go-arch-lint.yml` (depends only on the API client, not on `store`).
4. Build features 007 (`local-api`) and 014 (`tui`): the API client for the panel comes from there.

## Notes

- A mini-window near the tray icon (FR-72) is not possible in a browser. A short summary page of the panel replaces it.
- The graph (FR-74) is postponed. When we come back to it, the candidates are Sigma.js or Cytoscape.js as an embedded JS file.
