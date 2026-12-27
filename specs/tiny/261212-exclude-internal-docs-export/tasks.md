# Tasks: Exclude two internal docs from the public export

**Spec**: [spec.md](spec.md)

## Phase 1: Exclude two internal docs from the public export

- [x] T001 Add tests for the two excluded files and near-miss paths in `internal/publicexport/markers_test.go`, `internal/publicexport/export_test.go`
- [x] T002 Add an exact-match `excludedFiles` list for `docs/PRD-outside-sources.md` and `docs/backlog-2-second-brain-research-for-memortex.md` and check it in `Excluded` in `internal/publicexport/markers.go`
- [x] T003 List the two files under "Excluded paths" in `docs/releasing.md`
- [x] T004 Replace the issue link `shod/membrain#76` with `#76` in `specs/tiny/261207-internal-sources/spec.md`
