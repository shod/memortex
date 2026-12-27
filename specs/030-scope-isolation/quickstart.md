# Quickstart: validate Scope Isolation

Contracts: [bundle-files.md](contracts/bundle-files.md), [cli-status-search.md](contracts/cli-status-search.md).
Data: [data-model.md](data-model.md).

## Automated checks

1. Run `mise run test`. The scope tests must pass:
   - `internal/gitrepo`: root search, worktree, submodule, origin normalization.
   - `internal/bundle`: valid files, wide patterns, bad YAML, missing files, folder mapping.
   - `internal/store`: migration 0008, recompute rules, idempotency, insert-time demotion.
   - `internal/search`: the control set of personal and team cards with shared words
     (SC-001, NFR-09): a `team` query returns 0 personal cards.
   - The search performance test with the scope filter (SC-006).
2. Run `mise run check`. All gates must pass.

## Manual check on Windows

Prerequisites: a built `bin/memortex`, the daemon stopped, a backup of the data folder.

### A. No bundle (SC-002)

1. Run `memortex search "migration" --limit 8 --json` before the upgrade and save the output.
2. Start the new daemon. Wait for the start to finish.
3. Run `memortex status`. Expect `Scope: no bundle · personal N` and no bundle warning.
4. Run the same search again. Expect the same card ids in the same order.

### B. Team repository

1. Create a bundle folder with `bundle.yaml` (`version: 1`, `id: test-team`) and `sources.yaml` with
   `repos: [github.com/<owner>/<team-repo>]`.
2. Set `[bundle] path` in `config.toml`. Restart the daemon.
3. Work one short Claude Code session in a clone of the team repository. Read only files of that
   repository.
4. Work one short session in a personal repository with a shared word, for example "invoice".
5. Wait until both sessions have cards.
6. Run `memortex search --scope team invoice`. Expect only cards of the team session.
7. Run `memortex search --scope personal invoice`. Expect only cards of the personal session.

### C. Fail closed (SC-004)

1. Put a syntax error into `sources.yaml`.
2. Wait 2 minutes.
3. Run `memortex status`. Expect `bundle INVALID` and the error with file, line and column.
4. Run `memortex search --scope team invoice`. Expect no results.
5. Fix the file. Wait 2 minutes. Expect the team results back.

### D. Change of origin (SC-003)

1. In the team clone, run `git remote set-url origin https://github.com/<owner>/other`.
2. Wait 5 minutes at most.
3. Run `memortex search --scope team invoice`. Expect no results.
4. Check the log for one `scope changed` line with `from=team to=personal`.
5. Check that the LLM cost in `status` did not grow because of the change.
6. Set the old origin back.
