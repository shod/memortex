# Manual check: worktree projects (T015)

**Date**: 2026-11-10
**Build**: `memortex` built from the commit `feat(phase-6): Polish & Cross-Cutting Concerns`
(`338244d`) into a scratch folder. The live `bin/memortex.exe` was not replaced.
**Database**: a copy of the 015 manual-check database (`brain-test.db`, taken 2026-11-10 13:30).
Each section used a fresh copy as `memortex.db` in its own scratch data folder. The live store was not used.

**Result**: PASS, with 1 note (see "Notes").

## Steps and results

| Section | Command | Result |
|---------|---------|--------|
| 2. Config error | `status --config bad.toml` with `worktree_roots = ['orca']` | exit 3, `config error: bad.toml:2:1: projects.worktree_roots: "orca" is not an absolute path` (note 1) |
| 3. Dry run | `backfill-projects --dry-run --config cfg3.toml --data-dir <scratch3>` with `worktree_roots = ['C:\Work\orca']` | projects 12, items 460, cards 2399, skipped 2, backup `none` |
| 3. Real run | `backfill-projects --json --config cfg3.toml --data-dir <scratch3>` | `projects_created` 12, `items_linked` 460, `cards_linked` 2399, `items_skipped` 2, backup file exists |
| 4. No root | `backfill-projects --json --config <empty file> --data-dir <scratch4>` | `projects_created` 13, `items_linked` 460, `cards_linked` 2399, `items_skipped` 2 |

## Data checks

Section 3 (with the Orca root), 12 projects:
`apex`, `acme-b2c`, `english`, `features`, `stargazer`, `personal-devkit`, `lumenapp`, `scribe`,
`memortex`, `tripbot`, `tripbot-agency-panel`, `verinpartners`.

- No project slug is a worktree name. `infinite-loader-after-update-815539`,
  `daily-work-report-git-3b595f`, `worktree-green-meadow-5deb` and `workflow` do not exist (SC-002).
- `stargazer`, `acme-b2c` and `personal-devkit` exist (SC-001). `personal-devkit` has 10 items, and
  3 of them come from the Orca worktree.
- No project `name` or `local_path` holds `[REDACTED` (SC-005).
- Every linked card has the project of its item: 0 mismatches.
- 2 items stay without a project (015 found 3: the masked worktree name now goes to its repository).

Section 4 (no configured root), 13 projects:

- The Claude Code and herdr worktrees still go to `stargazer` and `acme-b2c` (SC-004).
- The Orca folder gives the project `workflow` with 3 items, by the 015 rule. `personal-devkit` has
  7 items.
- No `[REDACTED` in `name` or `local_path`; 0 card/item mismatches.

## Notes

1. **Exit code in quickstart.** quickstart.md section 2 said exit code 1. The daemon returns 3, which is
   the config-error code of `specs/002-daemon-runtime/contracts/config.md`. The code is correct;
   quickstart.md now says 3.
2. `features` (`C:\Projects\scribe\apps\mobile\lib\features`) is still a project. It is not a worktree,
   so 016 does not change it. Feature 017 (`[[projects.map]]`) can map it to `scribe`.
