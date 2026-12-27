-- Schema version 2: Claude Code session collector (feature 004).
-- Forward-only. open_offset: start of the open segment in a source file.
-- sync_runs counters: segments and lines seen in one run.
-- source_warnings: active warnings per source (one row per kind).

ALTER TABLE source_files ADD COLUMN open_offset INTEGER NOT NULL DEFAULT 0;

ALTER TABLE sync_runs ADD COLUMN segments_new     INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sync_runs ADD COLUMN segments_skipped INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sync_runs ADD COLUMN lines_total      INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sync_runs ADD COLUMN parse_errors     INTEGER NOT NULL DEFAULT 0;

CREATE TABLE source_warnings (
    id        INTEGER PRIMARY KEY,
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    kind      TEXT NOT NULL,   -- format | retention | root_missing | watch_failed
    message   TEXT NOT NULL,   -- safe text: no collected text, may hold a root path
    raised_at TEXT NOT NULL,
    UNIQUE (source_id, kind)
);
