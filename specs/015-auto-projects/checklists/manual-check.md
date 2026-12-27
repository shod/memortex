# Manual check: backfill-projects (T017)

**Date**: 2026-11-10
**Build**: `bin/memortex` built from the commit `feat(phase-6): Polish & Cross-Cutting Concerns`
**Database**: a copy of the real store (`brain-test.db`, 44 MB, taken 2026-11-10 13:30)
**Data folder**: a scratch folder that holds only the copy as `memortex.db`. The live store was not used.

**Result**: PASS, with 3 notes (see "Notes").

## Steps and results

| Step | Command | Result |
|------|---------|--------|
| Dry run | `backfill-projects --dry-run --data-dir <scratch>` | projects 16, items 459, cards 2399, skipped 3, backup `none`. No backup file. |
| Real run | `backfill-projects --data-dir <scratch>` | Same counts. Backup `memortex.db.pre-projects.20261110T124801.bak` exists. |
| Second run | `backfill-projects --json --data-dir <scratch>` | projects 0, items 0, cards 0, backup `none`, **skipped 3** (note 1). No new backup. |
| Backup state | read the `.bak` file | 0 projects, 462 items without a project: the old state. |
| Search by project | `search --project scribe --json --limit 50 flutter` | 50 results, all `scribe`. Without `--project`: 50 results from 5 projects. |
| Unknown project | `search --project nosuchproject flutter` | 0 results. |

## Data checks

- The count of projects (16) is not more than 23 (SC-001).
- Every linked card has the project of its item: 0 mismatches.
- 3 items stay without a project: the home folder, an item with no `cwd`, and an item whose last folder
  holds `[REDACTED:high_entropy]`. Their 10 cards also stay without a project.
- Paths with different letter case give one project: `C:\Projects\scribe` and `c:\Projects\scribe` → `scribe`.
  The same is true for `acme-b2c`, `stargazer` and `tripbot`.
- No project `name` or `local_path` holds `[REDACTED` or a secret (SC-005).

## Notes

1. **Second run is not all zeros.** It reports `items_skipped: 3`, because the skipped items are counted
   again. It writes nothing and makes no backup. `contracts/backfill-projects-cli.md` says "a second run
   reports zeros". Decide: change the contract text, or report 0 skipped on a run with no work.
2. **Worktree folders become projects.** By rule R2, the last folder is the project. So these git worktree
   folders became their own projects (5 items, 0 cards):
   `.claude\worktrees\<name>` under `stargazer` and `acme-b2c`, and `.herdr\worktrees\acme-b2c\<name>`.
   `C:\Projects\scribe\apps\mobile\lib\features` also became the project `features`. This matches the
   spec, but it is probably not what the user wants. Consider a follow-up rule for worktree folders.
3. **Quickstart section 2 was not run by hand.** It needs a live daemon and a new session. The end-to-end
   test from T009 covers it.
