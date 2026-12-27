-- Schema version 7: card quality and card feedback (feature 028).
-- Forward-only. Marks, counters and usage are keyed on card_uid (no foreign key) because a batch
-- re-process deletes cards and inserts new ids with the same uid. A row whose uid has no card is
-- an orphan: reads never count it and each quality build deletes it.
-- card_quality is rebuilt every hour, so it keeps card_id with ON DELETE CASCADE.
-- New default settings use INSERT OR IGNORE, so values set by the user stay.

CREATE TABLE card_feedback (
    id         INTEGER PRIMARY KEY,
    card_uid   TEXT NOT NULL,
    verdict    TEXT NOT NULL CHECK (verdict IN ('useful', 'wrong')),
    reason     TEXT NOT NULL DEFAULT '',   -- masked, up to 500 runes before masking
    source     TEXT NOT NULL CHECK (source IN ('agent', 'user')),
    client     TEXT NOT NULL DEFAULT '',   -- MCP client name, 'cli' or 'panel'
    created_at TEXT NOT NULL               -- UTC RFC 3339
);
CREATE INDEX idx_card_feedback_uid_time ON card_feedback(card_uid, created_at DESC);
-- Serves the 10-minute dedup check.
CREATE INDEX idx_card_feedback_dedup ON card_feedback(card_uid, verdict, source, client, created_at);

CREATE TABLE card_feedback_counts (
    card_uid TEXT PRIMARY KEY,
    useful   INTEGER NOT NULL DEFAULT 0,
    wrong    INTEGER NOT NULL DEFAULT 0,
    last_at  TEXT NOT NULL
);

CREATE TABLE card_usage (
    card_uid     TEXT PRIMARY KEY,
    returns      INTEGER NOT NULL DEFAULT 0,  -- times in an agent result list
    opens        INTEGER NOT NULL DEFAULT 0,  -- times opened by id
    last_used_at TEXT NOT NULL
);

CREATE TABLE card_quality (
    card_id     INTEGER PRIMARY KEY REFERENCES cards(id) ON DELETE CASCADE,
    thin        INTEGER NOT NULL,             -- 0 or 1
    thin_reason TEXT NOT NULL DEFAULT '',     -- 'short' or 'repeats_title'
    dup_group   INTEGER,                      -- NULL or the smallest card id of the group
    dup_score   INTEGER                       -- percent 0..100, NULL when no group
);
CREATE INDEX idx_card_quality_dup_group ON card_quality(dup_group);

CREATE TABLE quality_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    built_at      TEXT,                       -- NULL before the first build
    cards_checked INTEGER NOT NULL DEFAULT 0,
    duration_ms   INTEGER NOT NULL DEFAULT 0,
    status        TEXT NOT NULL DEFAULT 'never' CHECK (status IN ('never', 'ok', 'failed')),
    error_class   TEXT NOT NULL DEFAULT ''    -- no card text
);
INSERT INTO quality_state(id, status) VALUES (1, 'never');

INSERT OR IGNORE INTO settings(key, value) VALUES
    ('quality.thin_chars',         '40'),
    ('quality.dup_threshold_pct',  '80'),
    ('quality.unused_days',        '30'),
    ('quality.worst_limit',        '20'),
    ('search.feedback_wrong_pct',  '30'),
    ('search.feedback_useful_pct', '120'),
    ('feedback.reason_max',        '500');
