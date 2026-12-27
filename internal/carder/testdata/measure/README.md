# Provider measurement batches

This folder holds local test input for the opt-in measurement test.
The batch files stay on your machine. Git ignores them (see `.gitignore`).

## Export the batches from the database

The export reads `memortex.db` read-only. A running daemon is not disturbed. The segment texts in
the database are already redacted by the collector.

1. Delete the old `*.txt` files in this folder. The export skips a folder with batch files.
2. Set `MEASURE_DB` to the database path. On Windows: `%LOCALAPPDATA%\memortex\memortex.db`.
3. Run: `mise exec -- go test ./internal/app/ -tags measure -run TestExportBatches -v`
4. Expect 15 `dialog-*.txt` and 5 `run-*.txt` files: the first batch of the oldest items.

## Prepare the batches by hand

1. Take about 20 real batches from your own data.
2. Redact each batch. Use `pkg/redact`. Do not use raw text.
3. Write each batch as one `*.txt` file in this folder.
4. Use the exact model input format: `<meta>...</meta>` then `<content>...</content>`.
5. See `internal/carder/testdata/input/example.golden` for an example.
6. Use `mode: run` in `<meta>` for a run batch. Use `mode: dialog` for the rest.

## Run the measurement

Warning: this makes paid calls. Set the API key first.

1. Set `ANTHROPIC_API_KEY` for the `anthropic-api` provider.
2. Check that `claude` is in `PATH` for the `claude-cli` provider.
3. Run: `mise exec -- go test ./internal/app/ -tags measure -run Measure -v`
4. Optional: set `MEASURE_MODEL` to change the model. The default is `haiku`.

A provider that is not ready is skipped. An empty folder skips the whole test.
The test prints numbers only: validity rate, cost per card and time per card.

## Record the result

1. Open `specs/005-card-generation/research.md`.
2. Add the section "R16 Measurement result" with the numbers.
3. State whether 300 cards cost at most $1.00 with `anthropic-api` (SC-003).
