# Contract: project rule `store.ProjectFromCwd`

**Feature**: `016-worktree-projects` | Requirements: FR-001…FR-009, FR-011

```go
func ProjectFromCwd(cwd string, rules ProjectRules) (ProjectRef, bool)
```

Input `cwd` is already redacted. The function is pure: no file system, no git, no clock.
Types: [data-model.md](../data-model.md).

## Examples (fixture `internal/store/testdata/worktree_cwds.json`)

Home is `C:\Users\alex` unless noted. Roots are empty unless noted.

| cwd | roots | ok | slug | name | path |
|-----|-------|----|------|------|------|
| `C:\Projects\stargazer\.claude\worktrees\infinite-loader-after-update-815539` | – | true | `stargazer` | `stargazer` | `C:\Projects\stargazer` |
| `C:\Projects\acme-b2c\.claude\worktrees\daily-work-report-git-3b595f` | – | true | `acme-b2c` | `acme-b2c` | `C:\Projects\acme-b2c` |
| `C:\Users\alex\.herdr\worktrees\acme-b2c\worktree-green-meadow-5deb` | – | true | `acme-b2c` | `acme-b2c` | `C:\Users\alex\.herdr\worktrees\acme-b2c` |
| `C:\Projects\stargazer\.claude\worktrees\x\src` | – | true | `stargazer` | `stargazer` | `C:\Projects\stargazer` |
| `C:\Projects\stargazer\.claude\worktrees\[REDACTED:high_entropy]` | – | true | `stargazer` | `stargazer` | `C:\Projects\stargazer` |
| `c:/projects/STARGAZER/.Claude/Worktrees/x/` | – | true | `stargazer` | `STARGAZER` | `c:\projects\STARGAZER` |
| `C:\Work\orca\personal-devkit\Workflow` | `C:\Work\orca` | true | `personal-devkit` | `personal-devkit` | `C:\Work\orca\personal-devkit` |
| `c:\work\ORCA\personal-devkit\Workflow` | `C:\Work\orca` | true | `personal-devkit` | `personal-devkit` | `c:\work\ORCA\personal-devkit` |
| `C:\Work\orca\personal-devkit\Workflow` | – | true | `workflow` | `Workflow` | `C:\Work\orca\personal-devkit\Workflow` |
| `C:\Work\orca\personal-devkit\Workflow` | `C:\Work`, `C:\Work\orca` | true | `personal-devkit` | `personal-devkit` | `C:\Work\orca\personal-devkit` |
| `C:\Work\orca\personal-devkit` | `C:\Work\orca` | true | `personal-devkit` | `personal-devkit` | `C:\Work\orca\personal-devkit` |
| `C:\Work\orca` | `C:\Work\orca` | true | `orca` | `orca` | `C:\Work\orca` |
| `C:\Projects\stargazer\.claude\worktrees` | – | true | `worktrees` | `worktrees` | `C:\Projects\stargazer\.claude\worktrees` |
| `C:\Users\alex\.claude\worktrees\x` | – | false | | | |
| `C:\.claude\worktrees\x` | – | false | | | |
| `C:\Projects\[REDACTED:token]\.claude\worktrees\x` | – | false | | | |
| `C:\Users\alex\.herdr\worktrees\[REDACTED:token]\x` | – | false | | | |
| `C:\Projects\tripbot\web` | – | true | `web` | `web` | `C:\Projects\tripbot\web` |
| `C:\Projects\scribe\apps\mobile\lib\features` | – | true | `features` | `features` | `C:\Projects\scribe\apps\mobile\lib\features` |
| `/home/alex/Scribe/.claude/worktrees/x` | home `/home/alex` | true | `scribe` | `Scribe` | `/home/alex/Scribe` |

All rows of the 015 fixture `internal/store/testdata/project_cwds.json` keep their slug, name and ok
with empty roots (SC-003). Their path is the trimmed cwd.

## Callers

| Caller | Rules source | Stores |
|--------|-------------|--------|
| `claudecode.Collector.resolveProject` | `claudecode.Options.ProjectRules` | `EnsureProject(Slug, Name, Path)` |
| `store.Store.BackfillProjects` | `BackfillOptions.Rules` | `ensureProjectTx(Slug, Name, Path)` |

The `backfill-projects` CLI output stays as in `specs/015-auto-projects/contracts/backfill-projects-cli.md`.
