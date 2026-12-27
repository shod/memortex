# Tiny Fix: Keep normal Markdown file names unmasked

**Date**: 2026-12-17
**Type**: fix
**Branch**: fix/markdown-path-masking
**Scope**: small

## What

The Markdown source masks relative file paths with `redact.Default()`. Its `high_entropy` rule
treats long file names with words and a digit as secrets. Different files then get the same masked
path, and the collector skips all of them but the first with
`md_read_failed: path conflict after masking`. This fix closes GitHub issue #73.

## Root Cause

- `internal/app/markdown.go` sets `Options.Redactor: redact.Default()`.
- `Collector.mask` in `internal/collector/markdown/collector.go` masks the relative path with
  this redactor. `Collector.rules` (walk `Rules.Mask`), the `Missing` list and `fileCandidate` in
  `internal/collector/markdown/changes.go` use it.
- `markConflicts` in `internal/collector/markdown/walk.go` marks the second equal masked path as a
  conflict, and `syncFile` skips it.

Repro: `redact.Default().Redact("plans/backlog-2-second-brain-research-for-memortex.md")` and
`redact.Default().Redact("plans/backlog-3-company-workflows-for-memortex.md")` both give
`plans/[REDACTED:high_entropy]`.

## Context

| File | Role |
|------|------|
| `internal/collector/markdown/collector.go` | Change — `Options.PathRedactor`, `maskPath` |
| `internal/collector/markdown/changes.go` | Change — use `maskPath` for relative paths |
| `internal/collector/markdown/walk.go` | Change — doc comments; `markConflicts` stays the collision guard |
| `internal/app/markdown.go` | Change — set `PathRedactor: redact.Secrets()` |
| `pkg/redact/rules.go` | Context — `Secrets()`: built-in rules without `high_entropy` |
| `internal/collector/markdown/changes.go` (`findMove`, `gonePool.take`) | Context — a move is matched by file hash; the name only breaks ties |
| `internal/collector/markdown/*_test.go` | Change — regression, conflict and move tests |
| `internal/app/markdown_secrets_test.go` | Change — control set of SC-005 |
| `specs/031-markdown-source/research.md` | Change — R5 describes the new rule |

## Requirements

1. The collector masks relative file paths with a separate path redactor. The app sets it to
   `redact.Secrets()`. Body text, titles, frontmatter and log text keep `Options.Redactor`.
2. A nil `PathRedactor` falls back to `Options.Redactor` (a nil `Redactor` still means no masking).
3. The two repro file names keep their real names as stored paths, and both files get items.
4. Token types with fixed rules (`aws_key`, `github_token`, `gitlab_token`, `anthropic_key`,
   `openai_key`, `jwt`) in a file or folder name stay masked.
5. When masking changes a relative path, the masked path gets the suffix `#` + the first
   8 hex digits of the SHA-256 of the raw relative path. A path that masking does not change gets
   no suffix. The suffix depends only on the file itself, so the full walk and the incremental
   pass give the same path. Two files that mask to the same text are not skipped. Only an equal
   masked path after the suffix (a hash collision) keeps `Conflict = true` and `md_read_failed`.
6. A file stored under the old masked path (for example `plans/[REDACTED:high_entropy]`) with
   unchanged content becomes a move to the new path: the same item, no new item, no new LLM call.
7. No raw token reaches the database, a log or a warning (the suffix holds only the short hash).

## Decision (user, 2026-12-17)

Paths no longer get the `high_entropy` rule. A random token without a known prefix in a file name
stays in the stored path. The SC-005 control set (`internal/app/markdown_secrets_test.go`) drops
the `high_entropy` file name; `high_entropy` in body text and frontmatter stays masked.

## Plan

1. Write the red tests: the repro names, a conflict group with fixed-rule tokens, the move from
   the old masked path, the walk suffix.
2. Add `Options.PathRedactor` and `Collector.maskPath`; use it in `rules`, the `Missing` list and
   `fileCandidate`.
3. Add the hash suffix in `maskPath` for every path that masking changes. Keep `markConflicts`
   as the guard for a hash collision. (First design: a suffix only for a conflict group in
   `markConflicts`. Rejected on 2026-12-17: the incremental pass sees only the changed file, so
   it gave no suffix and the stored path did not match.)
4. Set `PathRedactor: redact.Secrets()` in the app, update the SC-005 control set, R5 and the
   changelog.

## Out of Scope

- The `high_entropy` rule itself and its use for body text, titles and session text.
- `fileVanished` for stored masked paths that do not exist on disk.
- A data migration: stored paths change on the next pass through the move logic.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
