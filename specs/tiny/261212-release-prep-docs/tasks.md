# Tasks: Release-prep docs for the open-source core

**Spec**: [spec.md](spec.md)

## Phase 1: Release-prep docs for the open-source core

- [x] T001 Add the vulnerability report policy (spec Requirement 1) in `SECURITY.md` and the owner rule `* @shod` in `.github/CODEOWNERS`
- [x] T002 Add the code of conduct that adopts Contributor Covenant 2.1 (spec Requirement 2) in `CODE_OF_CONDUCT.md`, and link it and `SECURITY.md` from `CONTRIBUTING.md`
- [x] T003 Add the bug report and feature request templates and the template config (spec Requirement 4) in `.github/ISSUE_TEMPLATE/bug_report.md`, `.github/ISSUE_TEMPLATE/feature_request.md`, `.github/ISSUE_TEMPLATE/config.yml`
- [x] T004 Add the pull request checklist (spec Requirement 5) in `.github/pull_request_template.md`
- [x] T005 Add the changelog with an `Unreleased` section for the first public release (spec Requirement 6) in `CHANGELOG.md`, and add the changelog step to `docs/releasing.md`
- [x] T006 Write the release policy (spec Requirement 7) in `docs/release-policy.md`, and link it from `docs/releasing.md`
- [x] T007 Update the upgrade steps: restart warning first, database backup, running version check with `memortex status`, rollback link (spec Requirement 8) in `docs/installation.md`
- [x] T008 Add the `## Limitations` section after `## Status` and the new doc links in the Documentation list (spec Requirement 9) in `README.md`
