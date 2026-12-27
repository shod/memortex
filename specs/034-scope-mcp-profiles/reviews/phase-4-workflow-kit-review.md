# Code Review: Phase 4

**Date**: 2026-11-30
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (T017-T022, 6 commits)
**Files reviewed**: 11 source and test files (plus 41 golden files in `internal/mcpserver/testdata/scope_compat/`)
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The profile name goes to a debug stderr line, not to a defined "MCP usage log"

- **Category**: Spec compliance
- **File**: `internal/app/mcp.go:79` (contract: `specs/034-scope-mcp-profiles/contracts/config-cli-api.md:37`)
- **Problem**: The contract says "The chosen profile name goes to the MCP usage log". The MCP
  process has no usage log. Usage reports go to the daemon as card ids only. T020 writes
  `mcp session profile=<name>` with `logger.Debug` to stderr. With the default `log_level = info`,
  this line never appears, so an operator cannot see which profile a session used. The test
  `TestMCPSessionLogHoldsProfileName` sets `MEMORTEX_LOG_LEVEL=debug`, so it does not show this.
  T036 (Phase 6) also says "read the MCP usage log of the session". That task now depends on an
  undefined term. The implementation is safe (no call arguments, the name passed the name rule),
  but it does not clearly meet the contract.
- **Recommendation**: Make a decision and record it in the contract and in T036. Option A: define
  "MCP usage log" as the session stderr log and write the line at `info` level. Option B: add the
  profile name to the usage report that goes to the daemon, so the daemon log holds it. Do not
  leave the contract term undefined.

### [INFO] rate_card checks the ceiling, while FR-008 reads as default ∩ ceiling

- **Category**: Spec compliance
- **File**: `internal/mcpserver/ratecard.go:128`
- **Problem**: The code follows the orchestrator decision: `rate_card` checks the card against
  `max_scope`. The fail-closed path is correct: with an unavailable store, only the ceiling `all`
  goes to the daemon (`ratecard.go:126`). But FR-012 says "an item outside the effective scope", and
  FR-008 defines the effective scope of a call without `scope` as `default_scope` ∩ `max_scope`.
  With `max_scope: all, default_scope: team`, a client can rate a personal card that its search
  without `scope` does not show. This is not a leak, because the ceiling allows personal. It is a
  decision that the spec text does not show.
- **Recommendation**: Record the decision in `research.md` or as a note in FR-012: "`rate_card` has
  no `scope` argument; it uses the ceiling". This keeps the later leak tests (T036) consistent.

### [INFO] A bad profile name gives a message outside the contract format

- **Category**: Spec compliance
- **File**: `internal/app/mcp.go:193`
- **Problem**: The contract format is `mcp: profile "<name>": <problem>`. A name that fails the
  name rule gives `mcp: profile name is not valid`. This follows the orchestrator decision (do not
  echo an untrusted name). The exit code is 2 and no tool is served, so FR-011 holds. The contract
  text does not show this case.
- **Recommendation**: Add one line to `contracts/config-cli-api.md`: a name that fails the name
  rule gives the fixed message `mcp: profile name is not valid`.

### [INFO] Possible invalid default profile when `MCPDefaultScope` is empty

- **Category**: Correctness
- **File**: `internal/app/mcp.go:189`, `internal/mcpserver/scope.go:36`
- **Problem**: `newMCPServer` adds the built-in profile only when `cfg.MCPDefaultScope != ""`
  (`mcp.go:107`), with the comment "a hand-built config without the key keeps the server default".
  `resolveMCPProfile` has no such guard. It always returns `DefaultProfile(cfg.MCPDefaultScope)`,
  and `newMCPCommandServer` always passes it with `WithProfile`. With an empty value,
  `DefaultScope` is `""`, and `effectiveScope` returns `ErrInvalidScope` for every call without
  `scope`. `config.Resolve` sets `all` (`internal/config/config.go:838`), so production is not
  affected. The failure is closed, not open. But the two paths disagree, and a hand-built config in
  a test gives a confusing error.
- **Recommendation**: Normalize `""` to `all` in one place, for example in `DefaultProfile`. Then
  remove the guard in `newMCPServer`.

### [INFO] `WithDefaultScope` has no production caller now

- **Category**: Maintainability
- **File**: `internal/mcpserver/server.go:161`
- **Problem**: The app now uses `WithProfile(DefaultProfile(...))` for the instance default.
  Only `internal/mcpserver/scope_tools_test.go` calls `WithDefaultScope`. Two options set the same
  thing, and the precedence rule ("WithProfile wins") must stay in sync with `profile()`.
- **Recommendation**: In a later cleanup, replace the test calls with `WithProfile` and remove
  `WithDefaultScope`. Alternatively, keep it and mark it as a test or compatibility helper.

## Rule checks with no finding

- Wiring: `--profile` has a real caller (`registerMCPFlags` → `newMCPCommandServer` →
  `mcpCommand`). `[mcp] default_scope` reaches the server through `DefaultProfile`. The profile is
  resolved before the server starts, so a bad profile serves no tool (checked by
  `TestMCPProfileMissingExitsWithUsageError` and `TestMCPProfileInvalidExitsWithUsageError`).
- Config key tests: `TestMCPProfileFlagAppliesCeiling` fails when the command ignores `--profile`.
  `TestMCPNoProfileUsesInstanceDefaultScope` fails when the command drops `default_scope`.
- Scope fail closed: an unknown ceiling allows nothing (`scope.go:114-117`). `rate_card` fails
  closed below `all` when the store does not open. Every data tool goes through `resolveScope` and
  `profile()`. `TestProfileTeamCeilingNeverReturnsPersonal` covers 9 data tools × 4 scope values.
- Secrets: the session log line holds only the profile name. The test checks that a call argument
  does not reach stderr. Profile problem texts come from the user's own config, not from collected
  text.
- End-to-end: `TestMCPProfileTeamCeilingEndToEnd` goes from a real `config.toml` through
  `config.Resolve` and `newMCPCommandServer` to a real store with collected cards. It has a control
  run without a profile.
- SC-004: the golden files come from the pre-feature commit, and the recorder refuses replies with
  `effective_scope`. This is a real regression baseline.
- Tests: no fixed port, no real LLM. Temp dirs use `os.MkdirTemp("", "kb")`. No migration changed.

## Positives

- The profile is resolved before `signal.NotifyContext` and before the server exists. This is a
  clean way to meet "serve no tool" in FR-011.
- `WithProfile` stores a pointer, so "not set" and "set to a zero profile" are different states.
  A zero profile fails closed through the unknown-ceiling rule.
- The golden compat test documents how to record the files again and protects itself against a
  wrong recording.
- The E2E test has a control case, so a pass cannot happen by accident.
- The refactor of `mcp_scope_e2e_test.go` into `mcpScopeFixture` lets the US1 and US2 tests share
  one fixture builder, as AGENTS.md asks.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/034-scope-mcp-profiles/reviews/phase-4-workflow-kit-review.md
