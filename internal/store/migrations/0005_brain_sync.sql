-- Schema version 5: card exchange between instances (feature 020).
-- Forward-only. cards gets uid/origin/sync_hash; the sync_* tables keep the import
-- state; exchange_state and exchange_warnings keep the status of the last exchange.
-- uid and origin stay NULL for old cards until EnsureCardIdentity fills them.
-- SQLite treats NULLs as distinct, so the unique index allows the NULL rows.

ALTER TABLE cards ADD COLUMN uid TEXT;        -- ULID, set on insert, never changes
ALTER TABLE cards ADD COLUMN origin TEXT;     -- instance id of the author
ALTER TABLE cards ADD COLUMN sync_hash TEXT;  -- hash of the imported note; NULL for own cards
CREATE UNIQUE INDEX idx_cards_origin_uid ON cards(origin, uid);

-- Known instances, for display names.
CREATE TABLE sync_instances (
    id           TEXT PRIMARY KEY,   -- instance id
    name         TEXT NOT NULL,      -- last name from the instance folder header
    folder       TEXT NOT NULL,      -- instance folder name in the sync folder
    last_seen_at TEXT                -- last import run that read the header
);

-- Import state of one file of a foreign instance folder.
CREATE TABLE sync_files (
    instance_id TEXT NOT NULL,       -- foreign instance
    rel_path    TEXT NOT NULL,       -- slash path inside the instance folder
    size        INTEGER NOT NULL,    -- size at the last read
    mtime       TEXT NOT NULL,       -- change time at the last read
    hash        TEXT NOT NULL,       -- SHA-256 of the file
    uid         TEXT,                -- card uid from the frontmatter; NULL for a tombstone
    PRIMARY KEY (instance_id, rel_path)
);

-- Deleted cards: the import never inserts a card with a pair in this table.
CREATE TABLE sync_tombstones (
    origin     TEXT NOT NULL,
    uid        TEXT NOT NULL,
    deleted_at TEXT NOT NULL,        -- from the tombstone file
    PRIMARY KEY (origin, uid)
);

-- A manual link from an imported card to a card that is not here yet.
CREATE TABLE sync_pending_links (
    src_origin TEXT NOT NULL,
    src_uid    TEXT NOT NULL,
    dst_origin TEXT NOT NULL,
    dst_uid    TEXT NOT NULL,
    relation   TEXT NOT NULL,
    PRIMARY KEY (src_origin, src_uid, dst_origin, dst_uid, relation)
);

-- The single state row of the last exchange.
CREATE TABLE exchange_state (
    id                 INTEGER PRIMARY KEY CHECK (id = 1),
    started_at         TEXT,
    finished_at        TEXT,
    trigger            TEXT,         -- start | timer | card | manual
    status             TEXT,         -- ok | partial | failed | skipped
    written            INTEGER NOT NULL DEFAULT 0,  -- export
    updated            INTEGER NOT NULL DEFAULT 0,
    removed            INTEGER NOT NULL DEFAULT 0,
    tombstones_written INTEGER NOT NULL DEFAULT 0,
    imported           INTEGER NOT NULL DEFAULT 0,  -- import
    import_updated     INTEGER NOT NULL DEFAULT 0,
    deleted            INTEGER NOT NULL DEFAULT 0,
    unchanged          INTEGER NOT NULL DEFAULT 0,
    skipped            INTEGER NOT NULL DEFAULT 0,
    failed             INTEGER NOT NULL DEFAULT 0,
    error              TEXT          -- safe, redacted
);

-- Problems found in the sync folder. A new problem with the same file replaces the row.
CREATE TABLE exchange_warnings (
    id        INTEGER PRIMARY KEY,
    folder    TEXT NOT NULL,         -- instance folder name, or '' for the sync folder
    rel_path  TEXT NOT NULL,         -- '' for a folder warning
    kind      TEXT NOT NULL,         -- placeholder | partial | bad_frontmatter | unknown_format | conflict_copy | bad_header | own_instance_folder | folder_unavailable | write_failed
    message   TEXT NOT NULL,         -- safe text: a file name and a reason, no card text
    raised_at TEXT NOT NULL,
    UNIQUE (folder, rel_path)
);
