# Plan: Keep same-item links in migration 0017

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, SQLite (modernc.org/sqlite), SQL migrations in `internal/store/migrations/`
- **Tests**: `go test` in `internal/store/`
- **Constraints**: migration 0017 is not in `main` or a tag yet, so it may change; no SQL
  string concatenation; no CTE inside the DELETE

## Approach

Add one `INSERT OR IGNORE INTO kept` that selects the `related/auto` rows whose source and
destination cards have the same non-NULL `item_id`. The DELETE already keeps every row in
`kept`, so no other statement changes. The test extends the migration test file.

## Files

| File | Change |
|------|--------|
| `internal/store/autolink_limit_test.go` | new same-item test case |
| `internal/store/migrations/0017_limit_auto_links.sql` | keep same-item pairs |
| `docs/features.md`, `docs/design/schema.sql` | version 16 → 17 |
