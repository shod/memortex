-- Schema version 6: card contradiction detection (feature 023).
-- Forward-only. contradiction_scans keeps one row per scanned card, contradiction_pairs one row
-- per checked pair, contradiction_calls the metering of every LLM call of the detection.
-- Cards are referenced by uid, which survives re-processing.
-- New default settings use INSERT OR IGNORE, so values set by the user stay.

CREATE TABLE contradiction_scans (
    card_uid        TEXT PRIMARY KEY,
    text_hash       TEXT NOT NULL,     -- SHA-256 hex of title + "\n" + summary at scan time
    status          TEXT NOT NULL CHECK (status IN ('done', 'retry', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,  -- failed attempts since the last success
    next_attempt_at TEXT,              -- RFC 3339 UTC; set for retry
    last_error      TEXT,              -- masked, up to 500 characters
    scanned_at      TEXT NOT NULL
);

CREATE TABLE contradiction_pairs (
    older_uid  TEXT NOT NULL,
    newer_uid  TEXT NOT NULL,
    older_hash TEXT NOT NULL,          -- text hash of the older card at check time
    newer_hash TEXT NOT NULL,          -- text hash of the newer card at check time
    verdict    TEXT NOT NULL CHECK (verdict IN ('supersedes', 'conflicts', 'none', 'rejected')),
    reason     TEXT NOT NULL DEFAULT '',  -- masked LLM reason, up to 200 characters
    checked_at TEXT NOT NULL,
    PRIMARY KEY (older_uid, newer_uid)
);

CREATE TABLE contradiction_calls (
    id             INTEGER PRIMARY KEY,
    older_uid      TEXT NOT NULL,
    newer_uid      TEXT NOT NULL,
    attempt        INTEGER NOT NULL,   -- 1 or 2 (repeat after an invalid answer)
    provider       TEXT NOT NULL,
    model          TEXT NOT NULL,
    prompt_version INTEGER NOT NULL,
    tokens_in      INTEGER NOT NULL DEFAULT 0,
    tokens_out     INTEGER NOT NULL DEFAULT 0,
    cost_usd       REAL NOT NULL DEFAULT 0,
    cost_reported  INTEGER NOT NULL DEFAULT 0,  -- 1 when the provider reported the cost
    outcome        TEXT NOT NULL CHECK (outcome IN ('verdict', 'invalid', 'error', 'limit')),
    error          TEXT,               -- masked
    started_at     TEXT NOT NULL,
    ended_at       TEXT NOT NULL,
    budget_day     TEXT NOT NULL
);
CREATE INDEX idx_contradiction_calls_day ON contradiction_calls(budget_day);

-- Cards are looked up by uid alone; the unique index (origin, uid) does not serve that.
CREATE INDEX IF NOT EXISTS idx_cards_uid ON cards(uid);

INSERT OR IGNORE INTO settings(key, value) VALUES
    ('contradict.max_pairs',  '3'),
    ('contradict.daily_usd',  '0.20');
