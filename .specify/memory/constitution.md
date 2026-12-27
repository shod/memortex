<!--
Sync Impact Report
- Version: 1.0.1 → 1.1.0 (MINOR: principle II and IV text extended; one constraint reworded)
- Reason: feature 044 (open-core split), FR-028
- Principles modified:
  - II: the masking package is `pkg/redact` (was `internal/redact`)
  - IV: the core track uses `PRAGMA user_version`; each module has its own forward-only
    version track in the database, applied by the daemon
- Sections modified: Technical Constraints — "one binary `memortex`" becomes "one binary
  `memortex` for each edition (open source, Enterprise)"
- Sections added / removed: none
- Affected specs: 044-open-core-split
- Templates: no edits required
- Follow-up TODOs: none
- Previous: 1.0.1 (PATCH) replaced the "Wails v3 + React/TS" tray line with "Tray, TUI and panel:
  Go clients through the local API" (docs/design/panel-decision.md, docs/design/tui-decision.md)
-->

# memortex Constitution

## Core Principles

### I. Local-First, Data Ownership

All user data lives on the user's machine: SQLite database, logs, configuration. Network calls are
allowed only to the configured LLM provider and to sources the user connected. No telemetry, no cloud
storage, no third-party analytics. Deleting a source file never deletes data already in the database.

### II. Secrets Never Cross the Boundary (NON-NEGOTIABLE)

Every piece of collected text passes through `pkg/redact` before it is written to the database,
sent to an LLM, written to a log, or exported. A new collector or export path without redaction is a
defect. Every secret type has table tests with positive and negative cases; a regression here blocks
the release.

### III. Cheap by Design

No LLM call at search time. Preprocessing before the LLM is deterministic code (normalization,
segmentation, run compression). Unchanged text is never sent twice (`content_hash`). Every LLM call is
metered (model, tokens, cost) and bounded by daily budgets. A feature that adds per-query LLM cost
needs an explicit amendment.

### IV. Single Writer, Many Readers

Only the daemon writes to the database. MCP, the local API, the tray and the panel read through the
daemon or the database in WAL mode and never write directly. Schema changes go only through versioned
migrations, forward-only, without data loss. The core track uses `PRAGMA user_version`. Each module
has its own forward-only version track in the database, and the daemon applies it.

### V. Quality Gates Are Law

`mise run check` must pass before a task is considered done and before every merge; CI runs the same
command. Linters, the architecture rules (`.go-arch-lint.yml`) and checks are not disabled to make a
change pass. Exceptions are narrow (one path, one rule), carry a reason, and need a human decision.
Generated files are not edited by hand.

### VI. Test-First for Core Logic

Parsers, segmentation, redaction, ranking, queue and budget logic are developed test-first with
fixtures in `testdata/`. Tests ship in the same change as the code. Coverage of `redact`, `collector`,
`search`, `queue` stays at or above 80% of lines and never goes down.

### VII. Spec-Driven, Traceable

Every feature goes through Spec Kit (specify → clarify → plan → tasks → analyze → implement).
Every spec has a filled `## Traceability` section that references IDs from `docs/intent.md` and
`docs/prd.md`; IDs are referenced, never copied. When code, spec and PRD disagree, stop and ask.
Trivial fixes (typos, dependency bumps) may skip the full cycle.

### VIII. Simplicity and Few Dependencies

Standard library first. Each new third-party module is justified in `plan.md` (why, alternatives,
license, maintenance). Pure Go only (`CGO_ENABLED=0`). No abstraction without a second real use.
Packages follow the layers in `docs/design/architecture.md`.

### IX. Tolerant to Input Drift

Source formats (Claude Code JSONL, e-mail, APIs) are undocumented or change. Readers skip what they do
not understand, count it and emit a warning event; they never crash the daemon and never lose the read
position. Every collector has fixtures with malformed input.

### X. Windows-First

Windows 11 is the target: paths with backslashes and spaces, `%APPDATA%`/`%LOCALAPPDATA%`, autostart
without admin rights, CRLF-tolerant parsing. Linux is supported for CI and tests. Any OS-specific code
sits behind a small interface with tests on both platforms where possible.

## Technical Constraints

- Language: Go (version pinned in `mise.toml`); one binary `memortex` for each edition (open source, Enterprise).
- Storage: SQLite via `modernc.org/sqlite` (pure Go), FTS5 with BM25.
- MCP: official Go SDK `github.com/modelcontextprotocol/go-sdk`.
- Tray, TUI and panel: Go clients that talk to the daemon only through the local API (a pure Go
  tray, a Bubble Tea TUI, and a panel in the browser built with Go `html/template` and htmx).
- Toolchain and tasks: `mise`; git hooks: `hk`; quality gates per `mokevnin/dev-quality-gates`.
- Design references: `docs/design/` (schema, search, card format, collector spec).

## Development Workflow

- Branches: `NNN-feature` per spec; phases and tasks per `workflow-kit` (`.claude-project.json`).
- Commits: Conventional Commits (`feat:`, `fix:`, `docs:`, `chore:`, `test:`, `refactor:`).
- Each task ends with `mise run check` green and tests for the new behavior.
- `/speckit-analyze` runs before `/speckit-implement`; HIGH findings (including traceability) are
  resolved first.
- Plans include a "Constitution Check" against principles I–X; violations are listed with
  justification in "Complexity Tracking" or the plan is changed.

## Governance

This constitution supersedes other practices in this repository. Amendments are made in a separate
change that states the reason, updates this file and its version (MAJOR: principle removed or
redefined; MINOR: principle or section added; PATCH: wording), and lists affected specs.
Compliance is checked in plan review and in `/speckit-analyze`. Runtime guidance for agents lives in
`AGENTS.md` and `CLAUDE.md`.

**Version**: 1.1.0 | **Ratified**: 2026-11-03 | **Last Amended**: 2026-12-08
