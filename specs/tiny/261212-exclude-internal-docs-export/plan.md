# Plan: Exclude two internal docs from the public export

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go 1.27, `internal/publicexport` (export and marker check tool)
- **Tests**: Go `testing`, `internal/publicexport/*_test.go`
- **Constraints**: test-first; `mise run check` must pass; all text in English

## Approach

`Excluded` matches only folder prefixes, and a path equal to a prefix does not match. A file needs
an exact match, so a separate `excludedFiles` list is clearer than a file name in the prefix list.
`Export` and `check` both call `Excluded`, so one change covers both.

## Files

| File | Change |
|------|--------|
| `internal/publicexport/markers.go` | `excludedFiles` list, exact match in `Excluded` |
| `internal/publicexport/markers_test.go` | new `TestExcludedPaths` cases |
| `internal/publicexport/export_test.go` | sample tree and absent-file checks |
| `docs/releasing.md` | "Excluded paths" list |
| `specs/tiny/261207-internal-sources/spec.md` | issue link `#76` |
