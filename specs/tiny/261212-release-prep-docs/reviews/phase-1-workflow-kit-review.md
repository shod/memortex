# Code Review: Phase 1

**Date**: 2026-12-12
**Feature**: specs/tiny/261212-release-prep-docs
**Scope**: git diff docs/release-prep-docs...HEAD (commits cccc260..a8beb8d, tasks T001–T008 and the
round-1 fix commit a8beb8d)
**Files reviewed**: 13 (files under `specs/tiny/261212-release-prep-docs/reviews/` are ignored)
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 2 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Round-1 findings: status

- [CRITICAL] Tray "Exit" does not stop the daemon: **fixed**. `docs/installation.md:228-234` and
  `docs/release-policy.md:69-72`, `:90-91` now warn that closing `memortex-tray` does not stop the
  daemon and give working ways to stop it (`Ctrl+C`, Task Manager / `taskkill`, `pkill`). The
  steps check `running: false` before the backup. The backup and the rollback now include
  `memortex.db-wal` and `memortex.db-shm` (WAL mode, `internal/store/store.go`).
  `running` comes from an OS file lock (`internal/app/status.go:366-368`; `LockFileEx` / `flock`
  in `internal/platform`), so a killed daemon shows `running: false`.
- [INFO] CHANGELOG MCP tools: **fixed**. `CHANGELOG.md:15-17` lists the 14 tools that
  `internal/mcpserver/server.go:299-387` registers.
- [INFO] macOS autostart: **fixed**. `README.md:173` says "Linux and macOS have no autostart at login."
- [INFO] "An older version cannot open the upgraded database": **fixed** with the schema condition
  (`docs/installation.md:252-253`).
- [INFO] Rollback for package-manager installs: **fixed** with a warning (`docs/release-policy.md:87-88`).
- [INFO] SECURITY.md "all data stays local": **fixed** (`SECURITY.md:3-5`, `:42-43`); see a new
  INFO on the exchange wording below.
- [INFO] "logon" vs "login": **fixed** in the new text (`docs/release-policy.md:79`).
- [INFO] Code of conduct reports through the vulnerability form: **not changed**; carried over below.

## Findings

### [WARNING] On Windows, agent MCP servers (`memortex.exe mcp`) block the upgrade, and `taskkill` ends them

- **Category**: Correctness (memortex-review: documented behavior in the user guide)
- **File**: `docs/installation.md:225-236`, `docs/release-policy.md:70-74`
- **Problem**: The agents run the MCP server as `memortex.exe mcp` (`docs/mcp-setup.md:21`, `:33`).
  These are long-lived `memortex.exe` processes while Claude Code or Codex is open. The steps
  stop only the daemon and the three interfaces. On Windows, a user who stops the daemon with
  `Ctrl+C` and keeps the agents open cannot replace `memortex.exe` in step 5 (the warning at
  `docs/installation.md:225` says a running program cannot be replaced). The other option,
  `taskkill /IM memortex.exe /F`, ends every `memortex.exe`, so the agents silently lose the
  memortex tools until the agent restarts the MCP server. `pkill -x memortex` on Linux and macOS
  also ends the MCP servers. The doc does not say either thing. Windows is the main platform, and
  an open agent is the normal state, so this is the common case.
- **Recommendation**: Add one step before the upgrade: close the agent sessions (Claude Code,
  Codex) that use the memortex MCP server, or say that the `taskkill` / `pkill` command also ends
  their MCP servers and that the agents need a restart after the upgrade. Use the same text in
  `docs/release-policy.md` "Upgrade" and "Roll back".

### [INFO] The status output does not show the literal text `running: false`

- **Category**: Correctness
- **File**: `docs/installation.md:236`, `docs/release-policy.md:74`, `docs/release-policy.md:93`
- **Problem**: `StatusReport.WriteText` pads the key column to the longest key
  (`internal/app/status.go`, `fmt.Fprintf(&b, "%-*s %s\n", width, e.key+":", e.value)`), so the
  real line is `running:` followed by several spaces and `false`. A user who searches for the
  exact text `running: false` does not find it. The meaning is still clear.
- **Recommendation**: Write "Check that the `running` line shows `false`."

### [INFO] Card exchange goes through a shared cloud folder, not straight to "your own other machines"

- **Category**: Security
- **File**: `SECURITY.md:4-5`, `SECURITY.md:42-43`
- **Problem**: The round-1 fix says the cards "that card exchange sends to your own other
  machines". Card exchange writes the cards to a shared folder, for example OneDrive
  (`docs/features.md:222`, `docs/setup.md:149-150`, `docs/prd.md` FR-84). The cloud provider of
  that folder also stores the cards. A security policy should name that third party, as it names
  the LLM provider.
- **Recommendation**: Write "the cards that card exchange writes to the sync folder you configure
  (for example a cloud drive), for your other machines".

### [INFO] Code of conduct reports go through the vulnerability report form (carried over from round 1)

- **Category**: Security
- **File**: `CODE_OF_CONDUCT.md:36-37`
- **Problem**: The private channel for conduct reports is the GitHub security advisory form,
  which is made for vulnerabilities. A conduct report then becomes a draft security advisory.
  `https://github.com/shod` gives no private contact. The file has no email address, as
  Requirement 2 asks.
- **Recommendation**: Accept as a known trade-off, or add one line that says the maintainer also
  accepts conduct reports through this form.

## Checks that passed

- **Facts against code and config**: `prerelease: auto` (`.goreleaser.yaml:104`), the changelog
  `exclude` filters `^docs`, `^test`, `^chore`, `^ci`, `^style` (`.goreleaser.yaml:92-97`) and the
  Scoop/Homebrew `skip_upload: ... auto` match the docs. The `-ldflags -X
  github.com/shod/memortex/internal/version.Version=...` path, the default `dev` and the output
  format `memortex 0.1.0 (abc1234, ...)` match `internal/version/version.go`. `memortex status`
  prints `running` and, for a running daemon, `version` from `run.json`
  (`internal/app/status.go:366-374`, `:1293-1303`). MCP is stdio only (`internal/app/mcp.go:56`).
  The tray menu has only "Restart daemon" and "Exit" (`internal/tray/shell_systray.go:70-71`),
  so the new tray warning is correct. The daemon handles `SIGTERM` (`internal/app/run.go:219`), so
  `pkill` stops it cleanly. A hard `taskkill /F` is safe for the backup because the steps copy
  the WAL and SHM files too. Every CLI command in `CHANGELOG.md` exists in `internal/app/cli.go`.
- **No email address or example credential**: a scan of all added lines finds no email address,
  no `user:password@host`, and no personal or work identifier. The only `@` mention is `@shod` in
  `.github/CODEOWNERS`.
- **Enterprise markers**: `CONTRIBUTING.md` keeps its four export marker
  pairs (lines 35-56) and `docs/releasing.md` keeps its two blocks (lines 13-16 and 56-142). The
  diff does not touch a marker line or marked content. No added line outside the markers mentions
  the Enterprise module folder, Enterprise, the Enterprise workflows, the case router or the EE MCP tools. The one "workflow"
  hit is the GitHub Actions `release` workflow (`docs/releasing.md`).
- **Spec coverage**: Requirements 1-9 each have matching text in the changed files.
- **memortex-review rules**: no Go code, migration, parser, config key or test changed. The
  wiring rule applies to the documented upgrade behavior above.

## Positives

- The round-1 CRITICAL fix is complete: the warning comes before the steps, and the user checks
  `running` before the backup.
- The backup and the rollback now handle the WAL files, so a rollback restores a consistent
  database.
- The rollback has a clear warning for Scoop and Homebrew users.
- The CHANGELOG tool list now matches the registered core MCP tools exactly and names no
  Enterprise tool.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/tiny/261212-release-prep-docs/reviews/phase-1-workflow-kit-review.md
