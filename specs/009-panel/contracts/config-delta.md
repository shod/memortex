# Contract: `panel_port` in `config.toml`

Research: R7. Spec: FR-004.

| Key | Type | Default | Range | Used by |
|-----|------|---------|-------|---------|
| `panel_port` | int | 47822 | 1024–65535 | `memortex-panel serve` and `open` |

Rules:

- Same validation and error shape as `api_port` (feature 007): a value out of range fails the config
  load with the key name.
- `panel_port` equal to `api_port` is a config error ("panel_port must differ from api_port").
- The daemon reads and validates the key but does not use it.
- New path helpers in `internal/config/paths.go`: `PanelLockPath`, `PanelInfoPath`
  (`panel.json`), `PanelSecretPath` (`panel.secret`), `PanelLogPath` (`logs/memortex-panel.log`).
