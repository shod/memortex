# Tiny Fix: Test the release config

**Date**: 2026-12-13
**Type**: test
**Branch**: test/release-config-tests
**Scope**: small
**Issue**: #28

## What

Add Go tests that read `.goreleaser.yaml` and `.github/workflows/release.yml`. A broken release
config then fails in CI before a tag, not during the release. `goreleaser check` validates only
the schema; it does not check the binaries, the platforms or the version stamp that this project
needs.

## Context

| File | Role |
|------|------|
| `internal/version/release_config_test.go` | New — release config checks and tests |
| `internal/version/version.go` | Context — the ldflags target `Version`, `Commit`, `BuildDate` |
| `.goreleaser.yaml` | Context — the file under test |
| `.github/workflows/release.yml` | Context — the file under test |
| `docs/releasing.md` | Change — one paragraph about the test |

The test lives in `internal/version` (external test package `version_test`), because the
ldflags of every build target this package.

## Requirements

1. Builds: `memortex`, `memortex-tui` and `memortex-panel` build for exactly windows/amd64,
   linux/amd64 and darwin/arm64. `memortex-tray` builds for exactly windows/amd64 and
   linux/amd64. The Windows tray build has `-H=windowsgui`. Each `main` folder exists.
2. Environment: `CGO_ENABLED=0` and `GOWORK=off`.
3. Version stamp: every build sets `internal/version.Version`, `.Commit` and `.BuildDate`
   with the module path from `go.mod`. The test references the three variables, so a rename
   breaks the test build.
4. Archives: `tar.gz` by default and `zip` for Windows. The archive files (`LICENSE`,
   `README.md`, `docs/installation.md`) exist.
5. Checksums: `checksums.txt` with `sha256`, not disabled.
6. Changelog: the exclude filters match `docs`, `test`, `chore`, `ci` and `style` subjects
   (with and without a scope) and do not match `feat`, `fix`, `perf`, `refactor`, `build` or
   `revert` subjects.
7. Release: `prerelease: auto`.
8. Workflow: it runs on `v*` tags, checks out with `fetch-depth: 0`, has `contents: write`,
   and runs `mise run check` before `goreleaser release --clean`.
9. Each check is a function that returns a list of problems. A table test changes a copy of
   the real config (for example removes the tray build, changes the ldflags path, sets the
   Windows format to `tar.gz`, adds a `^feat` filter, moves `mise run check` after the
   release step) and expects a problem for each change. The real files give no problem.
10. Text from the config files is not needed in logs; problem messages name the field.

## Plan

1. Write `internal/version/release_config_test.go`: YAML structs, a shared loader, check
   functions that return problems, a test for the real files, and the mutation table test.
2. Add one paragraph to `docs/releasing.md`.

## Out of Scope

- Changes to `.goreleaser.yaml` or `release.yml`.
- Scoop and Homebrew manifest details.
- A snapshot build in CI.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
