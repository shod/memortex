# Plan: Test the release config

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go 1.27, `go.yaml.in/yaml/v3` (already a direct dependency)
- **Tests**: Go `testing`, `internal/version/release_config_test.go`
- **Constraints**: no new package (no `.go-arch-lint.yml` change); shared helpers for test data;
  `mise run check` must pass; all text in English

## Approach

Parse both YAML files into small structs (YAML anchors resolve on decode). Each requirement is
a check function that returns problems, so one table test can prove that each check fails on
a broken copy. The test reads the real files with paths relative to the package folder
(`../../`), and it reads the module path from `go.mod`.

## Files

| File | Change |
|------|--------|
| `internal/version/release_config_test.go` | new tests |
| `docs/releasing.md` | one paragraph about the test |
