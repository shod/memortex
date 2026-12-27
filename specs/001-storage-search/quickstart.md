# Quickstart: validate Storage and Search (001)

## Prerequisites

1. Run `mise install`.
2. Run `mise run setup` once after clone.

## Validation

1. Run `mise run test`. All tests pass.
2. Run `go test ./internal/store -run 'Migrat|Upgrade|Backup|NewerSchema' -v`. Check the upgrade tests
   (US-4): new store, older store with data, newer store refused, failed step rolls back, backup kept
   (3 newest), no backup for a new or current store.
3. Run `go test ./internal/search -run 'BuildMatch|UnusualInputs' -v`. Check the table of at least 50
   unusual inputs through `Search` (US-2, SC-003): no errors.
4. Run `go test ./internal/search -run 'TestScore|TestSortCandidates|Beats|PinnedOldCard|FixtureHitRate' -v`.
   Check the ranking order (US-1) and the fixture queries from `internal/search/testdata/queries.json`
   (SC-002): target card in top 8 for ≥ 90%.
5. Run `go test ./internal/search -run Filter -v` (US-3).
6. Run `go test ./internal/store ./internal/search -run Setting -v`. Check half-life, top-k and
   candidate-cap changes without restart, and the settings read and write (US-5, SC-005).
7. Run `go test ./internal/store -run 'Concurrent|ReadOnly' -v`. One writer and 4 readers for the test
   duration, 0 errors (US-6, SC-006). Read-only stores reject every write. The test runs 3 s by
   default. For the full 60 s run, set `MEMORTEX_STORE_LONG_TEST` to any
   non-empty value first (for example `MEMORTEX_STORE_LONG_TEST=1`).
8. Run `go test ./internal/search -run Perf -bench . -benchtime 20x`. p95 ≤ 100 ms on 10,000
   cards (SC-001). This step takes about 40 s.
9. Run `go test -cover ./internal/search/...`. Coverage ≥ 80%.
10. Run `mise run check`. All gates pass.

## Expected outcome

All steps pass. The repository has no running daemon yet; feature 002 wires `store.Open` and
`search.Search` into the `run` and `search` subcommands.
