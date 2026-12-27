# Research: Storage and Search (001)

All Technical Context items are resolved below. Each item: Decision, Rationale, Alternatives.

## R1. SQLite driver

- **Decision**: `modernc.org/sqlite` (pure Go), used through `database/sql`.
- **Rationale**: The constitution requires `CGO_ENABLED=0` (VIII, NFR-04) and names this driver in
  Technical Constraints. It ships FTS5 and BM25. License: BSD-3-Clause. Active maintenance.
- **Alternatives**: `mattn/go-sqlite3` (needs cgo — rejected); `ncruces/go-sqlite3` (WASM, pure Go,
  but larger runtime and not named in the constitution — rejected).
- **Verify first**: the first store task runs a test that creates the FTS5 table with
  `unicode61 remove_diacritics 2` and `prefix='2 3'` and calls `bm25()`. If it fails, stop and ask.

## R2. Where to compute the freshness factor

- **Decision**: SQL returns the top `candidates` rows by BM25 (with filters); Go computes
  `score = bm25 × importance factor × freshness factor` and sorts. This is the fallback named in
  `docs/design/search.sql`.
- **Rationale**: (1) "now" comes from an injected clock, so ranking tests are deterministic;
  (2) no dependency on SQLite math functions (`pow`); (3) the re-rank over 50 rows costs
  microseconds. Future-dated cards get age 0 (spec edge case).
- **Alternatives**: full ranking in SQL with `pow()` and `julianday('now')` — rejected: not
  testable with a fixed time.

## R3. Query text → FTS5 expression

- **Decision**: own tokenizer in `internal/search`:
  1. Lowercase (`unicode.ToLower`), fold `ё`→`е`. Other diacritics stay; the FTS5 tokenizer
     removes them on the query side too (`remove_diacritics 2`).
  2. Split on any rune that is not a letter or digit (`unicode.IsLetter`, `unicode.IsDigit`).
  3. Drop empty tokens; dedupe; keep at most 32 tokens.
  4. Each token becomes a quoted FTS5 string `"tok"`; tokens with ≥ 4 runes get a prefix star
     `"tok"*`.
  5. Join with ` OR `. No tokens → no query, empty result.
- **Rationale**: quoting every token makes `AND`, `OR`, `NOT`, `NEAR`, `*`, `^`, `:`, brackets
  and quotes plain text (FR-013, FR-014). Splitting on non-letters removes `"` from tokens, so the
  quoting cannot break. The rune count supports Cyrillic (FR-04: prefix from 4 characters).
- **Alternatives**: pass text to FTS5 and catch syntax errors — rejected (an error per strange
  input, US-2); AND semantics — rejected, design uses OR and BM25 already rewards more matches.

## R4. `ё` and diacritics

- **Decision**: the query builder folds `ё`→`е`. A store test checks that the index matches a card
  with `ё` for a query with `е`. If `unicode61 remove_diacritics 2` does not fold Cyrillic `ё`,
  the FTS triggers in migration 1 index `replace(x,'ё','е')` (lower and upper case), and
  `docs/design/schema.sql` gets the same change in the same commit.
- **Rationale**: Russian text often mixes `ё` and `е`; the spec edge case requires a match.
- **Alternatives**: custom FTS5 tokenizer — rejected (needs cgo or driver internals).

## R5. Migrations

- **Decision**: migrations are embedded SQL files `internal/store/migrations/NNNN_name.sql`
  (`embed.FS`). Version = `PRAGMA user_version`. Migration 0001 = the content of
  `docs/design/schema.sql` without connection pragmas (`journal_mode`, `foreign_keys`,
  `busy_timeout`, `user_version`), which the opener sets. Each step runs in one transaction and
  sets `user_version` inside it. A test checks that 0001 and `schema.sql` define the same objects.
- **Rationale**: SQLite DDL is transactional, so a failed step leaves the old version (FR-003).
  No migration library is needed (VIII).
- **Alternatives**: `golang-migrate`, `goose` — rejected: extra dependency for ~20 lines of code.

## R6. Backup before upgrade

- **Decision**: before the first pending step of an existing store (user_version ≥ 1), run
  `VACUUM INTO '<dir>\<name>.v<old>.<UTC yyyymmddThhmmss>.bak'`. On error, do not migrate. Then
  delete older `*.bak` files of this store so that 3 newest remain (sort by name).
- **Rationale**: `VACUUM INTO` makes a consistent copy while WAL readers are open, unlike a file
  copy. Clarification 2026-11-04 fixes the count at 3.
- **Alternatives**: file copy of `.db` + `-wal` — rejected: not consistent under readers;
  SQLite backup API — not exposed by `database/sql`.

## R7. Single writer, many readers

- **Decision**: `store.Open(path, store.ReadWrite)` — one `*sql.DB` with `SetMaxOpenConns(1)`,
  pragmas `journal_mode=WAL`, `foreign_keys=ON`, `busy_timeout=5000`, `synchronous=NORMAL`; runs
  migrations. `store.Open(path, store.ReadOnly)` — DSN `mode=ro`, `query_only=ON`, pool of N
  connections, no migrations; refuses a store whose version differs from the code version.
- **Rationale**: NFR-05 and constitution IV. One write connection removes `SQLITE_BUSY` between
  writers in the daemon; WAL lets readers run without blocking.
- **Risk**: a `mode=ro` connection to a WAL database can fail with `SQLITE_CANTOPEN` when the
  daemon is not running and the `-wal`/`-shm` files do not exist (for example, `memortex mcp`
  starts before `run`). **Fallback**: if the `mode=ro` open fails with `SQLITE_CANTOPEN`, open with
  `mode=rw` and `query_only=ON`. The store still refuses writes: SQLite rejects them through
  `query_only`, and the Go write methods return `ErrReadOnly`. A test covers this case.
- **Alternatives**: a write mutex over a shared pool — rejected: harder to reason about.

## R8. Settings

- **Decision**: `settings` table read on each use through a typed accessor
  (`Settings.Int(ctx, key, def)`), no cache. Invalid or missing value → default plus a `slog`
  warning (FR-019). Search reads half-life, top_k and candidates per call.
- **Rationale**: one indexed read per search costs microseconds and gives "no restart" (FR-018)
  for free. A cache needs invalidation across processes.
- **Alternatives**: in-memory cache with change events — rejected for now (no second use yet).

## R9. Data access layer shape

- **Decision**: package `internal/store` exposes `*Store` with small typed methods per table group
  (cards, projects, sources, source files, items, segments, entities, links, settings, sync runs).
  CRUD only. Queue logic (claim batch, backoff) belongs to `internal/queue` (feature 005); search
  ranking belongs to `internal/search`. `store` exports one low-level read method for search:
  `SearchCandidates(ctx, CandidateQuery)`.
- **Rationale**: `.go-arch-lint.yml` makes `store` a leaf and lets `search` depend on `store`.
  Raw SQL stays in `store` (FR-006).
- **Alternatives**: generic repository interface — rejected (VIII: no abstraction without a second
  use); sqlc — rejected: extra tool.

## R10. Performance check

- **Decision**: a Go benchmark seeds 10,000 synthetic cards (deterministic generator, RU/EN words)
  and runs 20 control queries; a test asserts p95 ≤ 100 ms (skipped with `-short`).
- **Rationale**: SC-001 / NFR-01 need a repeatable measure.
