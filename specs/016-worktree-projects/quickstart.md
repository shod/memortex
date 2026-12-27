# Quickstart: validate Worktree Projects

**Feature**: `016-worktree-projects`

## Prerequisites

- The toolchain: `mise install`.
- A copy of the real database from the 015 manual check (`brain-test.db`). Do not use the live store.

## 1. Automated checks

1. Run `mise run test`.
2. Make sure that the rule tests pass. They use `internal/store/testdata/worktree_cwds.json`
   ([contracts/project-rule.md](contracts/project-rule.md)) and the 015 fixture `project_cwds.json`.
3. Make sure that the config tests for `projects.worktree_roots` pass
   ([contracts/worktree-roots-config.md](contracts/worktree-roots-config.md)).
4. Run `mise run check`. It must pass.

Expected: the 4 real worktree folders give `stargazer`, `acme-b2c`, `acme-b2c`, `personal-devkit`
(SC-001), and every 015 case gives the old result (SC-003).

## 2. Configuration error

1. Write a config file with `[projects]` and `worktree_roots = ['orca']`.
2. Run `bin/memortex status --config <that file>`.

Expected: exit code 3 (config error) and `config error: ...: projects.worktree_roots: "orca" is not an absolute path`.

## 3. Backfill on the copy (SC-002)

1. Build: `mise run build`.
2. Make a scratch data folder. Copy `brain-test.db` into it as `memortex.db`.
3. Write a config file in the scratch folder with `worktree_roots = ['C:\Work\orca']`.
4. Run `bin/memortex backfill-projects --dry-run --config <file> --data-dir <scratch>`.
5. Run `bin/memortex backfill-projects --json --config <file> --data-dir <scratch>`.
6. Read the `projects` table of the copy.

Expected:

- `projects_created` is 12, `items_skipped` is 2.
- No project slug is a worktree name (`infinite-loader-after-update-815539`,
  `daily-work-report-git-3b595f`, `worktree-green-meadow-5deb`, `workflow`).
- The projects `stargazer`, `acme-b2c` and `personal-devkit` exist.
- No project `name` or `local_path` holds `[REDACTED` (SC-005).

## 4. Without a configured root (SC-004)

1. Repeat section 3 on a fresh copy with no config file.

Expected: the Claude Code and herdr worktrees still go to `stargazer` and `acme-b2c`. The Orca folder
gives the project `workflow` (015 rule).
