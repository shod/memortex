# Code Review: Phase 2

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (11 commits, T003–T013)
**Files reviewed**: 20
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Note: the review is static. Tests and `mise run check` were not run by the reviewer (the skill allows read-only commands only).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 1 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 2 |
| Maintainability | 0 | 0 | 3 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **4** | **8** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Stored time text does not sort in time order when precision differs

- **Category**: Correctness
- **File**: `internal/store/cards.go:110` (also `internal/store/cards.go:321`, `internal/store/items.go:167`)
- **Problem**: `formatTime` uses `time.RFC3339Nano`. This format drops trailing zeros and drops the fraction for whole seconds. So the stored text has variable width: `2026-03-04T05:06:07Z` and `2026-03-04T05:06:07.5Z`. Byte order puts `.` (0x2E) before `Z` (0x5A), so the whole-second value sorts after the later `.5` value. `ListCards` uses `ORDER BY occurred_at DESC` on this text, and the search feature will compare `occurred_at` with `From`/`To` and use it as the tie-breaker ("newer `occurred_at` first", data-model.md Ranking). SQLite defaults (`created_at`, `updated_at`) use a third format with exactly 3 fraction digits (`%f`). Claude Code timestamps have milliseconds, so mixed precision is realistic.
- **Recommendation**: Use one fixed-width UTC layout everywhere, for example `2006-01-02T15:04:05.000Z07:00` with `.UTC()` (it matches the SQLite `strftime('%Y-%m-%dT%H:%M:%fZ')` defaults), or truncate to whole seconds. Add a test with two cards in the same second, one with and one without a fraction, and assert the `ListCards` order.

### [WARNING] Card with zero `OccurredAt` is accepted

- **Category**: Spec compliance
- **File**: `internal/store/cards.go:79`
- **Problem**: data-model.md "Card rules" says `occurred_at` is required. `validateCard` does not check `c.OccurredAt.IsZero()`, so a card without a time is stored as `0001-01-01T00:00:00Z`. Freshness then gives this card a near-zero score, and the caller gets no error. `validateItem` (`internal/store/items.go:120`) already rejects a zero `occurred_at`, so the two entities behave differently.
- **Recommendation**: Return `ErrInvalidCard` for a zero `OccurredAt` and add a case to `TestCardRejectsInvalid`.

### [WARNING] No test checks the ё→е fold through the real store triggers

- **Category**: Test quality
- **File**: `internal/store/cards_test.go:325` (and `internal/store/migrations/0001_init.sql:182-195`)
- **Problem**: T004 added `replace(replace(x,'ё','е'),'Ё','Е')` to all three FTS triggers. `driver_test.go:61-68` only logs the fold result on a bare FTS table without triggers, and `schema_test.go` compares object names only. No test creates a card with `ёлка`/`Ёж` and checks that `MATCH '"елка"'` finds it, or that update/delete with `ё` text removes the old tokens. If the `'delete'` values do not match the indexed values, the external-content index gets corrupt and no test fails.
- **Recommendation**: Add a test in `cards_test.go`: create a card with `ё`/`Ё` in title and keywords, match by `е`; update the title, check the old `е`-form is not found; delete, check nothing is found; run `INSERT INTO cards_fts(cards_fts) VALUES('integrity-check')` at the end.

### [WARNING] Migration runner has no direct tests

- **Category**: Test quality
- **File**: `internal/store/migrate.go:68`
- **Problem**: T008 has no own test task, and the store tests cover only the first open of a new file. No test checks: (a) a second `Open(ReadWrite)` of an existing v1 store succeeds and does not run `0001_init.sql` again; (b) `user_version` greater than the known version gives `ErrSchemaTooNew` (`migrate.go:77`); (c) `loadMigrations` rejects a bad name or a duplicate version (`migrate.go:44`, `migrate.go:55`); (d) a failing step rolls back and keeps `user_version` unchanged (`migrate.go:100-102`). `migrate` already takes `fs.FS`, so `fstest.MapFS` makes these tests easy.
- **Recommendation**: Add `migrate_test.go` with these four cases. Case (a) is the most important, because the daemon reopens the store on every start.

### [INFO] Connection pragmas write to a newer-version file before the version check

- **Category**: Correctness
- **File**: `internal/store/store.go:119-132`
- **Problem**: Possible issue. `journal_mode(WAL)` runs on connect, before `migrate` checks `user_version`. For a file that is not in WAL mode yet and has a newer schema, `Open` changes the file header and then fails with `ErrSchemaTooNew`. data-model.md says "Newer version on disk: `Open` fails with `ErrSchemaTooNew`; no writes". This path belongs to T024/T025 (Phase 5), so it is only a note now.
- **Recommendation**: In T025, read `user_version` on a connection without the WAL pragma first, or set WAL only after the version check.

### [INFO] `WithClock` is stored but not used; row times come from SQLite `now`

- **Category**: Correctness
- **File**: `internal/store/store.go:69`, `internal/store/cards.go:282`, `internal/store/items.go:335`
- **Problem**: The clock is documented for backup file names (T025), so this is expected now. But `created_at`/`updated_at` use `strftime(... 'now')`, so tests cannot control them with `WithClock`.
- **Recommendation**: Keep as is, or pass `s.now()` for `updated_at` if later tests need deterministic times.

### [INFO] Card `Seq` and `ItemID` are not validated

- **Category**: Correctness
- **File**: `internal/store/cards.go:79`
- **Problem**: `validateSegment` rejects a negative `seq` (`items.go:144`), but `validateCard` does not. A missing item gives a raw foreign-key error, not `ErrInvalidCard`.
- **Recommendation**: Optional: reject `Seq < 0` and `ItemID <= 0` with `ErrInvalidCard` for the same behavior as segments.

### [INFO] Weak assertions in card tests

- **Category**: Test quality
- **File**: `internal/store/cards_test.go:315`, `internal/store/cards_test.go:252`
- **Problem**: `TestCardDuplicateItemSeq` checks only `err != nil`; any error (for example a bad item ID) passes. `TestCardList` checks only counts, not the documented order (`occurred_at DESC, id DESC`). `CreateCard`/`UpdateCard`/`DeleteCard` have no `ErrReadOnly` test, unlike items, projects and sources.
- **Recommendation**: Check that the error text has `UNIQUE`, assert the IDs order in `TestCardList`, and add a card read-only test.

### [INFO] Schema test compares names only, not trigger bodies

- **Category**: Test quality
- **File**: `internal/store/schema_test.go:76`
- **Problem**: The task (T005) asks only for names, so this matches the task. But the migration and `docs/design/schema.sql` can drift in trigger SQL or column lists and the test still passes.
- **Recommendation**: Optional: also compare normalized `sql` from `sqlite_master` (collapse whitespace, drop comments).

### [INFO] `SeedCards` fails on a second call and returns cards without defaults

- **Category**: Maintainability
- **File**: `internal/store/storetest/storetest.go:73`, `internal/store/storetest/storetest.go:90`
- **Problem**: Possible issue for Phase 3 tests. External IDs are `seed-1…seed-N` per call, so a second `SeedCards` call on the same store fails on `UNIQUE (source_id, external_id)`. The returned cards keep an empty `Namespace` and `PromptVersion` 0, while the database holds `personal` and 1, so a direct compare with `GetCard` fails.
- **Recommendation**: Use a counter or the current item count for external IDs. Read back each card with `GetCard`, or apply the same defaults before return. Document the one-call rule if it stays.

### [INFO] `UpsertSource` disables a source when `Enabled` is left unset

- **Category**: Maintainability
- **File**: `internal/store/sources.go:84`
- **Problem**: The Go zero value `false` overrides the schema default `enabled = 1`. A caller that forgets `Enabled: true` silently disables the source on insert and on update.
- **Recommendation**: Document this on `Source.Enabled`, or use a `Disabled` field so the zero value means enabled.

### [INFO] Double `store:` prefix in some wrapped errors

- **Category**: Maintainability
- **File**: `internal/store/store.go:134`, `internal/store/sources.go:116`
- **Problem**: `migrate` and `parseOptTime` already return `store: ...` errors, and the caller adds another `store: ...` prefix (`store: open X: store: migration ...`). `%w` wrapping is correct, so `errors.Is` works; only the text repeats.
- **Recommendation**: Optional: drop the inner prefix or return the inner error unchanged.

## Known decisions (user-approved, not counted)

- Commit scopes are lower-case (`feat(t003)`) because commitlint requires it.
- Test-first tasks T006 and T009 committed a compiling API stub so that the pre-commit lint hook passes.
- T013 added `sources.go` (`UpsertSource`, `GetSourceByName`), pulled forward from T034, because items need a source row.
- `.go-arch-lint.yml` has `deps.store.mayDependOn: [store]` so that `internal/store/storetest` may import `internal/store`. The exception is narrow and has a reason.
- `Open(ReadOnly)` returns "not implemented" (T033, Phase 8). Backup and upgrade of an older schema are T025 (Phase 5).

## Positives

- All SQL uses bound parameters. The only formatted SQL is `PRAGMA user_version = %d` with an `int` (`migrate.go:105`).
- FTS triggers apply the same ё→е fold to `new` and `old` values, so external-content `'delete'` rows match the indexed tokens. The migration and `docs/design/schema.sql` stay in sync.
- Each migration step and its `user_version` update run in one transaction.
- The read-only file check runs before the driver opens the file, and the test proves the bytes stay unchanged.
- All times go through `formatTime` with `.UTC()`, and all scans parse back to UTC.
- Errors wrap with `%w` and name the entity and ID; `sql.ErrNoRows` maps to `ErrNotFound` in every getter.
- `ReadWrite` uses one connection with `busy_timeout`, WAL, foreign keys and `synchronous=NORMAL`, as research R7 asks.
- Validation covers all card rules listed in T009 except the required `occurred_at`; FTS sync after update and delete is tested.

REVIEW_RESULT: critical=0 warning=4 info=8 report=specs/001-storage-search/reviews/phase-2-workflow-kit-review.md
