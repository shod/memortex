-- Schema version 13: scope in MCP and the team-only purge audit (feature 034).
-- Forward-only. No existing row changes: the migration only adds one table and one index.
-- scope_deletions stays empty until the team-only purge deletes the items of a source.

CREATE TABLE scope_deletions (
    id          INTEGER PRIMARY KEY,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('repo', 'folder')),
    source_key  TEXT NOT NULL,                  -- origin, or root path without origin; redacted
    reason      TEXT NOT NULL,                  -- reason of the scope change, for example 'no match'
    items       INTEGER NOT NULL,               -- number of deleted items
    cards       INTEGER NOT NULL,               -- number of deleted cards
    deleted_at  TEXT NOT NULL                   -- UTC RFC 3339
);

CREATE INDEX idx_scope_deletions_time ON scope_deletions(deleted_at DESC);
