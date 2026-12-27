# Plan: Limit auto related links per card

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, SQLite (modernc), embedded SQL migrations in `internal/store/migrations/`
- **Tests**: `go test` in `internal/store/` (helpers in `cardresult_test.go`, `migrate_test.go`);
  Enterprise end-to-end tests (`adopt_test.go`)
- **Constraints**: do not edit old migrations; core numbers 0011, 0012, 0014, 0015 are reserved;
  no SQL string concatenation (gosec G202); tests are written first and use shared helpers

## Approach

Limit the candidate query itself (`ORDER BY` + `LIMIT ?3`), so both callers (`linkGraphTx` and
`importCardTx`) get the limit with one change. A new data-only migration 0017 prunes the existing
`related/auto` links to the top 30 of each card, keeping both directions of a pair together.
The migration changes no table, so `docs/design/schema.sql` stays the same.

## Files

| File | Change |
|------|--------|
| `internal/store/autolink_limit_test.go` | new tests: limit, order, migration pruning |
| `internal/store/cardresult.go` | `autoLinkMaxLinks`, ordered and limited `autoLinkSQL` |
| `internal/store/migrations/0017_limit_auto_links.sql` | new data migration |
| `internal/store/store.go`, `internal/store/schema_test.go` | schema version 17 |
| Enterprise `adopt_test.go`, `docs/design/architecture.md`, `CHANGELOG.md` | version 17 and notes |
