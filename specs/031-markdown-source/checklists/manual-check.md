# Manual check: markdown source (T052)

Date: 2026-11-28. Platform: Windows 11. Build: `7bd3988` (`bin/memortex.exe`).
Setup: a test config with its own `data_dir`, ports 48821 and 48822, and the `claude_code` source
disabled in the test database, so that only markdown work reached the LLM.
Scenarios: `specs/031-markdown-source/quickstart.md`, sections 1–7.

## Results

| # | Scenario | Result | Evidence |
| --- | --- | --- | --- |
| 1 | First index and search | Pass | `a.md` and `b.txt` got cards. `drafts/**` was excluded. `status` listed the source and the file count. |
| 2 | Large file split | Pass | `big.md` (8,490 characters) became 4 segments. `search "zebrafinch"` found 3 cards, all with `section` = the second `##` heading. |
| 3 | Incremental changes | Pass | `touch`, move to `sub/a.md`, delete and restore of `b.txt`: the LLM call count stayed at 18. The card id stayed the same after the move. The deleted file gave `stale`. `--no-stale` hid it. The restored file cleared `stale`. |
| 4 | `git pull` (SC-001) | Pass | A new file was found 20 seconds after `git pull` (limit: 5 minutes). |
| 5 | Scope (User Story 4) | Pass | `search --scope team` found only the file of the team repository. `search --scope personal` found only the personal file. |
| 6 | Bad files (User Story 5) | Pass | After a full pass: 1 skipped, 2 errors, warnings `md_too_large`, `md_not_text` and `md_frontmatter` (`fm.md:3:1`). The daemon kept running. The body of `fm.md` was searchable. |
| 7 | No source configured (SC-009) | Pass | No `Markdown sources` block in `status`. The earlier cards stayed searchable. |

## Notes

- The counters `skipped` and `errors` come from the last full pass. A watcher pass does not
  change them, so they can lag up to 120 seconds behind the warnings.
- A test file that holds only placeholder text (lorem ipsum) gets no card. The LLM skips it as
  empty content. This is the expected behavior.
- Defect found: `status` shows the scope of the folder only. A source that is `team` by the
  `origin` of its repository shows `personal`, but its cards are `team`. Tracked in issue #48.
