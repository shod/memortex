# Contract: Info Block in the TUI and the Panel

Requirements: [spec.md](../spec.md) FR-012…FR-016. Decision: [research.md](../research.md) R7.

## Lines (same wording in both clients)

```text
config:   <config_path>            (or: <config_path> (not found))
data:     <data_dir>
log:      <log_path>
token:    <token_path>
api port: <api_port>  <api.state>  (<api.reason> when failed)
instance: <instance_name>
exchange: on, folder <sync_dir>    (or: off — set [sync] dir in the config file)
```

## TUI

- On the status screen, the key `i` toggles the info block. When it is on, the block replaces the
  warnings area. The bottom key line lists `i info`.
- Long lines are cut to the screen width, as the other status lines.
- Without an `info` object (old daemon) the block shows `info: not available (update the daemon)`.

## Panel

- The settings page shows a "Files and locations" block above the settings form, with the lines
  above in a definition list. Paths are in `<code>` so the user can select and copy them.
- Without an `info` object the block shows the same "not available" line.

## Both

- When the daemon does not run, the clients show their existing "daemon unavailable" state and no
  info block (spec US2 scenario 5).
- All values pass the existing sanitizers of the client (control characters removed).
