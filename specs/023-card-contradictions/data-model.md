# Data Model: Card Contradiction Detection

Migration `internal/store/migrations/0006_contradictions.sql`, `store.SchemaVersion` 5 → 6.
Forward-only, no data loss (constitution IV).

## Existing: `card_links`

No schema change. Columns: `src_card_id`, `dst_card_id` (FK `cards` ON DELETE CASCADE), `relation`,
`weight`, `origin` (`auto` | `manual`). PK `(src_card_id, dst_card_id, relation)`.

- Go allow-list `cardLinkRelations` (`internal/store/graph.go`) gets `conflicts`.
- `supersedes`: `src` = newer card, `dst` = older card, `origin='auto'`, weight 1.0.
- `conflicts`: two rows, A→B and B→A, `origin='auto'`, weight 1.0. Two rows keep reads simple: a
  card's conflicts are the rows where it is `src`.

## New: `contradiction_scans`

One row per scanned card.

| Column | Type | Rules |
|---|---|---|
| `card_uid` | TEXT PK | the card `uid`; survives re-processing (research R4) |
| `text_hash` | TEXT NOT NULL | SHA-256 hex of `title + "\n" + summary` at scan time |
| `status` | TEXT NOT NULL | CHECK IN (`done`, `retry`, `failed`) |
| `attempts` | INTEGER NOT NULL DEFAULT 0 | failed attempts since the last success |
| `next_attempt_at` | TEXT NULL | RFC 3339 UTC; set for `retry` |
| `last_error` | TEXT NULL | masked, up to 500 characters |
| `scanned_at` | TEXT NOT NULL | RFC 3339 UTC |

- A card needs a scan when it has no row, or `text_hash` differs, or `status='retry'` and
  `next_attempt_at <= now`.
- `failed` after 4 attempts (`queue.NextAttempt` returns nil). A new `text_hash` starts again.

## New: `contradiction_pairs`

One row per checked pair.

| Column | Type | Rules |
|---|---|---|
| `older_uid` | TEXT NOT NULL | uid of the older decision card |
| `newer_uid` | TEXT NOT NULL | uid of the newer card |
| `older_hash` | TEXT NOT NULL | text hash of the older card at check time |
| `newer_hash` | TEXT NOT NULL | text hash of the newer card at check time |
| `verdict` | TEXT NOT NULL | CHECK IN (`supersedes`, `conflicts`, `none`, `rejected`) |
| `reason` | TEXT NOT NULL DEFAULT '' | masked LLM reason, up to 200 characters |
| `checked_at` | TEXT NOT NULL | RFC 3339 UTC |

- PK `(older_uid, newer_uid)`.
- A pair with the same two hashes is never sent to the LLM again (FR-005).
- `rejected` is never overwritten by the detection, also when the hashes change (FR-011).
- Re-apply: when both cards exist and the hashes match, a `supersedes` or `conflicts` verdict
  creates its `card_links` rows again (after re-processing gave the cards new ids).

## New: `contradiction_calls`

Metering of every LLM call (FR-013). Columns follow `llm_calls`, without the batch columns.

| Column | Type | Rules |
|---|---|---|
| `id` | INTEGER PK | |
| `older_uid`, `newer_uid` | TEXT NOT NULL | the pair |
| `attempt` | INTEGER NOT NULL | 1 or 2 (repeat after an invalid answer) |
| `provider`, `model` | TEXT NOT NULL | |
| `prompt_version` | INTEGER NOT NULL | 1 |
| `tokens_in`, `tokens_out` | INTEGER NOT NULL DEFAULT 0 | |
| `cost_usd` | REAL NOT NULL DEFAULT 0 | |
| `cost_reported` | INTEGER NOT NULL DEFAULT 0 | 1 when the provider reported the cost |
| `outcome` | TEXT NOT NULL | CHECK IN (`verdict`, `invalid`, `error`, `limit`) |
| `error` | TEXT NULL | masked |
| `started_at`, `ended_at` | TEXT NOT NULL | RFC 3339 UTC |
| `budget_day` | TEXT NOT NULL | `queue.BudgetDay` value; index on it |

`Store.BudgetUsage` adds `SUM(cost_usd)` of this table for the day to the cost usage. The card count
does not change.

## New settings

Inserted with `INSERT OR IGNORE` in the migration and added to `settingsRegistry`
(`internal/api/settings.go`).

| Key | Type | Default | Range | Meaning |
|---|---|---|---|---|
| `contradict.max_pairs` | int | 3 | 0–10 | pairs sent to the LLM per scanned card; 0 turns the detection off |
| `contradict.daily_usd` | float | 0.20 | 0–100 | daily cost cap of the detection |

## Read model: `store.Marks`

```text
Marks{ SupersededBy []int64; ConflictsWith []int64 }   // ids sorted ascending
LinkMarks(ctx, ids []int64) (map[int64]Marks, error)  // cards without marks are absent
```

- `SupersededBy` of card X: `src_card_id` of rows with `dst_card_id = X`, `relation='supersedes'`.
- `ConflictsWith` of card X: `dst_card_id` of rows with `src_card_id = X`, `relation='conflicts'`.

## Write operations (daemon only)

| Operation | Effect |
|---|---|
| `ScanQueue(ctx, now, limit)` | cards that need a scan, newest first, with project, uid, hash |
| `RecordScan(ctx, ScanResult)` | in one transaction: pair rows, `card_links` rows, scan row, call rows |
| `RecordScanFailure(ctx, uid, hash, err, next)` | scan row `retry` or `failed`, call rows |
| `RejectContradiction(ctx, a, b)` | delete `auto` `supersedes`/`conflicts` links between a and b (both directions), set pair verdict `rejected`; returns the removed link count |
