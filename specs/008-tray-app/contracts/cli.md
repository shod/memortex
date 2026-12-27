# Contract: `memortex-tray` command line

Research: R11, R12, R13. Spec: FR-001, FR-003, FR-007, FR-052, FR-054.

```text
memortex-tray [--config <path>] [--data-dir <path>]       run the tray (default)
memortex-tray --version                                   print version, exit 0
memortex-tray install-autostart [--config ...] [--data-dir ...]
memortex-tray uninstall-autostart [--config ...] [--data-dir ...]
```

## Flags and environment

The same names and order as `memortex` and `memortex-tui`: flags first, then `MEMORTEX_CONFIG`
and `MEMORTEX_DATA_DIR` (the names in `internal/config`), then the default folders.

## Exit codes

| Code | When |
|------|------|
| 0 | normal exit ("Exit" menu item), `--version`, a second copy found (prints "memortex-tray is already running"), autostart command success |
| 1 | failure: no notification area, autostart not supported on this platform, autostart error |
| 2 | usage error: unknown command or flag |

## Autostart record (Windows, per user)

- Value name: `memortex-tray` for the default data folder, else `memortex-tray-<8 hex>` of the
  data folder (same hash rule as `platform.ValueName`).
- Command: `"<abs path of memortex-tray.exe>"` plus `--config "<p>"` / `--data-dir "<p>"` when given.
- `install-autostart` twice → one record with the current path. `uninstall-autostart` with no
  record → "not installed", exit 0.

## Output

`--version` prints `memortex-tray <version> (<commit>, <build date>)` like `memortex-tui`. On Windows the
GUI-subsystem program attaches to the parent console before it prints (R13).
