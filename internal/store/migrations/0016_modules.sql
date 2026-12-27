-- Schema version 16: the module contract (feature 044, data-model.md section 1.2).
-- Forward-only. It adds the tracks table of the modules, the owner table of derived items, the
-- read-only view ext_cards and two indexes. It changes no existing table, column or row.

-- One row per applied step of a module track. The version of a track is MAX(version).
CREATE TABLE module_migrations (
    module     TEXT NOT NULL,                    -- track name
    version    INTEGER NOT NULL CHECK (version >= 1),
    name       TEXT NOT NULL,                    -- file name of the step
    applied_at TEXT NOT NULL,                    -- UTC time; for an adopted step, the adoption time
    PRIMARY KEY (module, version)
);

-- One row per derived item that a module created through UpsertDerivedCard.
-- No row means personal (fail closed).
CREATE TABLE module_items (
    item_id INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
    module  TEXT NOT NULL,                       -- owner module name
    scope   TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team'))
);

-- Read-only contract for module SQL. The core may change the tables behind it.
CREATE VIEW ext_cards AS
SELECT c.id,
       c.item_id,
       c.segment_id,
       c.card_type,
       COALESCE(p.slug, '') AS project,
       c.scope,
       c.occurred_at,
       c.updated_at
FROM cards c
LEFT JOIN projects p ON p.id = c.project_id;

-- Steps 14 and 15 of an existing database already created both indexes; IF NOT EXISTS keeps
-- step 16 safe there (FR-026b).
CREATE INDEX IF NOT EXISTS idx_cards_updated ON cards(updated_at, id);
CREATE INDEX IF NOT EXISTS idx_cards_segment ON cards(segment_id);
