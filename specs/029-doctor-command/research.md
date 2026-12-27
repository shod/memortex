# Research: Doctor command

All items from the Technical Context are resolved. No `NEEDS CLARIFICATION` remains.

## R1. How to test the write path without a trace

- **Decision**: add `POST /doctor/probe`. In the daemon, one writer transaction inserts a probe row,
  reads it back, and rolls back. The answer tells which step passed.
- **Rationale**: the single-writer rule (constitution IV) forbids a write from the CLI. A real
  `POST /notes` leaves a card, and no card delete route exists (card removal is issue #39).
  A rolled-back write proves the token, the daemon, the writer connection and the database
  permission. This is the failure that `engram` missed.
- **Alternatives**: (a) `POST /notes` with a marker project and later delete: needs a delete route
  and leaves a trace if the delete fails. (b) `DeleteCard` through a new route: widens the API for
  one check and collides with #39. (c) write test in the CLI: breaks the single-writer rule.

## R2. Where the schema version comes from

- **Decision**: the doctor reads `PRAGMA user_version` through a read-only open of the database file
  in `internal/app` and compares it with `store.SchemaVersion`. The result enters the engine as a
  `Deps` function. It works also when the daemon is stopped.
- **Rationale**: `GET /status` has no schema field. A read-only open does not break the single writer.
- **Alternatives**: add `schema_version` to `/status`: it works only with a running daemon, and the
  doctor must still report a database problem when the daemon is down.

## R3. How to find the MCP entry of Claude Code

- **Decision**: the Claude Code adapter reads `~/.claude.json` (key `mcpServers`, user scope, and
  `projects.<path>.mcpServers`) and a `.mcp.json` in the working folder. It looks for an entry whose
  command is a `memortex` binary with the argument `mcp`. It checks that the command path exists and
  is a file.
- **Rationale**: `docs/mcp-setup.md` documents `claude mcp add --scope user`, which writes to
  `~/.claude.json`. Reading files is fast and needs no `claude` binary.
- **Alternatives**: run `claude mcp list`: slow, needs the binary, and can start servers.
- **Note**: the adapter returns the location it read, so `init` can write to the same place.

## R4. MCP handshake

- **Decision**: start the command from the entry (not a guess) with the MCP Go SDK client and
  `CommandTransport`. Call `initialize` and `tools/list`. Pass when the list has at least the core
  tools. Stop the child process at the end, also on timeout.
- **Rationale**: this is what an agent does. It catches a binary that starts but does not speak MCP.
- **Alternatives**: only check that the file exists: that is the config-only check the issue rejects.

## R5. Session-start hook check

- **Decision**: read `hooks.SessionStart` in `~/.claude/settings.json`. Find the command with
  `memortex` in it. Run it with a time limit in a temporary working folder. Exit 0 is OK. Exit 1 or 2
  with the known messages `unknown project` or `no project` is OK with a note (the hook works, the
  folder has no project). A start error, `store not found` or a time-out is FAIL. A missing hook is
  WARN: the hook is optional (docs/session-start-hook.md).
- **Rationale**: the exit codes come from `docs/session-start-hook.md`.
- **Alternatives**: parse the command only: does not prove that it runs.

## R6. `cleanupPeriodDays`

- **Decision**: export the existing `retentionProblem` of `internal/collector/claudecode` as
  `RetentionProblem` and call it from `app`. WARN when the problem string is not empty.
- **Rationale**: the daemon already has this logic and the same wording. One source of truth.
- **Alternatives**: copy the logic into `agents`: two places can drift.

## R7. Collector activity in the last 7 days

- **Decision**: use `GET /sources`. WARN when no enabled source has a successful sync with a
  processed session in the last 7 days. If `SyncInfo` lacks a field for this, read the newest
  segment time from a read-only database query in `app` (same open as R2).
- **Rationale**: no new API surface when `/sources` is enough. The data lives in the store.
- **Alternatives**: scan `~/.claude/projects` for files: it checks Claude Code, not the collector.

## R8. LLM check

- **Decision**: without `--llm`, the check is SKIP and no provider method is called. With `--llm`,
  call `Provider.Ready` and then one `Provider.Call` with a tiny prompt and a low token limit. Show
  the provider name and never the key.
- **Rationale**: `Ready` is free but does not prove the key works. The paid call does (spec US3).
- **Alternatives**: `Ready` only: it would say OK with a wrong key.

## R9. Time limits and failure isolation

- **Decision**: `doctor.Run` gives each check its own `context.WithTimeout` (5 s; MCP and hook 8 s)
  and recovers from a panic in a check. A timeout or panic gives FAIL for that check only.
- **Rationale**: FR-014 and FR-015.

## R10. Dependency order of checks

- **Decision**: fixed order: daemon, database, agent entry, MCP handshake, write probe, hook,
  retention, collector, LLM. A check that needs the daemon returns FAIL with the hint
  "start the daemon" when the daemon check failed. It does not return OK and does not run a
  doomed call.
- **Rationale**: the user sees one root cause. SKIP is used only for "not applicable" (no agent,
  no `--llm`).

## R11. Output safety

- **Decision**: only `report.go` writes to the user. It passes every message and hint through
  `redact` and prints only the API address, never the token. Check code never receives the token
  value; the API call is made inside a `Deps` function.
- **Rationale**: one place to test (SC-004).

## R12. Reuse by `init` (#33)

- **Decision**: `agents.Agent` has `Detect`, `MCPEntry`, `Hook` and `RetentionPath` methods that
  only read. `init` later adds write methods to the same interface. `doctor` keeps only the read side.
- **Rationale**: FR-016.
