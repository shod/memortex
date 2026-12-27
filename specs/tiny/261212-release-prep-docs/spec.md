# Tiny Fix: Release-prep docs for the open-source core

**Date**: 2026-12-12
**Type**: docs
**Branch**: docs/release-prep-docs
**Scope**: large — user chose tiny-fix (about 12 files, Markdown only, no Go code)

## What

Add the community and release documents that the public repository needs before the first
release `v0.1.0`. This closes the backlog issues #29, #26, #27, #30 and #40.

## Context

| File | Role |
|------|------|
| `SECURITY.md` | New — how to report a vulnerability (#29) |
| `CODE_OF_CONDUCT.md` | New — Contributor Covenant 2.1 by reference (#29) |
| `.github/CODEOWNERS` | New — `* @shod` (#29) |
| `.github/ISSUE_TEMPLATE/*` | New — bug report, feature request, `config.yml` (#29) |
| `.github/pull_request_template.md` | New — PR checklist (#29) |
| `CONTRIBUTING.md` | Change — links to `SECURITY.md` and `CODE_OF_CONDUCT.md` |
| `CHANGELOG.md` | New — Keep a Changelog format (#26) |
| `docs/release-policy.md` | New — stable vs RC, upgrade, rollback (#27) |
| `docs/releasing.md` | Change — changelog step, link to the release policy |
| `docs/installation.md` | Change — upgrade: running version check, backup (#30) |
| `README.md` | Change — Limitations section (#40), new doc links |
| `.goreleaser.yaml` | Context — `prerelease: auto`, changelog filters |
| `internal/version/version.go` | Context — `-ldflags -X` version stamping |
| `internal/app/status.go` | Context — `memortex status` prints `version` of the running daemon |

## Requirements

1. `SECURITY.md` asks for private reports through GitHub private vulnerability reporting
   (Security tab → "Report a vulnerability"). It does not contain an email address.
   It names the supported versions (the latest release) and says that collected text passes
   through `pkg/redact` before the database, an LLM, a log or an export.
2. `CODE_OF_CONDUCT.md` adopts the Contributor Covenant 2.1 with a link to the full text.
   Reports go to the maintainer through GitHub. No email address.
3. `.github/CODEOWNERS` has `* @shod`.
4. Issue templates: a bug report (version from `memortex version`, OS, steps, expected,
   actual, `memortex doctor` output) and a feature request. `config.yml` links security
   reports to `SECURITY.md`.
5. The PR template asks for: a Conventional Commits title, `mise run check` passed, tests in
   the same change, docs updated, no secrets or personal data.
6. `CHANGELOG.md` uses the Keep a Changelog format with an `Unreleased` section that describes
   the first public release. `docs/releasing.md` gets a step: move `Unreleased` to the new
   version before the tag. It says that GoReleaser writes the GitHub release notes from
   Conventional Commits and skips `docs`, `test`, `chore`, `ci`, `style`.
7. `docs/release-policy.md` covers: stable and RC (tag `vX.Y.Z` vs `vX.Y.Z-rcN`,
   `prerelease: auto`, Scoop and Homebrew get only stable), semantic versioning before 1.0,
   upgrade steps with the restart warning first, how to check the running version
   (`memortex version` for the binary, `memortex status` → `version` for the running daemon),
   a backup of `memortex.db` before an upgrade, rollback steps (stop, restore the old binary
   and the database copy, start), and version stamping with `-ldflags -X` in `internal/version`.
8. `docs/installation.md` → Upgrade: warning first that a replaced binary does not change a
   running daemon; a backup step for `memortex.db`; a check that `memortex status` shows the
   new `version` after the restart; a link to the release policy for rollback.
9. `README.md` gets a `## Limitations` section after `## Status`: sources are Claude Code,
   Codex and Markdown folders only; the MCP server uses stdio only (no HTTP transport);
   no graph view of cards; no autostart on Linux; macOS is a preview without `memortex-tray`;
   the programs are not code-signed. The Documentation list links the release policy,
   `SECURITY.md` and `CODE_OF_CONDUCT.md`.

## Plan

1. Add the security, conduct and owner files.
2. Add the issue and PR templates. Link the new files from `CONTRIBUTING.md`.
3. Add `CHANGELOG.md` and the changelog step in `docs/releasing.md`.
4. Add `docs/release-policy.md`. Link it from `docs/releasing.md`.
5. Update the upgrade steps in `docs/installation.md`.
6. Add the Limitations section and the doc links in `README.md`.

## Out of Scope

- Go code and GoReleaser config changes (#28 goreleaser tests is a separate task).
- A tool that generates `CHANGELOG.md` automatically.
- #94 and the privacy check of `CLAUDE.md`, `specs/`, `docs/design/`.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
