# Quickstart: validate the Codex session collector

**Feature**: [spec.md](spec.md) | **Contracts**: [contracts/](contracts/)

## Prerequisites

- `mise install` and `mise run setup` done (toolchain, hooks).
- For the manual check: Codex (CLI or Desktop) installed, with a few sessions under `~/.codex`.

## Automated checks

| Step | Command | Expected |
|---|---|---|
| All gates | `mise run check` | green |
| Codex package | `mise exec -- go test ./internal/collector/codex/...` | pass; coverage ≥ 80% |
| Claude Code unchanged | `mise exec -- go test ./internal/collector/claudecode/...` | pass with no edited expectations (FR-026, SC-010) |
| Project rule | `mise exec -- go test ./internal/store/ -run ProjectFromCwd` | pass, Codex Desktop chat folder gives no project |
| Wiring | `mise exec -- go test ./internal/app/ -run 'Codex\|Collectors'` | default `codex` source created; no "no job factory" warning |

Scenario tests to look for (fixture names in [research.md](research.md) R15):

1. `codex_dialog` → one session record of the `codex` source, dialog segments, no injected context
   (US1, SC-006).
2. `codex_resume` then `codex_resume_appended` → only new segments; a third sync adds nothing
   (US2, SC-003).
3. `codex_run_night` → exactly one run segment ≤ 12 000 characters, equal to the golden digest
   (US4, SC-004).
4. `codex_secrets` → no seeded secret in segments, titles, meta or logs (US5, SC-005).
5. `codex_garbage_5pct` / `codex_garbage_25pct` → both processed; only the second raises the
   "Codex format" warning (SC-008).
6. `codex_archive` → one item, no duplicate segments after the move to the archive root (FR-011).
7. `codex_desktop_chat` → the item has no project (FR-013a).
8. 1 000 generated sessions → the first sync completes with progress (SC-009).

## Manual check on a real machine

1. Build and start the daemon: `mise run build`, then `bin/memortex run`.
2. `bin/memortex status` → a `codex` source is listed next to `claude-code`; after the first sync
   its counters show the sessions; no warning when `~/.codex` does not exist.
3. Send one message in a Codex session in a repository folder; within 10 seconds
   `bin/memortex status` shows a new segment for the `codex` source (SC-001).
4. After the idle time and card generation, `bin/memortex search "<a word from that session>"`
   returns a card with the repository project (SC-002); the card view of this card
   (`/cards/{id}` or the MCP `get_card` tool) shows the source `codex` (FR-024).
5. Open a new chat in Codex Desktop without a project folder; after a sync the session has no
   project (FR-013a).
6. Look at the daemon log: no collected text, only paths, counters and error classes.
