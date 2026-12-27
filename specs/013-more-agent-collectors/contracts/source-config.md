# Contract: Codex source configuration

`sources.config_json` of a source with `kind = 'codex'`.

```json
{
  "roots": ["%USERPROFILE%\\.codex\\sessions", "%USERPROFILE%\\.codex\\archived_sessions"],
  "exclude_cwd": [],
  "exclude_projects_glob": []
}
```

| Key | Type | Default | Rule |
|---|---|---|---|
| `roots` | array of string | absent → default roots (below) | Folders that hold Codex session files at any depth up to 3 (`YYYY/MM/DD`). `%NAME%`, `$NAME`, `${NAME}` expand at run time; a root with an unknown variable is left out. A missing root set here raises `root_missing`; other roots still run |
| `exclude_cwd` | array of string | `[]` | Sessions whose first working folder equals one of these folders or is inside one get segments `skipped/excluded`. The collector always adds `<DataDir>\llm-workdir` |
| `exclude_projects_glob` | array of string | `[]` | `path.Match` patterns on the last folder name of the session working folder; a match marks the session excluded |

Default roots, used when `roots` is absent (research R8):

- Windows: `%CODEX_HOME%\sessions`, `%CODEX_HOME%\archived_sessions`,
  `%USERPROFILE%\.codex\sessions`, `%USERPROFILE%\.codex\archived_sessions`
- Linux and macOS: the same with `$CODEX_HOME/...` and `$HOME/.codex/...`

A missing default root raises no warning; Codex may simply not be installed (FR-004).

- Unknown keys are ignored. A value of a wrong type fails the run with the safe error
  `config: invalid codex source config` (no file content in the text).
- The daemon creates the default row (`name = codex`, `config_json = {}`) once when no `codex` source
  exists. It never changes an existing row.
