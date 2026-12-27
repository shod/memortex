# Code Review: Phase 3

**Date**: 2026-11-30
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (T010-T016, 7 commits)
**Files reviewed**: 19
**Rules loaded**: memortex-review
**Rules not loaded**: none

Context from the orchestrator (accepted, not findings):

- `TestDueCLIFiltersReachSharedCall` is red on the base branch too (near-midnight date issue).
- The `scope` argument has no JSON-schema enum; an invalid value gives the tool error
  `scope must be personal, team or all` (T012 asks for a jsonschema description only).
- The allowlist warning shows only for the bundle states `invalid` and unknown states, not for
  `none`, to keep SC-004.
- `rate_card` reads the store with the effective scope before the daemon call and fails closed
  when the store cannot open and the scope is not `all`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 1 | 0 |
| **Total** | **0** | **2** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `[mcp] default_scope` is not wired into the real MCP server

- **Category**: Stack rules (memortex-review: Wiring)
- **File**: `internal/app/mcp.go:74`
- **Problem**: `mcpserver.WithDefaultScope` (`internal/mcpserver/server.go:158`) has no caller
  outside tests. `newMCPServer` does not pass `cfg.MCPDefaultScope`, so `memortex mcp` always
  uses the default `all` for a call without `scope`, whatever the config says. T010 states
  "a call with no scope uses `[mcp] default_scope`", but only the unit test with the option set
  by hand proves it. The planned wiring is in Phase 4 (T018/T020: "`mcp` with no flag uses the
  built-in `default` profile with `[mcp] default_scope`"), so this is not CRITICAL now. The
  quickstart Scenario 1 passes `scope: team` explicitly and does not depend on the key.
- **Recommendation**: In Phase 4, pass the config value into the server in `newMCPServer`
  (through `WithProfile(DefaultProfile(cfg.MCPDefaultScope))` or `WithDefaultScope`). Add an
  app-level test that sets `default_scope = "team"` in the config, calls `search` without
  `scope` and expects `effective_scope: team`; the test must fail when the caller drops the key.

### [WARNING] Quickstart Scenario 1 claims more than the end-to-end test does

- **Category**: Test quality
- **File**: `specs/034-scope-mcp-profiles/quickstart.md:23`
- **Problem**: The quickstart says "the MCP end-to-end test over the control set calls every
  data tool with `scope: team` and counts 0 personal items (SC-001)". The test
  `internal/app/mcp_scope_e2e_test.go` (`TestMCPScopeTeamSearchControlSet`) calls only `search`.
  The other eight data tools are covered by unit tests in `internal/mcpserver/scope_tools_test.go`,
  not through config → collector → scope runner → `memortex mcp`. AGENTS.md asks that each
  behavior in `quickstart.md` has a test. Steps 4-5 of Scenario 1 (`get_card` with a personal
  id under `team` gives the same reply as a missing id) are also only unit-tested.
- **Recommendation**: Either extend the end-to-end test to loop over all nine data tools with
  `scope: team` (and add the `get_card` not-found step), or change the quickstart text to name
  the tests that really cover each step.

### [INFO] `rate_card` uses the profile default scope, not the ceiling

- **Category**: Correctness
- **File**: `internal/mcpserver/ratecard.go:126`
- **Problem**: Possible usability issue. `cardHiddenFromScope` resolves the scope with an empty
  request, so it uses `default_scope`. With `default_scope = "team"` and `max_scope = all`, an
  agent can see a personal card with `search` + `scope: all`, but `rate_card` on that card gives
  "card not found". FR-012 says "outside the effective scope", so the code follows the letter of
  the spec; the contract table says write tools "obey the ceiling", which reads as `max_scope`.
- **Recommendation**: Decide which rule is meant (ceiling or default) and write it in
  `contracts/mcp-tools.md`. If the ceiling is meant, resolve with `p.MaxScope` as the request.

### [INFO] Contract still shows an enum and an `invalid_scope` code

- **Category**: Spec compliance
- **File**: `specs/034-scope-mcp-profiles/contracts/mcp-tools.md:10`
- **Problem**: The contract shows `"enum": ["personal", "team", "all"]` and an `invalid_scope`
  error code. The code (orchestrator decision 1) has a description only and returns the plain
  text `scope must be personal, team or all` (`internal/mcpserver/server.go`, `errorText`). The
  behavior is fine, but the contract and the code now differ.
- **Recommendation**: Update the contract to match the decision, so later phases and the docs
  do not re-introduce the enum.

### [INFO] Allowlist state `none` gives no warning — contract text differs

- **Category**: Spec compliance
- **File**: `internal/mcpserver/server.go` (`allowlistUsable`, near line 424)
- **Problem**: FR-017 and the contract say the warning appears when the allowlist state "is not
  `ok`". The code also treats `none` and `""` as usable (orchestrator decision 2, for SC-004).
  The behavior is deliberate; the written rule is not updated.
- **Recommendation**: Add one line to `contracts/mcp-tools.md` (or `research.md`) that `none`
  (no bundle) gives no warning.

### [INFO] `list_due` scope suffix lands on an item line; test regex accepts it on every line

- **Category**: Test quality
- **File**: `internal/app/due_scope_controlset_test.go:126`
- **Problem**: `formatDueText` has no header line, so `withScopeSuffix` appends
  the text `(scope: team)` (after one space) to the first item line. This follows the contract, but a client that parses
  item lines now sees a different first line. The changed regex `dueControlLineRe` accepts the
  suffix on any item line, not only the first, so a bug that adds it to every line would pass.
- **Recommendation**: Possibly add a header line to the `list_due` text, or check in the test
  that only line 1 has the suffix.

## Positives

- Every data tool resolves the scope first and passes `sc.Effective` down to every store read
  (`ProjectBySlugFold`, `ProjectSummary`, `LinkMarks`, `RecentCards`, `DecisionRows`,
  `CardDetail`, `ActiveProjects`, `search.Query.Scope`), so marks and related links do not leak
  hidden cards (FR-014).
- Hidden and missing ids share one not-found path in the store (`CardDetail`) and in
  `rate_card`, and the leak tests compare the replies byte for byte (FR-013).
- `unknownProjectError` now lists only projects with a card in the scope (`ListProjectsInScope`),
  so the "did you mean" list does not leak a hidden project name (FR-016).
- `about_me` under `team` drops both the profile entries and the profile path hint (FR-015).
- Scope errors fail closed: an unreadable `scope_state`, an unknown ceiling and a store that does
  not open under a narrowed scope all give no items. Error text names only scope values.
- `ListProjectsInScope` uses a constant query with bound parameters (no G202 issue).
- The end-to-end test runs the real collector, carder (fake provider), scope runner and MCP
  server over an in-memory transport, and checks that `scope: all` returns the personal card, so
  the empty team result is not an accident.

REVIEW_RESULT: critical=0 warning=2 info=4 report=specs/034-scope-mcp-profiles/reviews/phase-3-workflow-kit-review.md
