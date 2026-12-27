# Contract: `projects.worktree_roots` configuration key

**Feature**: `016-worktree-projects` | Requirements: FR-004, FR-005, FR-010

## Form

```toml
[projects]
worktree_roots = ['C:\Work\orca']
```

- Type: a list of strings. Not set or `[]` means no configured worktree folder.
- Each entry is an absolute folder. `\` and `/` are both accepted. Letter case does not matter.
- A trailing separator is accepted.

## Validation at start

| Entry | Result |
|-------|--------|
| `''` or `'   '` | Ignored |
| `'C:\Work\orca'`, `'C:/Work/orca/'`, `'/home/alex/orca'`, `'\\server\share\orca'` | Accepted |
| `'orca'`, `'.\orca'`, `'Work\orca'` | Error: `config error: <path>:<line>:<col>: projects.worktree_roots: "orca" is not an absolute path` |
| `'C:\'`, `'C:'`, `'/'`, `'\\server\share'` | Error: `config error: <path>:<line>:<col>: projects.worktree_roots: "C:\" is a drive root` |
| `worktree_roots = 'C:\Work\orca'` (not a list) | Error from the TOML decoder with its position (existing behavior) |
| Unknown key in `[projects]` | Error `unknown key projects.<key>` (existing behavior) |

The daemon and every command that reads the configuration stop with exit code 1 on an error, as for
the other keys.

## Effect

With `C:\Work\orca` configured, a session in `C:\Work\orca\<repo>\<name>` or below gives project
`<repo>`. The configuration changes nothing for sessions that are already linked.
