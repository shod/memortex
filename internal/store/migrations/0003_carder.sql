-- Schema version 3: card generation (feature 005).
-- Forward-only. llm_calls: one row per provider call (all outcomes), also the
-- source of the daily budget. carder_state: the single state row of the carder.
-- New default settings use INSERT OR IGNORE, so values set by the user stay.

CREATE TABLE llm_calls (
    id             INTEGER PRIMARY KEY,
    batch_id       INTEGER NOT NULL,   -- no FK: segments of a batch can be deleted later
    item_id        INTEGER REFERENCES items(id) ON DELETE SET NULL,
    part           INTEGER NOT NULL DEFAULT 0,  -- part of an oversize segment; 0 otherwise
    attempt        INTEGER NOT NULL,   -- 1 = first request, 2 = repeat with the validation error
    provider       TEXT NOT NULL,      -- claude-cli | anthropic-api
    model          TEXT NOT NULL,
    prompt_version INTEGER NOT NULL,
    outcome        TEXT NOT NULL CHECK (outcome IN ('cards', 'skip', 'invalid', 'error', 'limit')),
    cards          INTEGER NOT NULL DEFAULT 0,  -- cards stored from this call
    tokens_in      INTEGER NOT NULL DEFAULT 0,
    tokens_out     INTEGER NOT NULL DEFAULT 0,
    cost_usd       REAL NOT NULL DEFAULT 0,
    cost_reported  INTEGER NOT NULL DEFAULT 0,  -- 1 when the provider reported the cost
    error          TEXT,               -- safe, redacted, at most 500 chars
    started_at     TEXT NOT NULL,
    ended_at       TEXT NOT NULL,
    budget_day     TEXT NOT NULL       -- local date YYYY-MM-DD of ended_at
);
CREATE INDEX idx_llm_calls_day ON llm_calls(budget_day);
CREATE INDEX idx_llm_calls_batch ON llm_calls(batch_id);

CREATE TABLE carder_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    state         TEXT NOT NULL,       -- idle | working | paused_budget | paused_limit | not_ready
    reason        TEXT,                -- safe text
    resume_at     TEXT,                -- UTC; set for the two paused states
    provider      TEXT,
    model         TEXT,
    exhausted_day TEXT,                -- last budget day with a budget.exhausted event
    updated_at    TEXT NOT NULL
);

INSERT OR IGNORE INTO settings(key, value) VALUES
    ('llm.timeout_s',              '300'),
    ('llm.price_in_usd_per_mtok',  '0.10'),
    ('llm.price_out_usd_per_mtok', '0.50');
