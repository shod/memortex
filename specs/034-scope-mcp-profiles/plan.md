# Implementation Plan: Scope in MCP and Client Profiles

**Branch**: `034-scope-mcp-profiles` | **Date**: 2026-11-29 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/034-scope-mcp-profiles/spec.md`

## Summary

Feature 030 gives every item a scope. This feature brings the scope to the agents. Every MCP data
tool takes `scope` and marks each item with its scope. A client profile (`memortex mcp --profile`)
sets a ceiling that no call can widen. One function computes the effective scope, and the store
reads filter by it in SQL. A `team-only` instance mode puts a gate before storage: only sources
that the valid allowlist names are stored and sent to the LLM; a demoted source is purged. Two new
tools, `explain_scope` and `list_sources`, explain scope without leaks to a team-ceiling client.
The tray shows the scope counts and the allowlist state from `GET /status`.

## Technical Context

**Language/Version**: Go (version pinned in `mise.toml`)

**Primary Dependencies**: `github.com/modelcontextprotocol/go-sdk` (exists), `modernc.org/sqlite`
(exists). No new modules.

**Storage**: SQLite. Migration `0011_scope_mcp.sql` adds the table `scope_deletions`
([data-model.md](data-model.md)).

**Testing**: `go test` with fixtures in `testdata/`; the control set of feature 030; MCP in-memory
transport tests; daemon end-to-end tests with `MEMORTEX_TEST_CLAUDE_COMMAND` set to a missing
command.

**Target Platform**: Windows 11 (first), Linux for CI.

**Project Type**: Single Go binary with a daemon, a CLI, an MCP server over STDIO and Go clients
(tray, TUI, panel).

**Performance Goals**: Top-8 search with a scope filter in 100 ms or less on 10,000 cards
(NFR-01, FR-036). The `team-only` purge of a demoted source ends within the 5-minute recompute
window (FR-024).

**Constraints**: No LLM call at search time; collected text goes through `internal/redact`; no
collected text in logs or warnings; scope checks fail closed; no new arch-lint edge
(research R6, R9).

**Scale/Scope**: 10,000 cards, up to a few hundred sources; 2 new MCP tools (14 in total);
about 12 changed store reads.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
|-----------|-------|--------|
| I. Local-first | No network; profiles and mode in the local config. The `team-only` purge deletes rows only after the user's own allowlist stops naming a source (FR-024); a deleted or broken source file never deletes rows (R7). This keeps the rule "deleting a source file never deletes data". | PASS |
| II. Secrets | Path inputs of `explain_scope` are redacted before the compare; error and warning text is fixed (FR-035, R9, R11). | PASS |
| III. Cheap | No LLM at query time; `team-only` sends fewer segments to the LLM. | PASS |
| IV. Single writer | The MCP server only reads; `team-only` writes (gate, purge) run in the daemon; refused writes go through the local API (R8). | PASS |
| V. Quality gates | No linter or arch rule change; constant SQL with `(? = '' OR scope = ?)` (R4). | PASS |
| VI. Test-first | `effectiveScope`, profile validation, the gate decision and the purge are table tests first. | PASS |
| VII. Traceable | Spec `## Traceability` references G-6, SC-8, SC-9 and FR-94…FR-97. | PASS |
| VIII. Simplicity | No new package or module; small injected interfaces like `RepoProbe`. | PASS |
| IX. Input drift | `defer` keeps the read position on an unknown allowlist (R6). | PASS |
| X. Windows-first | Path inputs use the existing `gitrepo` and redacted root compare; tests on both platforms. | PASS |

Post-design re-check (after Phase 1): PASS. The design adds one migration (forward-only), no new
dependency edge and no new component.

## Project Structure

### Documentation (this feature)

```text
specs/034-scope-mcp-profiles/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── mcp-tools.md
│   └── config-cli-api.md
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks output
```

### Source Code (repository root)

```text
internal/config/          # [instance] mode, [mcp] default_scope, [mcp.profiles.*] (R3)
internal/mcpserver/
├── scope.go              # effectiveScope, profile check, reply fields (R1, R11)
├── explain.go            # explain_scope (R9)
├── sources.go            # list_sources (R9)
├── server.go             # register 14 tools; Option for profile, resolver, normalizer
└── tools.go, due.go ...  # pass the effective scope to every read
internal/store/
├── migrations/0011_scope_mcp.sql
├── mcpread.go, agentread.go, candidates.go, due.go   # scope argument on reads (R4)
├── scope.go              # ListSources, ExplainSource, PurgePersonal, CountPersonal, DropItem
└── docs.go               # write with a decided scope in team-only mode (R6)
internal/collector/claudecode/, internal/collector/markdown/   # ScopeGate interface (R6)
internal/app/
├── cli.go                # memortex mcp --profile; team-only start check (R7)
├── scope.go              # gate from the last valid snapshot; purge after recompute (R6, R7)
├── run.go                # wiring of the gate, the purge and the refusals (R8)
└── status.go             # scope.mode, scope.items (R10)
internal/api/             # 403 team_only on write endpoints (R8)
internal/apiproto/        # ScopeStatus.Mode, ScopeStatus.Items (R10)
internal/tray/            # tooltip scope line, warning state (R10)
```

**Structure Decision**: The existing single-binary layout. The new code sits in the packages that
already own each concern. `mcpserver` keeps its dependencies `[search, store]`; `internal/app`
injects the path resolver and the origin normalizer (R9). The collectors get the gate as a small
interface (R6).

## Wiring and coverage notes

- Each User Story gets one end-to-end test through the real path (config → app → store → MCP or
  status), as `AGENTS.md` requires.
- New config keys (`instance.mode`, `mcp.default_scope`, the profiles) each get a test that fails
  when the caller ignores the key.
- The `team-only` gate gets a test that fails when a collector stores an item without asking the
  gate.
- The purge uses `batch_id` rules of `AGENTS.md` when it removes queued segments of a demoted
  source.

## Complexity Tracking

No constitution violations. Nothing to justify.
