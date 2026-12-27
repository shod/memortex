---

description: "Task list for feature 001 Storage and Search"
---

# Tasks: Storage and Search

**Input**: Design documents from `specs/001-storage-search/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/

**Tests**: Required. Constitution VI makes ranking, query building and migrations test-first.
Write each test task first and make sure it fails before the implementation task.

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US6)

## Path Conventions

- Store package: `internal/store/`
- Search package: `internal/search/`
- Fixtures: `internal/<pkg>/testdata/`

---

## Phase 1: Setup

**Purpose**: Dependency and package skeleton

- [x] T001 Add `modernc.org/sqlite` (latest release) to `go.mod` with `mise exec -- go get modernc.org/sqlite` and run `go mod tidy`; record the version in the commit message (research R1)
- [x] T002 [P] Create package docs `internal/store/doc.go` and `internal/search/doc.go` (one-paragraph package comment each; reference `specs/001-storage-search/contracts/`)

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: Open a new store at schema version 1 and read/write cards. All stories need this.

**⚠️ CRITICAL**: No user story work starts before this phase is complete.

- [x] T003 Write test `internal/store/driver_test.go`: in a temp DB create `cards_fts` with `tokenize = "unicode61 remove_diacritics 2"` and `prefix = '2 3'`, insert 2 rows, run `MATCH '"авториз"*'` and `bm25(cards_fts, 5.0, 4.0, 3.0, 2.0, 1.0)`; also check whether `ёлка` is found by `"елка"` and log the result (research R1, R4). If FTS5 or bm25 fails, stop and ask
- [x] T004 Create `internal/store/migrations/0001_init.sql` = `docs/design/schema.sql` without the 4 connection pragmas (`journal_mode`, `foreign_keys`, `busy_timeout`, `user_version`). If T003 shows that `ё` is not folded, wrap every FTS column in the 3 triggers with `replace(replace(x,'ё','е'),'Ё','Е')` here and in `docs/design/schema.sql` (research R4)
- [x] T005 Write test `internal/store/schema_test.go`: the object names (tables, indexes, triggers, views) created by `0001_init.sql` equal those created by `docs/design/schema.sql`; default settings rows exist (FR-001, FR-005)
- [x] T006 Write tests `internal/store/store_test.go`: `Open(ctx, path, ReadWrite)` on a missing file creates it, `Version()` returns 1, `journal_mode` is `wal`, `foreign_keys` is 1; path with spaces and non-ASCII letters (`t.TempDir()` + `Més données/brain db.sqlite`) works; an existing store file with the read-only attribute (`os.Chmod(path, 0o444)`) → `Open(ReadWrite)` returns an error that names the path, and the file bytes stay unchanged (FR-002, FR-005a, spec edge cases)
- [x] T007 Implement `internal/store/store.go`: `SchemaVersion = 1`, `Mode` (`ReadWrite`, `ReadOnly`), errors `ErrSchemaTooNew`, `ErrSchemaMismatch`, `ErrNotFound`, `ErrInvalidCard`, `ErrReadOnly`, `Open`, `Close`, `Version`, options `WithLogger`, `WithClock`; `ReadWrite` = one connection (`SetMaxOpenConns(1)`), pragmas `journal_mode=WAL`, `foreign_keys=ON`, `busy_timeout=5000`, `synchronous=NORMAL` (contracts/store.md, research R7)
- [x] T008 Implement `internal/store/migrate.go` (new-store path only): embedded `migrations/*.sql` via `embed.FS`, file name prefix `NNNN` = target version, each step in one transaction that also sets `PRAGMA user_version`; called by `Open` in `ReadWrite` mode (research R5)
- [x] T009 Write tests `internal/store/cards_test.go`: create/get/update/delete/list cards; reject `importance` outside "1…3", empty `title` or `summary`, unknown `card_type` (allowed: "note, decision, task, error_fix, howto, person, idea, run"), duplicate `(item_id, seq)`; after update the FTS index finds the new title and not the old one; after delete the card is not found by MATCH (data-model.md Card rules, FR-007)
- [x] T010 Implement `internal/store/cards.go`: `Card` type, `CreateCard`, `GetCard`, `UpdateCard`, `DeleteCard`, `ListCards(CardFilter)`; `occurred_at` stored as RFC 3339 UTC; `namespace` default `personal`; validation returns `ErrInvalidCard`
- [x] T011 [P] Write tests and implement `internal/store/projects.go` + `internal/store/projects_test.go`: `Project` type, `UpsertProject` (unique slug), `GetProjectBySlug` (`ErrNotFound`), `ListProjects`
- [x] T012 Write tests and implement `internal/store/items.go` + `internal/store/items_test.go`: `Item` and `Segment` types, `CreateItem`, `GetItem`, `UpdateItem`, `CreateSegment`, `GetSegment`, `ListSegmentsByItem` (CRUD only; queue logic is feature 005) — needed because `cards.item_id` is required
- [x] T013 Create test helper `internal/store/storetest/storetest.go`: `New(t) *store.Store` (temp DB, ReadWrite) and `SeedCards(t, s, []store.Card)` that creates the needed items and projects

**Checkpoint**: a new store opens at version 1; cards can be written and are indexed.

---

## Phase 3: User Story 1 — Find the right cards (Priority: P1) 🎯 MVP

**Goal**: ranked search for RU/EN text with column weights, importance and freshness (FR-009…FR-012, FR-017).

**Independent Test**: seed `internal/search/testdata/cards.json`, run `testdata/queries.json`, target card in top 8 for ≥ 90% (SC-002).

### Tests for User Story 1 ⚠️ write first

- [x] T014 [P] [US1] Create fixtures `internal/search/testdata/cards.json` (≥ 40 cards, RU and EN, several projects, types, ages, importance 1–3, some pinned) and `internal/search/testdata/queries.json` (≥ 20 queries, each with `target_card` key)
- [x] T015 [P] [US1] Write table tests `internal/search/rank_test.go` for `Score`: importance "1 → ×1.0, 2 → ×1.25, 3 → ×1.5"; freshness `0.5 ^ (age_days / half_life)`; pinned → freshness 1 at any age; future `occurred_at` → age 0; ties → newer first, then lower id (data-model.md Ranking)
- [x] T016 [US1] Write tests `internal/search/search_test.go`: acceptance scenarios 1–7 of US1 (title match beats atoms match; 10-day card beats 400-day card; pinned old card keeps rank; importance 3 beats 1; default limit 8; prefix match `authoriz`, and the Russian prefix `авториз`); candidate cap (FR-011): with 10 matching cards and a candidate count of 3, the store returns 3 candidates and the result has at most 3 cards; plus the fixture run from T014 with ≥ 90% hit rate; fixed clock via `WithClock`

### Implementation for User Story 1

- [x] T017 [US1] Implement `internal/store/candidates.go`: `CandidateQuery{Match, Namespace, Limit}` and `Candidate{CardID, Title, Summary, Type, ProjectSlug, OccurredAt, Importance, Pinned, BM25}`; SQL = the `hits` CTE of `docs/design/search.sql` with `-bm25(cards_fts, 5.0, 4.0, 3.0, 2.0, 1.0)` joined to `cards` and `projects` (filters are added in US3)
- [x] T018 [US1] Implement `internal/search/rank.go`: `Score(c store.Candidate, now time.Time, halfLifeDays float64) float64` and stable sort with tie-breaks
- [x] T019 [US1] Implement `internal/search/search.go`: `Searcher`, `New`, `WithClock`, `WithLogger`, `Query`, `Result`, `Search` per `contracts/search.md`; temporary simple match (`BuildMatch` stub that quotes words) until US2; defaults top_k 8, candidates 50, half-life 120 as constants until US5

**Checkpoint**: US1 tests pass. Search is usable by later features.

---

## Phase 4: User Story 2 — Search never fails because of the query (Priority: P1)

**Goal**: safe FTS5 expression from any text (FR-013, FR-014, FR-016).

**Independent Test**: ≥ 50 unusual inputs, 0 errors (SC-003).

### Tests for User Story 2 ⚠️ write first

- [x] T020 [P] [US2] Write table tests `internal/search/match_test.go` for `BuildMatch`: all examples in `contracts/search.md`; words "≥ 4 runes" get `*`, shorter words do not; `AND OR NOT NEAR * ^ : ( ) "` as plain text; duplicates removed; at most 32 tokens; `ё`→`е`; empty, whitespace, punctuation-only and emoji-only input → `ok=false`
- [x] T021 [P] [US2] Write test `internal/search/fuzz_test.go`: table of ≥ 50 unusual inputs run through `Search` on a seeded store, every call returns `err == nil`; plus `FuzzBuildMatch` that runs the output through a real FTS5 MATCH and fails on any SQLite syntax error

### Implementation for User Story 2

- [x] T022 [US2] Implement `internal/search/match.go`: `BuildMatch(text string) (string, bool)` per research R3 (lowercase, `ё`→`е`, split on non-letter/non-digit runes, dedupe, cap 32, quote each token, `*` for ≥ 4 runes, join with ` OR `); replace the stub from T019
- [x] T023 [US2] Update `internal/search/search.go`: `ok=false` → empty result without a store call; `Limit <= 0` → default, `Limit > 50` → 50 (FR-016)

**Checkpoint**: US1 and US2 tests pass.

---

## Phase 5: User Story 4 — The store upgrades itself without data loss (Priority: P1)

**Goal**: forward-only upgrades with backup, refusal of newer versions, atomic steps (FR-002…FR-005b).

**Independent Test**: older-version store with data → upgrade → version current, all data readable, backup present.

### Tests for User Story 4 ⚠️ write first

- [x] T024 [US4] Write tests `internal/store/migrate_test.go` with an injected test migration set (2 steps: `0001` real, `0002` test-only adds a table): (a) store at version 1 with seeded data upgrades to 2, data unchanged; (b) current version → no change and no backup; (c) `user_version` greater than known → `ErrSchemaTooNew`, file unchanged; (d) step 2 with a SQL error → version stays 1, data intact, error returned; (e) backup `<name>.v1.<UTC yyyymmddThhmmss>.bak` exists before step 2 and opens as a valid DB; (f) with 3 old backups present a new upgrade leaves 3 newest; (g) backup failure (target path is a directory) → no upgrade, error; (h) new empty store → no backup (FR-005b)

### Implementation for User Story 4

- [x] T025 [US4] Extend `internal/store/migrate.go`: accept an `fs.FS` of migrations (unexported option for tests), refuse newer version with `ErrSchemaTooNew`, backup with `VACUUM INTO` before the first pending step of a store with `user_version >= 1`, file name per data-model.md, rotation to 3 newest by name, abort on backup error (research R6)

**Checkpoint**: US4 tests pass; all P1 stories done.

---

## Phase 6: User Story 3 — Narrow search with filters (Priority: P2)

**Goal**: filters by namespace, project, type, period (FR-015).

**Independent Test**: same query with each filter, every result matches the filter.

- [x] T026 [US3] Write tests `internal/search/filter_test.go`: acceptance scenarios 1–5 of US3; `From > To` → empty, no error; unknown project or type → empty, no error
- [x] T027 [US3] Extend `internal/store/candidates.go`: `CandidateQuery` gets `ProjectSlug`, `CardType`, `From`, `To`; filters apply inside the `hits` CTE before `LIMIT`, combined with AND
- [x] T028 [US3] Extend `internal/search/search.go`: map `Query` filters to `CandidateQuery`; `Namespace == ""` → `personal`; `From > To` → empty without a store call

**Checkpoint**: US3 tests pass.

---

## Phase 7: User Story 5 — Settings without restart (Priority: P2)

**Goal**: settings read on each use with safe defaults (FR-018, FR-019).

**Independent Test**: change `search.half_life_days` between two searches; ranking changes; no reopen.

- [x] T029 [P] [US5] Write tests `internal/store/settings_test.go`: `GetSetting`, `SetSetting`, `SettingInt(key, def, min, max)` returns the default and logs a warning for missing, non-numeric, or out-of-range values ("search.half_life_days" 1…3650, "search.top_k" 1…50, "search.candidates" 1…500)
- [x] T030 [US5] Implement `internal/store/settings.go` per `contracts/store.md` (no cache; `slog` warning on fallback)
- [x] T031 [US5] Write test `internal/search/settings_test.go` and update `internal/search/search.go` to read the 3 search settings on every call: half-life change flips the order of two fixture cards without reopening the store (SC-005); invalid value falls back to the default

**Checkpoint**: US5 tests pass.

---

## Phase 8: User Story 6 — Readers work while the daemon writes (Priority: P2)

**Goal**: `ReadOnly` mode and parallel reads during writes (FR-008, NFR-05).

**Independent Test**: 1 writer + 4 readers, 0 errors (SC-006).

- [x] T032 [US6] Write tests `internal/store/concurrent_test.go`: open the same file once `ReadWrite` and 4× `ReadOnly`; writer adds cards for 60 s (3 s when `testing.Short()`), readers search in loops; 0 errors; a read-only store returns `ErrReadOnly` on every write method; `ReadOnly` open of a store with a different version → `ErrSchemaMismatch`; `ReadOnly` open after the `ReadWrite` store is closed and the `-wal`/`-shm` files are gone → succeeds, reads work, writes fail (research R7 risk)
- [x] T033 [US6] Implement `ReadOnly` mode in `internal/store/store.go`: DSN `mode=ro`, `query_only=ON`, pool of 4 connections, no migrations, version check; on `SQLITE_CANTOPEN` retry with `mode=rw` + `query_only=ON`; write methods return `ErrReadOnly` (research R7)

**Checkpoint**: all user stories pass.

---

## Phase 9: Remaining data access (FR-006)

**Purpose**: CRUD for the tables later features use. No story label: these serve features 004–007.

- [x] T034 [P] Write tests and implement `internal/store/sources.go` + `internal/store/sources_test.go`: `SyncRun`, `SourceFile`; `StartSyncRun`, `FinishSyncRun`, `UpsertSourceFile`, `GetSourceFile(sourceID, path)` (`Source`, `UpsertSource`, `GetSourceByName` were done in T013)
- [x] T035 [P] Write tests and implement `internal/store/graph.go` + `internal/store/graph_test.go`: `Entity` unique "(`kind`, normalized `name`)", `UpsertEntity`, `LinkCardEntity`, `ListCardEntities`; `CardLink` relation ∈ "related, supersedes, fixes, continues", `UpsertCardLink`, `ListCardLinks`; delete of a card removes its links (cascade)

---

## Phase 10: Polish & cross-cutting

- [x] T036 Write benchmark and perf test `internal/search/perf_test.go`: deterministic generator of 10,000 RU/EN cards, 20 control queries, assert p95 ≤ 100 ms (skip with `-short`) (SC-001, NFR-01); second case `TestPerfUnderWrites`: the same check while one `ReadWrite` writer adds cards and 4 `ReadOnly` readers run the queries in parallel (SC-006)
- [x] T037 Check coverage: `go test -cover ./internal/search/...` ≥ 80% (NFR-08); add tests where it is lower
- [x] T038 Run every step of `specs/001-storage-search/quickstart.md` and fix any gap
- [x] T039 Run `graphify update .` and `mise run check`; both pass

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → stories.
- US1 (Phase 3) needs Phase 2. US2 needs US1 (`search.go`). US4 needs Phase 2 only.
- US3 needs US1. US5 needs US1. US6 needs Phase 2 (and uses `storetest`).
- Phase 9 needs Phase 2 only. Phase 10 needs all (T036 uses `ReadOnly` mode from US6).

```text
Setup → Foundational ─┬─ US1 ─┬─ US2
                      │       ├─ US3
                      │       └─ US5
                      ├─ US4
                      ├─ US6
                      └─ Phase 9
                              all → Polish
```

## Parallel Opportunities

- T002 with T001.
- T011 with T009/T010 (different files).
- US1: T014 and T015 together.
- US2: T020 and T021 together.
- After Phase 2: US4 (T024–T025), US6 (T032–T033) and Phase 9 (T034, T035) can run in parallel with US1.

## Implementation Strategy

1. MVP: Phase 1, Phase 2, US1. Search works on a new store.
2. Add US2 and US4 to finish all P1 stories. This is the minimum for feature 006 (MCP).
3. Add US3, US5, US6, Phase 9, then Polish.
