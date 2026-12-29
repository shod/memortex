---
name: memortex-review
description: >-
  memortex project rules for code review. Loaded by the workflow-kit `review` skill when
  `.claude-project.json` lists `memortex-review` in `review.rules`. Adds checks for the bug
  classes that past phase reviews found: unwired code, batch data loss, redact and secret leaks,
  unsafe parsers, scope fail open, edited migrations and weak tests. Not a standalone reviewer.
user-invocable: false
metadata:
  category: quality
---

# memortex Review Rules

This skill gives memortex rules to the `workflow-kit:review` skill.
It does not run a review by itself.
The rules come from CRITICAL findings of earlier phase reviews. `AGENTS.md` has the same rules
for the coding agent.

## How to apply the rules

1. Read the checks below.
2. Apply each check to the changed files in the review scope.
3. Read the callers of a changed function when a check needs them.
4. Report each finding in the format of the `review` skill, with category and severity.

## Checks

### Wiring

- A new config key, limit, option or callback has a real caller in the daemon, app or CLI path.
  Find the caller. A value that only tests set is not wired.
- A behavior that `quickstart.md`, the user guide or `docs/` describes has code that does it.
- A removed, moved or renamed source (config entry, folder, file) updates the store state too.
- A status or cursor field that the UI or `status` shows is written by the collector or runner.

### Data safety

- Requeue, delete and replace operations on cards use `batch_id`, not only the first
  `segment_id`. A batch can hold many segments.
- One bad input file gives a problem record and does not stop the other files.
- A changed migration file in `internal/store/migrations/` already exists in `main` or in a
  release tag. Check with `git log main -- <file>`.

### Secrets and privacy

- Collected or synced text goes through `pkg/redact` before the database, an LLM, a log,
  an export or a status message.
- Masking checks the key name (`password`, `token`, `secret`, `key`), not only the value.
- Logs and warnings do not contain text from a collected or synced file, such as key names,
  lines or titles.
- Scope and access checks fail closed. When the scope is unclear, the item stays private.
  A later pass or a second `cwd` does not widen the scope of an item.

### Parsers

- A parser of collected or synced input has limits: file size, nesting depth and node count
  (YAML aliases).
- A parser returns an error for empty or whitespace values. It does not index `s[0]` of an
  empty string.

### Tests

- Each User Story of the phase has one end-to-end test through the real path
  (config → daemon or app → store → API or status).
- A new config key or limit has a test that fails when the caller does not use it.
- Tests do not start real external programs or LLMs. Daemon tests set
  `MEMORTEX_TEST_CLAUDE_COMMAND` and `MEMORTEX_TEST_CODEX_COMMAND` to a missing command,
  or to a fake command built from `testdata/`. A test never starts the real `claude` or `codex`.
- Tests do not use a fixed port. They listen on `127.0.0.1:0`.
- Date tests set the time zone explicitly.
- Speed tests use `MEMORTEX_PERF_SLACK`; a change does not raise a limit in the test.
- A temp path that goes through `pkg/redact` is short (`os.MkdirTemp("", "kb")`).

## Severity rules

- Data loss, a secret in the database, an LLM call, a log or an export, and a scope that fails
  open are **CRITICAL**.
- A config key, limit or documented behavior that is not wired is **CRITICAL** when the user
  guide or `quickstart.md` describes it, else **WARNING**.
- A changed migration that is in `main` or a release tag is **CRITICAL**.
- A parser without limits on collected or synced input is **WARNING**.
- A User Story without an end-to-end test is **WARNING**.
- A test with a fixed port, a real external program or an implicit time zone is **WARNING**.
