-- Schema version 9: markdown source (feature 031).
-- Forward-only. No data is lost: every existing row keeps its values and the new columns are NULL.
-- No existing item becomes stale. The scope_changes table is rebuilt (SQLite cannot change a CHECK
-- in place) and all its rows are copied.
-- scope_folders is created before items.folder_id, because that column references it.
-- ALTER TABLE ADD COLUMN with REFERENCES needs a NULL default, so folder_id is nullable.

CREATE TABLE scope_folders (
    id            INTEGER PRIMARY KEY,
    source_id     INTEGER NOT NULL UNIQUE REFERENCES sources(id) ON DELETE CASCADE,
    root_path     TEXT NOT NULL,               -- source root, after redact
    scope         TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    reason        TEXT NOT NULL,               -- 'folder <name>', 'no match', 'bundle invalid', ...
    first_seen_at TEXT NOT NULL,               -- UTC RFC 3339
    checked_at    TEXT NOT NULL                -- last recompute that read this folder
);

ALTER TABLE items ADD COLUMN stale_at TEXT;    -- UTC RFC 3339; NULL = active
ALTER TABLE items ADD COLUMN folder_id INTEGER REFERENCES scope_folders(id) ON DELETE SET NULL;
ALTER TABLE source_files ADD COLUMN file_hash TEXT;  -- 'sha256:<hex>' of the raw file bytes; NULL for other kinds

CREATE INDEX idx_items_stale ON items(stale_at) WHERE stale_at IS NOT NULL;
CREATE INDEX idx_source_files_hash ON source_files(file_hash) WHERE file_hash IS NOT NULL;

-- scope_changes: widen the source_kind CHECK to ('repo', 'folder').
CREATE TABLE scope_changes_new (
    id          INTEGER PRIMARY KEY,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('repo', 'folder')),
    source_key  TEXT NOT NULL,                 -- scope_repos.origin, or root_path when origin is NULL; folder root_path
    old_scope   TEXT NOT NULL CHECK (old_scope IN ('personal', 'team')),
    new_scope   TEXT NOT NULL CHECK (new_scope IN ('personal', 'team')),
    reason      TEXT NOT NULL,
    changed_at  TEXT NOT NULL                  -- UTC RFC 3339
);
INSERT INTO scope_changes_new(id, source_kind, source_key, old_scope, new_scope, reason, changed_at)
    SELECT id, source_kind, source_key, old_scope, new_scope, reason, changed_at FROM scope_changes;
DROP TABLE scope_changes;
ALTER TABLE scope_changes_new RENAME TO scope_changes;
CREATE INDEX idx_scope_changes_time ON scope_changes(changed_at DESC);

INSERT OR IGNORE INTO settings(key, value) VALUES
    ('search.stale_pct',           '30'),
    ('markdown.max_segment_chars', '8000'),
    ('markdown.max_file_bytes',    '1048576');
