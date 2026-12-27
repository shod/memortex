# Code Review: Phase 2

**Date**: 2026-11-30
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (tasks T003-T009)
**Files reviewed**: 30
**Rules loaded**: memortex-review
**Rules not loaded**: none

Note: the full test run shows `TestDueCLIFiltersReachSharedCall` red. It is also red on the base
branch `034-scope-mcp-profiles` (a near-midnight date issue), so it is not a finding of this phase.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 1 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 1 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The "unknown project" reply lists project slugs without a scope filter

- **Category**: Security
- **File**: `internal/mcpserver/agenttools.go:137`
- **Problem**: `unknownProjectError` reads `st.ListProjects(ctx)` and puts the closest slugs into
  the reply. `ListProjects` has no scope argument, so it was not part of the T007/T008 scope
  reads. `get_project_summary` (lines 50, 57) and `get_decisions` (`internal/mcpserver/memory.go:63`)
  use this reply. When T012 passes a team scope, a project with only personal cards becomes
  "not found", but the error text still names personal-only project slugs. This breaks FR-016
  and the leak test of T011/T036 (SC-005).
- **Recommendation**: Add a scope argument to the project list read (or a new scoped read with
  constant SQL `AND (? = '' OR EXISTS (SELECT 1 FROM cards c WHERE c.project_id = p.id AND c.scope = ?))`),
  and pass the effective scope into `unknownProjectError` in T012. Add a store test for it now
  or record it in T011.

### [WARNING] A profile problem has no file, line and column

- **Category**: Spec compliance
- **File**: `internal/config/scope.go:120`
- **Problem**: `contracts/config-cli-api.md` says "An invalid value is an error with file, line
  and column … For a profile, only that profile is invalid". `buildMCPProfile` writes only a
  bare text to `MCPProfile.Problem` (for example `max_scope is required`). The position of the
  bad key is lost, so the later `mcp: profile "<name>": <problem>` message (T020) cannot point
  to the line.
- **Recommendation**: Pass `path` and `data` into `buildMCPProfile` and add the position of the
  profile key (or of the profile header for a missing key) to `Problem`, for example
  `config.toml:12:1: default_scope "all" is outside max_scope "team"`. Add the case to
  `TestMCPProfileProblems`.

### [INFO] A bad profile name fails the whole config load

- **Category**: Spec compliance
- **File**: `internal/config/scope.go:103`
- **Problem**: Possible mismatch. A name that breaks `[a-z0-9_-]{1,40}` or the name `default`
  returns an error and the config does not load. The contract says that for a profile only
  that profile is invalid; it lists only `instance.mode` and `mcp.default_scope` as load
  failures. The current choice is defensible (the name is structural), but it is not written
  in the contract.
- **Recommendation**: Confirm the intended behavior and write it in
  `contracts/config-cli-api.md`, or turn a bad name into a profile `Problem`.

### [INFO] The profile header search can match the wrong table

- **Category**: Correctness
- **File**: `internal/config/scope.go:152`
- **Problem**: `profileHeaderPosition` uses `strings.Contains(trimmed, name)`. For a bad name
  `a`, the header `[mcp.profiles.ab]` on an earlier line matches first, so the error points to
  the wrong line.
- **Recommendation**: Compare the exact header: the trimmed line equals `[mcp.profiles.<name>]`
  or `[mcp.profiles."<name>"]` (allow trailing spaces and a comment).

### [INFO] The new config keys and the scope rule have no production caller yet

- **Category**: Stack rules (memortex-review: wiring)
- **File**: `internal/config/config.go:837`
- **Problem**: `Config.InstanceMode`, `Config.MCPDefaultScope`, `Config.MCPProfiles`
  (lines 837-839), `DefaultProfile` (`internal/mcpserver/scope.go:36`) and `effectiveScope`
  (`internal/mcpserver/scope.go:95`) are set or defined, but only tests use them. Every store
  caller passes `""`. This is expected for the foundational phase (tasks.md: T012, T019, T020,
  T031, T032 wire them), but `quickstart.md` describes these keys, so this becomes CRITICAL if
  it is still unwired when Phase 3-5 end.
- **Recommendation**: In T012/T020, add the tests that fail when the caller ignores
  `[mcp] default_scope` and `--profile` (AGENTS.md "config key test").

### [INFO] The config template has no example of a client profile

- **Category**: Spec compliance
- **File**: `internal/config/template.toml:46`
- **Problem**: The template shows `[mcp] default_scope` but no `[mcp.profiles.<name>]` example
  with `max_scope` and `default_scope`. A user who reads only the template does not learn about
  profiles.
- **Recommendation**: Add a commented `# [mcp.profiles.docs-writer]` block. The template key test
  lists only tagged fields, so check that the test still passes (or extend it), and cover it in
  T048.

### [INFO] Two ways to normalize "all"

- **Category**: Maintainability
- **File**: `internal/store/mcpread.go:208`
- **Problem**: `readScope` maps `all` to `""` in the store, and `effectiveScope` returns `all` as a
  valid effective scope in `mcpserver`. An unknown value (for example `work`) passes through
  `readScope` and gives an empty result, which fails closed and is correct. But the store has
  no shared constant with `mcpserver` for the scope values, so a rename in one place is easy to
  miss.
- **Recommendation**: Optional: keep the scope value constants in one place (for example
  `store.ScopeAll`, `store.ScopeTeam`, `store.ScopePersonal`) and use them in `mcpserver` and
  `config`.

## Positives

- All new SQL stays constant and uses `AND (? = '' OR c.scope = ?)`; dynamic parts are only
  placeholders (gosec G202 safe).
- `CardDetail` returns the same `ErrNotFound` for a hidden card and a missing card, which
  prepares FR-013.
- `LinkMarks` and the related-card query drop links to cards outside the scope, so marks and
  related lists do not name hidden cards (FR-014).
- `ProjectBySlugFold` and `ProjectSummary` treat a project without a card in the scope as not
  found (FR-016), and every count and limit inside the summary counts only rows of the scope.
- `effectiveScope` fails closed on an unknown ceiling, and the warning text is a fixed constant
  (research R11) with no collected text.
- The store scope tests use one shared seed helper, cover `""`, `all`, `personal` and `team` for
  every read, check that limits count only rows of the scope, and use explicit UTC dates.
- The `scope` field reaches every item type (`ShortCard`, `FullCard` related cards,
  `LatestCard`, `DecisionItem`, similar-feature group members) through the store rows.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/034-scope-mcp-profiles/reviews/phase-2-workflow-kit-review.md
