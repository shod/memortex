# memortex

Local "second brain" for AI agents: a Go daemon collects work history (Claude Code sessions first),
turns it into search cards with a cheap LLM, stores them in SQLite FTS5 and serves them over MCP.
Architecture: `docs/design/architecture.md`.

@AGENTS.md

## Commands

- `mise run check` — all quality gates (same as CI)
- `mise run fix` — safe auto-fixes
- `mise run md [path]` / `mise run md:fix [path]` — check / fix Markdown files only (fast)
- `mise run test` — Go tests
- `mise run build` — build `bin/memortex`

## Workflow

Spec Kit skills: `/speckit-specify` → `/speckit-clarify` → `/speckit-plan` → `/speckit-tasks` →
`/speckit-analyze` → `/speckit-implement`. Feature list and ready `/speckit-specify` inputs:
`docs/prd.md` §5. Phases and tasks: `workflow-kit` (`/phase-runner`, `/task-work`), config in
`.claude-project.json`.

Planned work that is not a feature (chores, bugs, ideas): GitHub Issues with the `backlog` label
(`gh issue list --label backlog`). Add new planned work there, not to files in the repository.

<!-- shod-speckit:product-context:start -->
## Product context

- Intent (why, success criteria, boundaries): docs/intent.md
- PRD (requirements, contracts): docs/prd.md
Specs reference intent/PRD IDs in their "## Traceability" section. Reference IDs, never copy text.
When a spec or plan conflicts with these docs, stop and ask.
Read only the sections relevant to the current feature.
<!-- shod-speckit:product-context:end -->
