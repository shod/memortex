-- Schema version 18: indexes for GET /status (issue #115).
-- Forward-only. The step adds two indexes and changes no row.

-- The last finished run of each source, without a read of all runs.
CREATE INDEX IF NOT EXISTS idx_sync_runs_source_finished
    ON sync_runs(source_id, finished_at DESC, id DESC) WHERE finished_at IS NOT NULL;

-- The card counts and the cost sum of the status read only these columns. This covering index
-- lets SQLite skip the card rows, which hold long texts.
CREATE INDEX IF NOT EXISTS idx_cards_counts
    ON cards(item_id, scope, project_id, occurred_at, uid, sync_hash, cost_usd);
