# Tasks: Keep same-item links in migration 0017

**Spec**: [spec.md](spec.md)

## Phase 1: Keep same-item links in migration 0017

- [x] T001 Write a red regression test in `internal/store/autolink_limit_test.go`: an outcome card and a decision card with the same `item_id` each have 30 stronger auto `related` links, and their weight 1.0 pair (both directions) must stay after the upgrade from `user_version = 16`
- [x] T002 Keep the `related/auto` pairs whose two cards have the same non-NULL `item_id` in `internal/store/migrations/0017_limit_auto_links.sql` (insert them into the `kept` table before the DELETE) and update its header comment
- [x] T003 Change the schema version from 16 to 17 in `docs/features.md` and in the header of `docs/design/schema.sql`
