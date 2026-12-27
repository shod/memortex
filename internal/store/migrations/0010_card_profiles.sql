-- Schema version 10: prompt profiles (feature 032).
-- Forward-only. No data is lost: every existing card and llm_calls row reads profile 'default'
-- version 1 through the column defaults.
-- prompt_profiles stays empty until the profile runner registers the loaded profiles.

ALTER TABLE cards ADD COLUMN profile_id TEXT NOT NULL DEFAULT 'default';
ALTER TABLE cards ADD COLUMN profile_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE llm_calls ADD COLUMN profile_id TEXT NOT NULL DEFAULT 'default';
ALTER TABLE llm_calls ADD COLUMN profile_version INTEGER NOT NULL DEFAULT 1;

-- Drift check: which cards were made with an older profile version.
CREATE INDEX idx_cards_profile ON cards(profile_id, profile_version);

CREATE TABLE prompt_profiles (
    id           TEXT PRIMARY KEY,              -- profile id, for example 'default'
    version      INTEGER NOT NULL,              -- current version of the profile
    content_hash TEXT NOT NULL,                 -- hash of the profile content
    layer        TEXT NOT NULL,                 -- 'builtin', 'pack:<id>' or 'bundle'
    state        TEXT NOT NULL CHECK (state IN ('active', 'disabled')),
    drift        INTEGER NOT NULL DEFAULT 0,    -- 1 when the content changed without a higher version
    updated_at   TEXT NOT NULL                  -- UTC RFC 3339
);

CREATE TABLE profile_state (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    bundle_state   TEXT NOT NULL CHECK (bundle_state IN ('none', 'ok', 'invalid')),
    problems_json  TEXT NOT NULL DEFAULT '[]',
    checked_at     TEXT,
    requeued_total INTEGER NOT NULL DEFAULT 0,
    packs_json     TEXT NOT NULL DEFAULT '[]',  -- JSON array of the loaded pack ids
    custom_types   INTEGER NOT NULL DEFAULT 0   -- declared card types that are not built in
);
INSERT INTO profile_state(id, bundle_state) VALUES (1, 'none');
