# memortex — rules for AI agents

Local "second brain" for AI agents: a Go daemon (`cmd/memortex`) collects work history, turns it
into search cards with a cheap LLM, stores them in SQLite FTS5 and serves them over MCP.
Overview: `docs/design/architecture.md`. Requirements: `docs/prd.md`. Why: `docs/intent.md`.
This file is the shared rule set for every agent; `CLAUDE.md` imports it and adds Claude-specific notes.

## Commands

- `mise install` then `mise run setup` — toolchain, git hooks, Spec Kit CLI
- `mise run check` — all quality gates; CI runs the same command
- `mise run test` — Go tests
- `mise run build` — build `bin/memortex`
- `mise run fix` — safe auto-fixes
- `mise run md [path]` / `mise run md:fix [path]` — check / fix Markdown files only (fast)

## Rules

- Run `mise run check` before you finish any change. It must pass.
- Use the tools pinned in `mise.toml` (`mise exec -- <tool>` or `mise run <task>`), not global installs.
- Do not disable linters, architecture rules or checks to make a change pass. Exceptions are narrow
  (one path, one rule), carry a reason, and need a human decision.
- Package dependencies follow `.go-arch-lint.yml`. A new package gets a component there first.
- Do not edit generated files by hand: `.specify/templates/`, `.specify/scripts/`,
  `.claude/skills/speckit-*` come from Spec Kit and the `shod-speckit` preset.
- Collected text goes through `pkg/redact` before the database, an LLM, a log or an export.
- Write tests in the same change; core logic is test-first with fixtures in `testdata/`.
- Commit messages follow Conventional Commits (`feat:`, `fix:`, `docs:`, `chore:`, `test:`,
  `refactor:`, `ci:`, `build:`, `perf:`, `style:`, `revert:`); commitlint checks them in the hook and CI.
- Write all project text in English: code, comments, docs, specs, config comments, commit messages.
  The project is going open source. When you change a block of older non-English text, translate
  that block to English.
- Every feature follows the Spec Kit flow; specs reference IDs from `docs/intent.md` and
  `docs/prd.md` in `## Traceability`.

## Go code: known lint failures

These lint errors stopped commits many times. Write the code correctly the first time.

- gosec G202: do not build SQL with string concatenation. Use a constant query; pass lists
  as a JSON argument and read them with `json_each(?)`.
- contextcheck, noctx: pass `ctx` as a parameter down the call chain. Do not create
  `context.Background()` inside a function that already has a `ctx`. Use `exec.CommandContext`.
- errcheck on a channel receive: write `if err := <-done; err != nil { ... }`. The hook runs
  `golangci-lint --fix` and reverts `_ = <-done`.
- Run `mise exec -- golangci-lint run ./<changed packages>/...` before you hand a task over.

## Features: wiring, coverage, safety

Phase reviews found most CRITICAL bugs in code that existed but nothing called.

- For each User Story, write one end-to-end test that goes through the real path
  (config → daemon or app → store → API or status). A unit test alone does not prove the wiring.
- When you add a config key, a limit or a callback, add a test that fails when the caller
  does not use it.
- Before a phase ends, compare the user guide and `quickstart.md` with the tests. Each described
  behavior needs a test.
- A batch can hold many segments. When you requeue, delete or replace by batch, use `batch_id`,
  not the first `segment_id`.
- Parsers of collected or synced files need limits: file size, nesting depth and node count
  (YAML aliases). A bad file gives a problem record; it does not stop the other files.
- Mask values by key name too (`password`, `token`, `secret`), not only by value pattern.
- Text from a collected or synced file must not appear in logs or warnings. Log a fixed message.
- Scope and access checks fail closed: when the scope is unclear, treat the item as private.

## Tests

- Do not start real external programs or LLMs in tests. Daemon tests set
  `MEMORTEX_TEST_CLAUDE_COMMAND` and `MEMORTEX_TEST_CODEX_COMMAND` to a missing command,
  or to a fake command built from `testdata/`. A test never starts the real `claude` or `codex`.
- Do not use fixed ports. Listen on `127.0.0.1:0`; the live daemon holds port 47821.
- Use a short temp dir (`os.MkdirTemp("", "kb")`) when the path goes through `pkg/redact`.
  A long `t.TempDir()` name looks like a secret (`high_entropy`).
- Set the time zone explicitly in date tests. Do not mix UTC seeds with local-time logic.
- Speed tests scale their limits with `MEMORTEX_PERF_SLACK`. Do not raise a limit in the test.
- Build test data with shared helpers, not by hand in each test. A new field or check then
  changes one helper, not ten tests.
- Write files with LF line ends. On Windows, Python `open()` needs `newline="\n"`.
- Keep fixtures that are broken on purpose in `testdata/`; the Markdown linter skips that folder.

## Database migrations

- Do not change a core migration that is in `main` or in a release tag. Add a new file in
  `internal/store/migrations/`.
- Do not use the core numbers 0011, 0012, 0014 and 0015. They are reserved.
- A module adds its steps in its own version track. A module does not add a core migration.

## Merge and cleanup

The user decided (2026-12-01) not to confirm these steps one by one.

- Merge a pull request into `main` without a question when CI is green and the review has no
  CRITICAL finding. If CI is red or a CRITICAL finding exists, stop and report.
- After a feature is merged, run `git-cleanup` without a question. It deletes merged `phase/*`
  branches and the `backup/*` branches that it proves safe. It keeps unmerged branches.

## Commits and Markdown

- Commit scopes are lower case: `feat(t012): ...`, not `feat(T012): ...`.
- Keep commit body lines short; commitlint rejects long lines.
- Commit and push as `mise exec -- git commit ...` and `mise exec -- git push ...`. The hooks
  run Go; a plain `git` call can pick up another Go version, and the hook fails.
- Commit hooks can run longer than 2 minutes. Use a long timeout; do not move the commit to the
  background.
- Do not stage or edit files while a commit hook runs. The hook stashes unstaged files.
- In specs and docs, use real headings (`####`), not bold lines (MD036). Put an empty line
  before a list (MD032).
- Do not put example credentials (`user:password@host`) in docs or tasks. The secrets scanner
  blocks the commit.
- Run `mise run md <path>` after you write or change a Markdown file.
