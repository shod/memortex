-- Schema version 8: scope isolation (feature 030).
-- Forward-only. Every stored row gets a scope: 'personal' (default) or 'team'.
-- Existing rows become 'personal' through the column default. A scope recompute (a later task)
-- raises rows to 'team' only when every source of the row is 'team'.
-- scope_repos is created before items.repo_id, because that column references it.
-- ALTER TABLE ADD COLUMN with REFERENCES needs a NULL default, so repo_id is nullable.

CREATE TABLE scope_repos (
    id            INTEGER PRIMARY KEY,
    root_path     TEXT NOT NULL UNIQUE,        -- repository root, after redact
    origin        TEXT,                        -- host/owner/name, lower case; NULL = no origin remote
    scope         TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    reason        TEXT NOT NULL,               -- 'pattern <p>', 'bundle repository', 'no match', ...
    first_seen_at TEXT NOT NULL,               -- UTC RFC 3339
    checked_at    TEXT NOT NULL                -- last recompute that read this repository
);

ALTER TABLE items ADD COLUMN scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team'));
ALTER TABLE items ADD COLUMN repo_id INTEGER REFERENCES scope_repos(id) ON DELETE SET NULL;
ALTER TABLE items ADD COLUMN touched_outside INTEGER NOT NULL DEFAULT 0 CHECK (touched_outside IN (0, 1));
ALTER TABLE segments ADD COLUMN scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team'));
ALTER TABLE cards ADD COLUMN scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team'));
ALTER TABLE entities ADD COLUMN scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team'));
ALTER TABLE card_links ADD COLUMN scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team'));

CREATE TABLE item_repos (
    item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    repo_id INTEGER NOT NULL REFERENCES scope_repos(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, repo_id)
) WITHOUT ROWID;

CREATE TABLE scope_changes (
    id          INTEGER PRIMARY KEY,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('repo')),  -- 'folder' comes with feature 031
    source_key  TEXT NOT NULL,                 -- scope_repos.origin, or root_path when origin is NULL
    old_scope   TEXT NOT NULL CHECK (old_scope IN ('personal', 'team')),
    new_scope   TEXT NOT NULL CHECK (new_scope IN ('personal', 'team')),
    reason      TEXT NOT NULL,
    changed_at  TEXT NOT NULL                  -- UTC RFC 3339
);
CREATE INDEX idx_scope_changes_time ON scope_changes(changed_at DESC);

CREATE TABLE scope_state (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    bundle_state    TEXT NOT NULL CHECK (bundle_state IN ('none', 'ok', 'invalid')),
    bundle_path     TEXT,
    bundle_id       TEXT,                      -- id of bundle.yaml when the state is 'ok'; NULL otherwise
    message         TEXT,                      -- first problem, file:line:column: text
    problems_json   TEXT NOT NULL DEFAULT '[]',
    last_ok_read_at TEXT,
    checked_at      TEXT
);
INSERT INTO scope_state(id, bundle_state) VALUES (1, 'none');
