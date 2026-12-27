# Tasks: Limit auto related links per card

**Spec**: [spec.md](spec.md)

## Phase 1: Limit auto related links per card

- [x] T001 Write the red tests in `internal/store/autolink_limit_test.go`: (a) a new card that shares 2 entities with 35 cards gets auto `related` links to exactly 30 of them in both directions, and the kept cards are the ones with the most shared entities, then the nearest `occurred_at`; (b) migration 0017: seed one card with 35 auto `related` links in both directions plus one `manual`, one `supersedes` and one `conflicts` link, set `PRAGMA user_version = 16`, reopen the store, and check that the top 30 pairs stay in both directions and the other link kinds stay. Use the helpers in `internal/store/cardresult_test.go` and `internal/store/migrate_test.go`
- [x] T002 Add the constant `autoLinkMaxLinks = 30`, add `ORDER BY shared DESC, time distance ASC, o.card_id DESC` and `LIMIT ?3` to `autoLinkSQL`, and pass the limit in `linkCandidatesTx` in `internal/store/cardresult.go`
- [x] T003 Add the data migration `internal/store/migrations/0017_limit_auto_links.sql` (temporary ranking table with an index, delete `related/auto` pairs outside the top 30 of both cards, drop the table) and raise `SchemaVersion` to 17 in `internal/store/store.go` and `wantSchemaVersion` in `internal/store/schema_test.go`
- [x] T004 Change the expected `user_version` from 16 to 17 in the Enterprise end-to-end test `adopt_test.go`, update the schema version note in `docs/design/architecture.md`, and add a `### Changed` line about the auto-link limit in `CHANGELOG.md`
