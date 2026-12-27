# Contract: `info` Object of GET /status

Requirements: [spec.md](../spec.md) FR-011, FR-014, FR-015. Decision: [research.md](../research.md) R6.

```json
{
  "state": "running",
  "...": "existing fields stay unchanged",
  "info": {
    "config_path": "C:\\Users\\me\\AppData\\Roaming\\memortex\\config.toml",
    "config_exists": true,
    "data_dir": "C:\\Users\\me\\AppData\\Local\\memortex",
    "log_path": "C:\\Users\\me\\AppData\\Local\\memortex\\logs\\memortex.log",
    "token_path": "C:\\Users\\me\\AppData\\Roaming\\memortex\\api.token",
    "api_port": 47821,
    "instance_name": "cloudpc",
    "sync_dir": "C:\\Users\\me\\OneDrive\\memortex-sync"
  }
}
```

## Rules

1. The daemon always sets `info`. Old clients ignore it.
2. `sync_dir` is omitted when the exchange is off. `exchange.enabled` stays the source of the on/off
   state.
3. `config_exists` is computed at each request (the user may delete the file while the daemon runs).
4. No field holds the token value or the contents of any file.
5. The `status` CLI command output does not change.
