# Code Review: Phase 5 (Polish — docs and the phase 4 review fix)

**Date**: 2026-11-16
**Feature**: specs/024-config-first-run
**Scope**: git diff 024-config-first-run...HEAD (commits T017, T018 and `fix(024)` 2c6d1fa)
**Files reviewed**: 8 (`docs/setup.md`, `docs/design/architecture.md`, `internal/app/run.go`, `internal/app/run_config_test.go`, `internal/config/template.go`, `internal/config/template_test.go`, `internal/tui/status.go`, `internal/tui/status_info_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: `spec.md` (FR-001…FR-016), `tasks.md` (Phase 5), `contracts/ui-info.md`, `contracts/config-template.md`, `reviews/phase-3-*.md`, `reviews/phase-4-*.md`, `AGENTS.md`, `CLAUDE.md`, and the related code (`internal/config/paths.go` `DefaultPaths`, `internal/config/config.go` `Resolve`, `internal/config/template.toml`, `internal/app/cli.go` `newFlagSet` and the command list, `internal/apiproto/types.go` `DaemonInfo`).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] "Change a setting" steps do not say to uncomment the table header line

- **Category**: Spec compliance
- **File**: `docs/setup.md:215-220`
- **Problem**: Step 2 says: remove the `#` sign and the space at the start of the setting line. This is enough only for the top-level keys (`data_dir` … `panel_port`). The keys `worktree_roots`, `obsidian_dir`, `name`, `dir`, `import_*`, `export_projects` are in tables (`# [projects]`, `# [export]`, `# [instance]`, `# [sync]` in `internal/config/template.toml:29-52`). `contracts/config-template.md` rule 3 says: uncomment the key line "plus its table header line when it is in a table". A user who follows the general steps for `obsidian_dir` gets a top-level key, which is a config error (unknown key), or the key lands in the wrong table. Only the exchange example (`docs/setup.md:222-227`) names the header line. The template header (`template.toml:3`) has the same short text, but the template is outside this phase.
- **Recommendation**: Add one step to "Change a setting", for example: "2. If the setting is in a table (a line such as `# [sync]` above it), also remove the `#` sign and the space at the start of the table line." Keep the exchange steps as they are.

### [INFO] The Linux row says "not set", the code also falls back on an empty variable

- **Category**: Spec compliance
- **File**: `docs/setup.md:210`
- **Problem**: `DefaultPaths` (`internal/config/paths.go:45`) uses `~/.config` when `XDG_CONFIG_HOME` is unset **or empty**. The doc says "when the variable is not set". The text is close enough for most users. Also, the code uses the XDG rule on every non-Windows system (for example macOS); the table names only Linux.
- **Recommendation**: Optional. Write "when the variable is not set or empty". Name "Linux and other systems" only if macOS is a target.

### [INFO] Phase 5 docs tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/024-config-first-run/tasks.md:96-97`
- **Problem**: T017 and T018 have commits on the branch, but their check boxes are still `- [ ]`. T001–T016 are `- [x]`. Possible: phase-runner marks them at the end of the phase.
- **Recommendation**: Mark T017 and T018 as `[x]` when the phase closes.

### [INFO] Fix commit tags do not name the change source

- **Category**: Maintainability
- **File**: `internal/tui/status.go:140`, `internal/tui/status_info_test.go:177`
- **Problem**: The stale fix changed the line, but the comment still says only `@modified-by T015` with a free-text tail after the `@spec` tag (`@spec FR-012; no block while ...`). A tag parser that reads `@spec` to the end of the line can take `FR-012;` and the text as part of the tag. The new test uses `@created-by review-024-phase-4`, which is not a task ID; the other tests use task IDs.
- **Recommendation**: Put the reason in a separate comment line and keep `@spec FR-012` alone. Use one agreed tag form for review fixes (for example `@modified-by review-024-phase-4` on the production line too).

### [INFO] setup.md title and early sections stay in Russian

- **Category**: Maintainability
- **File**: `docs/setup.md:1`
- **Problem**: The title "First run on Windows" (originally in Russian) and sections 1–7 are Russian. The new section 11 is English and also covers Linux, so the title is no longer correct. The AGENTS.md rule asks to translate only the blocks you change, so this is not a violation of this phase.
- **Recommendation**: Optional. Open a backlog issue to translate `docs/setup.md` and rename it to a neutral title, for example "Setup".

## Checked and correct

- **Default paths**: Windows `%APPDATA%\memortex\config.toml` and Linux `$XDG_CONFIG_HOME/memortex/config.toml` / `~/.config/memortex/config.toml` match `DefaultPaths` (`internal/config/paths.go:25-53`).
- **Override**: `--config` (`internal/app/cli.go:295`, works before and after the command name) and `MEMORTEX_CONFIG` (`internal/config/config.go:570`, priority flag > env > default) match the doc. `run` calls `EnsureFile(cfg.ConfigPath, ...)` with the resolved path, so "the daemon creates the file at that path" is correct.
- **Only `run` creates the file**: `config.EnsureFile` has one production caller (`internal/app/run.go:361`); `TestClientsDoNotCreateConfig` covers the clients.
- **Template text**: the doc matches `template.toml`: all lines are comments, "remove `# `" wording, restart after a change, `[instance] name = "home-pc"` and `[sync] dir = 'C:\Users\me\OneDrive\memortex-sync'` are the same example values. The exchange steps uncomment the headers in the right order.
- **Status info bullet** in `architecture.md` lists the same fields as `apiproto.DaemonInfo` (config path, exists, data folder, log path, token path only, API port, instance name, sync folder) and links `contracts/status-info.md`. The touched configuration row is translated to English (AGENTS.md rule).
- **Doc style**: English, short sentences, imperative numbered steps with one action each, the warning stands before the steps.
- **Stale fix** (`internal/tui/status.go:140`): with `m.stale` the info block is not drawn and the normal warnings area comes back, as `contracts/ui-info.md` "Both" asks (no info block while the daemon is unavailable). The TUI and the panel now behave the same. `TestInfoBlockHiddenWhenStale` opens the block, drops the connection with `apiclient.ErrNotRunning`, checks `m.stale`, and checks that no info line stays. The phase 4 WARNING is closed.
- **`@spec` tags** in the fix commit match `spec.md`: `run.go` FR-001/005/006/007/008; `EnsureFile` FR-001/005/006; `link` and the temp-file/link-failure tests FR-006 (no half-written file); the keep-existing and folder-at-path tests FR-005; `TestRunDaemonCreatesMissingConfig` FR-001 + FR-008 (info log line); `TestRunDaemonConfigNotCreated` FR-007; `TestRunDaemonKeepsExistingConfig` FR-005.

## Positives

- The setup section gives both a general procedure and a concrete exchange example with a TOML block.
- The fix commit closes the phase 4 WARNING with a small change and a focused test.
- The tag corrections make the FR-005 (do not change) and FR-006 (atomic write) split clear and consistent.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/024-config-first-run/reviews/phase-5-workflow-kit-review.md
