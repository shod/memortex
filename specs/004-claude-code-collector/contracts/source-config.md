# Contract: Claude Code source configuration

`sources.config_json` of a source with `kind = 'claude_code'`.

```json
{
  "roots": ["%USERPROFILE%\\.claude\\projects"],
  "exclude_cwd": [],
  "exclude_projects_glob": []
}
```

| Key | Type | Default | Rule |
|---|---|---|---|
| `roots` | array of string | `["%USERPROFILE%\\.claude\\projects"]` (Linux: `["$HOME/.claude/projects"]`) | Each is a `projects` folder of Claude Code. `%NAME%`, `$NAME`, `${NAME}` expand at run time. A missing root raises the `root_missing` warning; other roots still run |
| `exclude_cwd` | array of string | `[]` | Sessions whose cwd equals one of these folders or is inside one get segments `skipped/excluded`. The collector always adds `<DataDir>\llm-workdir` |
| `exclude_projects_glob` | array of string | `[]` | `path.Match` patterns on the project folder name (for example `C--Work-*`). Files in a matching folder are not tracked |

- Unknown keys are ignored. A value of a wrong type fails the run with the safe error
  `config: invalid claude_code source config` (no file content in the text).
- The daemon creates the default row once when no `claude_code` source exists. It never changes an
  existing row.
