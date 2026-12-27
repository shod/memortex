# Contract: `memortex-panel` command line

Research: R3, R6, R7. Spec: FR-001, FR-004…FR-006, FR-012, FR-092. Tray side:
`specs/008-tray-app/contracts/panel-open.md`.

```text
memortex-panel open  [--config <path>] [--data-dir <path>]              (also the default without a command)
memortex-panel serve [--config <path>] [--data-dir <path>] [--port <n>]
memortex-panel --version
```

Flags and environment follow `memortex-tui`: flags first, then `MEMORTEX_CONFIG` / `MEMORTEX_DATA_DIR`, then
the default folders. The port comes from `--port`, else `panel_port` in `config.toml`, else 47822.

## `open`

1. Use the running server when `panel.json` exists and `GET /_ping` with the secret answers 204.
2. Else start `memortex-panel serve` with the same overrides, detached, without a window; wait up to
   5 s for `panel.json` and `/_ping`.
3. `POST /_login-code` with `Authorization: Bearer <panel.secret>` → `{"code":"…"}`.
4. Open `http://127.0.0.1:<port>/login?c=<code>` in the default browser (`platform.OpenURL`).

Exit 0 when the browser open command started. Exit 1 with one stderr line otherwise (server did not
start, port in use, browser open failed). The line never contains the code or the secret.

## `serve`

- Takes `panel.lock`; held → stderr "memortex-panel is already running" and exit 4.
- Listens on `127.0.0.1:<port>`; port in use → "port <n> is in use; set panel_port in <config
  path>" and exit 1.
- Writes `panel.secret` and then `panel.json`; removes both on a clean stop.
- Stops after 60 min without a request and without a `/live` subscriber, on Ctrl+C or a stop
  signal; exit 0.

## Exit codes

| Code | When |
|------|------|
| 0 | success, `--version`, clean stop |
| 1 | failure (start, port, browser) |
| 2 | usage error |
| 4 | `serve` while another server runs for this data folder |

## Files in the data folder

| File | Owner | Content |
|------|-------|---------|
| `panel.lock` | serve | single-instance lock |
| `panel.json` | serve | `addr`, `pid`, `started_at` |
| `panel.secret` | serve | 43 base64url characters; mode 0600 on Linux; never logged |
| `logs/memortex-panel.log` | serve | method, route pattern, status, duration |
