# Plan: Cover masked paths in the dirty pass

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go (version from `mise.toml`), SQLite FTS5
- **Tests**: `go test`, tests next to the code, fixtures in `testdata/`
- **Constraints**: short temp dirs (`os.MkdirTemp("", "kb")`) for paths that go through
  `pkg/redact`; no raw token in logs or warnings; shared test helpers

## Approach

Use the existing helpers: `newIncEnv` and `MarkDirty` + `Sync(ctx, SyncDirty)` in
`incremental_test.go`, and `newBadEnv` + `failDirs` in `review7_walk_test.go`. Set
`PathRedactor: redact.Secrets()` on the collector of each test. Prove each test with a one-time
manual mutation of the production line it covers. Then update two sentences of the user guide.

## Files

| File | Change |
|------|--------|
| `internal/collector/markdown/incremental_test.go` | two dirty-pass tests |
| `internal/collector/markdown/review7_walk_test.go` | one unreadable-folder test |
| `docs/markdown-source.md` | path masking text |
