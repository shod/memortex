# Data Model: Worktree Projects

**Feature**: `016-worktree-projects` | **Date**: 2026-11-10

No schema change and no migration. The `projects`, `items` and `cards` tables stay as in feature 015.
This file describes the in-memory values that the rule uses.

## ProjectRules (new, `internal/store`)

The input of the project rule. `app` builds it once from the configuration.

| Field | Type | Meaning |
|-------|------|---------|
| `Home` | `string` | The home folder. A project path equal to it gives no project (015 rule, research R4). Empty means "unknown". |
| `WorktreeRoots` | `[]string` | The configured worktree folders, already redacted (research R5). Empty by default. |

Validation: `config` checks the roots (research R7). The rule function trusts its input and ignores
empty entries.

## ProjectRef (new, `internal/store`)

The output of the project rule.

| Field | Type | Meaning |
|-------|------|---------|
| `Slug` | `string` | The repo or last folder in lower case. The only identity of a project. |
| `Name` | `string` | The same segment as written in the cwd. |
| `Path` | `string` | Worktree match: the cwd up to and including the repo. 015 rule: the trimmed cwd. |

When the rule returns `ok = false`, all fields are empty.

## Worktree layout (rule, not stored)

| Layout | Pattern (case-insensitive, `\` or `/`) | Repo segment |
|--------|---------------------------------------|--------------|
| Claude Code | `<path>\<repo>\.claude\worktrees\<name>[\...]` | before `.claude` |
| herdr | `<any>\.herdr\worktrees\<repo>\<name>[\...]` | after `worktrees` |
| Configured | `<root>\<repo>\<name>[\...]` for each root | after the root; longest root wins |

Order: Claude Code, herdr, configured. The first match wins. A match with an unusable repo gives no
project. No match: the 015 last-folder rule.

## Config (changed, `internal/config`)

| Field | TOML key | Type | Default | Validation |
|-------|----------|------|---------|------------|
| `Config.WorktreeRoots` | `[projects] worktree_roots` | `[]string` | empty | empty entries dropped; not absolute or a root → `*config.Error` |

## Changed options

| Type | New field | Source |
|------|-----------|--------|
| `claudecode.Options` | `ProjectRules store.ProjectRules` | `app`; `Home` from `USERPROFILE` / `HOME` as today |
| `store.BackfillOptions` | `Rules store.ProjectRules` (replaces `Home`) | `app`; `Home` from `os.UserHomeDir()` as today |

## State transitions

None new. A session links to a project once; the 015 rules for "never overwrite" stay (015 FR-009,
`EnsureProject` keeps the first path).
