# Quickstart: Config File on First Run and Locations Info

Validation steps for feature 024. Contracts: [config-template](contracts/config-template.md),
[status-info](contracts/status-info.md), [ui-info](contracts/ui-info.md).

## Prerequisites

- `mise install` done; `mise run build` gives `bin/memortex`, `bin/memortex-tui`, `bin/memortex-panel`.
- Use a temp folder for the config and the data, so the real files stay unchanged.

## 1. Automated checks

1. Run `mise run check`. All gates pass.
2. Run `mise exec -- go test ./internal/config/... ./internal/app/... ./internal/tui/... ./internal/panel/...`.
   Expected: template, `EnsureFile`, status info, TUI and panel tests pass.

## 2. First start creates the file (US1)

1. Pick a config path that does not exist, for example `C:\tmp\cfg024\config.toml`.
2. Run `bin\memortex run --config C:\tmp\cfg024\config.toml --data-dir C:\tmp\data024`.
3. Expected: `C:\tmp\cfg024\config.toml` exists; every non-empty line starts with `#`; the log has
   one line `config file created` with the path.
4. Stop the daemon. Run `bin\memortex status --config C:\tmp\cfg024\config.toml --data-dir C:\tmp\data024`.
   Expected: no config error; the settings are the defaults.
5. Add one line `# my note` to the file. Start and stop the daemon again.
   Expected: the line is still there (no overwrite).
6. On Linux (WSL), repeat steps 1–4 with a path under `/tmp`.

## 3. Write failure (US1 scenario 4)

1. Make the config folder read-only.
2. Start the daemon. Expected: it runs; the log has one warning `config file not created` with the
   path and the reason.

## 4. Info block (US2)

1. Start the daemon with `[instance] name = "test-pc"` in the config.
2. Open `bin\memortex-tui`, go to the status screen, press `i`.
   Expected: the lines from [ui-info](contracts/ui-info.md) with the real paths; exchange off with
   the hint.
3. Open the panel settings page. Expected: the same values.
4. Set `[sync] dir` to a temp folder, restart the daemon, reload both clients.
   Expected: `exchange: on, folder <path>`.
5. Stop the daemon. Expected: both clients show "daemon unavailable" and no info block.
