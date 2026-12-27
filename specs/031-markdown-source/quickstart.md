# Quickstart: Validate the Markdown Source

This guide proves the feature end to end. Config format: [contracts/config-markdown.md](contracts/config-markdown.md).
Output format: [contracts/status-search-mcp.md](contracts/status-search-mcp.md).

## Prerequisites

- A build of this branch: `mise run build` (gives `bin/memortex`).
- A test data folder, so your real database is not touched: set `data_dir` in a test `config.toml`.
- For scenario 5: a settings bundle from feature 030 with an allowlist.

## Automated checks

1. Run `mise run test`. The markdown tests use fixtures in `internal/collector/markdown/testdata/`.
2. Run `mise run check`. All gates must pass.

## Manual scenarios

### 1. First index (User Story 1)

1. Make a folder `C:\tmp\md-src` with `a.md`, `b.txt`, `c.pdf`, `.git\config.md` and
   `drafts\d.md`.
2. Add a `[[markdown.sources]]` entry with `path = "C:\\tmp\\md-src"` and `exclude = ["drafts/**"]`.
3. Start the daemon: `bin/memortex run`.
4. Wait for the first full check and the carder (about 3 minutes).
5. Run `bin/memortex search "<word from a.md>"`. Expect a card with `path` `a.md`.
6. Run searches for words of `c.pdf`, `.git\config.md` and `drafts\d.md`. Expect no markdown card.

### 2. Large file split (User Story 1)

1. Add `big.md` with more than 8,000 characters and three `##` headings.
2. Wait 3 minutes. Run `bin/memortex search "<word from the second section>"`.
3. Expect a result whose `section` is the second heading.

### 3. Incremental changes (User Story 2)

1. Note the LLM call count in `bin/memortex status`.
2. Touch `a.md` without a text change. Wait 3 minutes. Expect the same LLM call count.
3. Move `a.md` to `sub\a.md`. Wait 3 minutes. Expect the same card id with `path` `sub/a.md` and the
   same LLM call count.
4. Delete `b.txt`. Wait 3 minutes. Expect its card in search with `stale_since`; expect it gone with
   `--no-stale`.
5. Restore `b.txt` with the same text. Expect the card without `stale_since`.

### 4. `git pull` (SC-001)

1. Configure a clone of a test repository as a source.
2. Push a new markdown file to the remote from another clone.
3. Run `git pull` in the configured clone and start a timer.
4. Expect `bin/memortex search "<word of the new file>"` to find it in 5 minutes or less.

### 5. Scope (User Story 4)

1. Configure a team repository (allowlisted in `sources.yaml`) and a personal folder as sources.
   Put the same word in a file of each.
2. Wait 3 minutes. Run `bin/memortex search --scope team "<word>"`.
3. Expect only the team file. Run with `--scope personal` and expect only the personal file.

### 6. Bad files (User Story 5)

1. Add a binary file renamed to `bin.md`, a 2 MB `log.txt` and `fm.md` with broken frontmatter.
2. Wait 3 minutes. Run `bin/memortex status`.
3. Expect the counters: 1 skipped, 2 errors, and warnings for `md_too_large`, `md_not_text` and
   `md_frontmatter` with file, line and column. Expect the daemon to keep running and the body of
   `fm.md` to be searchable.

### 7. No source configured (SC-009)

1. Remove all `[[markdown.sources]]` entries and restart.
2. Expect no "Markdown sources" block in `status`, and the same search results as before the upgrade.
