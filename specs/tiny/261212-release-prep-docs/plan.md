# Plan: Release-prep docs for the open-source core

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Markdown docs for a Go project; GoReleaser 2 for releases
- **Tests**: none for docs; `mise run check` runs markdownlint, typos and the secrets scanner
- **Constraints**: English only; ASD-STE100 style for steps; no email addresses or example
  credentials; README links use absolute `https://github.com/shod/memortex/blob/main/...` URLs;
  no Enterprise content outside the export marker blocks

## Approach

Write each document from the facts in the repository (`.goreleaser.yaml`, `internal/version`,
`memortex status`). Keep `CHANGELOG.md` a hand-kept file with one release step, because the
public repository starts with one commit and GoReleaser already writes the release notes.
Security and conduct reports go through GitHub, so no personal email appears in the repository.

## Files

| File | Change |
|------|--------|
| `SECURITY.md`, `CODE_OF_CONDUCT.md`, `.github/CODEOWNERS` | new |
| `.github/ISSUE_TEMPLATE/*`, `.github/pull_request_template.md` | new |
| `CONTRIBUTING.md` | links |
| `CHANGELOG.md`, `docs/release-policy.md` | new |
| `docs/releasing.md`, `docs/installation.md`, `README.md` | update |
