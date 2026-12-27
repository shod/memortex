-- =====================================================================
--  Second Brain — SQLite schema (schema version 1, PRAGMA user_version = 1)
--  Daemon: Go + modernc.org/sqlite; search: FTS5 + BM25 + a freshness factor
--  Data flow: sources -> source_files (read position) -> items (session/mail)
--             -> segments (text pieces, queue) -> cards (LLM) -> cards_fts (index)
-- =====================================================================


-- ---------------------------------------------------------------------
-- 1. Sources and their sync state
-- ---------------------------------------------------------------------
CREATE TABLE sources (
    id              INTEGER PRIMARY KEY,
    kind            TEXT NOT NULL,              -- claude_code | codex | github | gitlab | gmail | notion | obsidian | manual
    name            TEXT NOT NULL UNIQUE,       -- "Claude Code (home PC)", "GitHub alex"
    namespace       TEXT NOT NULL DEFAULT 'personal', -- personal | work: keeps personal and work data apart
    config_json     TEXT NOT NULL DEFAULT '{}', -- paths, filters; the token comes from the keychain and is NOT stored here
    cursor          TEXT,                       -- incremental sync position (offset, since, historyId)
    enabled         INTEGER NOT NULL DEFAULT 1,
    sync_interval_s INTEGER NOT NULL DEFAULT 900,  -- 15 minutes
    last_sync_at    TEXT,
    last_error      TEXT,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- Every sync run: for the tray icon, the dashboard and cost tracking
CREATE TABLE sync_runs (
    id              INTEGER PRIMARY KEY,
    source_id       INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    trigger         TEXT NOT NULL DEFAULT 'timer',  -- timer | watcher | manual
    started_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    finished_at     TEXT,
    status          TEXT NOT NULL DEFAULT 'running', -- running | ok | partial | failed
    items_seen      INTEGER NOT NULL DEFAULT 0,
    items_new       INTEGER NOT NULL DEFAULT 0,
    items_updated   INTEGER NOT NULL DEFAULT 0,
    cards_created   INTEGER NOT NULL DEFAULT 0,
    cost_usd        REAL    NOT NULL DEFAULT 0,
    error           TEXT
);
CREATE INDEX idx_sync_runs_source_time ON sync_runs(source_id, started_at DESC);

-- ---------------------------------------------------------------------
-- 2. Projects (link to PROJECT_STATUS.md / repositories)
-- ---------------------------------------------------------------------
CREATE TABLE projects (
    id              INTEGER PRIMARY KEY,
    slug            TEXT NOT NULL UNIQUE,       -- scribe, lumen, tripbot
    name            TEXT NOT NULL,
    namespace       TEXT NOT NULL DEFAULT 'personal',
    local_path      TEXT,                       -- C:\Projects\scribe — Claude Code sessions are matched to the project by this path
    repo_url        TEXT,
    aliases         TEXT,                       -- comma-separated: "lumenapp, lumen"
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- ---------------------------------------------------------------------
-- 3. Source files with a read position (Claude Code / Codex sessions, etc.)
--    The daemon reads only the tail of the file, from byte_offset.
-- ---------------------------------------------------------------------
CREATE TABLE source_files (
    id              INTEGER PRIMARY KEY,
    source_id       INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    path            TEXT NOT NULL,              -- absolute path to the .jsonl file
    size_bytes      INTEGER NOT NULL DEFAULT 0, -- size at the last read
    mtime           TEXT,                       -- mtime at the last read
    byte_offset     INTEGER NOT NULL DEFAULT 0, -- how many bytes are read (always right after '\n')
    last_line_uuid  TEXT,                       -- uuid of the last processed line
    last_line_at    TEXT,                       -- timestamp of the last line: for the 30-minute "silence" check
    item_id         INTEGER REFERENCES items(id) ON DELETE SET NULL,
    state           TEXT NOT NULL DEFAULT 'active', -- active | idle | gone (file deleted — the data stays in the database)
    UNIQUE (source_id, path)
);
CREATE INDEX idx_source_files_state ON source_files(state, last_line_at);

-- ---------------------------------------------------------------------
-- 4. Items: one session / mail / issue / page. Metadata only.
--    The text lives in segments (a mail has one segment, a session has many).
-- ---------------------------------------------------------------------
CREATE TABLE items (
    id              INTEGER PRIMARY KEY,
    source_id       INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    external_id     TEXT NOT NULL,              -- sessionId, message-id, issue number, page id
    kind            TEXT NOT NULL,              -- session | email | issue | pr | commit | page | note
    project_id      INTEGER REFERENCES projects(id) ON DELETE SET NULL,
    title           TEXT,                       -- for a session: the first user request (truncated)
    url             TEXT,                       -- link to the original or a file path
    author          TEXT,
    meta_json       TEXT NOT NULL DEFAULT '{}', -- cwd, gitBranch, CLI version, etc.
    started_at      TEXT,
    occurred_at     TEXT NOT NULL,              -- time of the last event (the base for freshness)
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (source_id, external_id)
);
CREATE INDEX idx_items_project ON items(project_id, occurred_at DESC);

-- ---------------------------------------------------------------------
-- 5. Segments — a piece of an item that goes to the LLM. This is the card queue.
--    Session: a segment = a user message + everything up to the next user message.
--    kind = dialog (normal exchange) | run (long autonomous agent run) | doc (mail, page)
-- ---------------------------------------------------------------------
CREATE TABLE segments (
    id              INTEGER PRIMARY KEY,
    item_id         INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    seq             INTEGER NOT NULL,           -- order inside the item
    kind            TEXT NOT NULL DEFAULT 'dialog',
    from_uuid       TEXT,                       -- first JSONL line of the segment
    to_uuid         TEXT,                       -- last JSONL line of the segment
    started_at      TEXT NOT NULL,
    ended_at        TEXT NOT NULL,
    text            TEXT NOT NULL,              -- normalized and compressed text, secrets masked
    text_chars      INTEGER NOT NULL,
    stats_json      TEXT NOT NULL DEFAULT '{}', -- {"tool_calls":120,"files_changed":34,"errors":5,"commits":3}
    content_hash    TEXT NOT NULL,              -- sha256(text): avoids calling the LLM again
    redactions      INTEGER NOT NULL DEFAULT 0,
    batch_id        INTEGER,                    -- segments sent to the LLM in one batch
    -- queue
    status          TEXT NOT NULL DEFAULT 'pending', -- pending | processing | carded | skipped | failed
    skip_reason     TEXT,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TEXT,
    last_error      TEXT,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (item_id, seq)
);
CREATE INDEX idx_segments_queue ON segments(status, next_attempt_at);
CREATE INDEX idx_segments_batch ON segments(batch_id);

-- ---------------------------------------------------------------------
-- 6. Cards — what the agent searches. One batch of segments gives 0..5 cards.
-- ---------------------------------------------------------------------
CREATE TABLE cards (
    id              INTEGER PRIMARY KEY,
    item_id         INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    segment_id      INTEGER REFERENCES segments(id) ON DELETE SET NULL, -- first segment of the batch
    batch_id        INTEGER,                    -- batch of segments the card was made from
    seq             INTEGER NOT NULL DEFAULT 0, -- card number inside the item
    project_id      INTEGER REFERENCES projects(id) ON DELETE SET NULL,
    namespace       TEXT NOT NULL DEFAULT 'personal',
    card_type       TEXT NOT NULL DEFAULT 'note', -- note | decision | task | error_fix | howto | person | idea | run
    title           TEXT NOT NULL,
    summary         TEXT NOT NULL,              -- 2–4 sentences: "what this is about"
    keywords        TEXT NOT NULL DEFAULT '',   -- keywords + word forms/synonyms in RU/EN (LLM)
    questions       TEXT NOT NULL DEFAULT '',   -- questions the card answers (LLM)
    atoms_json      TEXT NOT NULL DEFAULT '[]', -- [{"type":"decision|error|fact|command","text":"verbatim"}]
    atoms_text      TEXT NOT NULL DEFAULT '',   -- flat text of the atoms for FTS
    importance      INTEGER NOT NULL DEFAULT 1, -- 1..3, a multiplier in ranking
    pinned          INTEGER NOT NULL DEFAULT 0, -- a pinned card does not age ("who am I", key decisions)
    occurred_at     TEXT NOT NULL,              -- copy of items.occurred_at for freshness without a JOIN
    -- origin and cost
    model           TEXT,                       -- claude-haiku-…, claude -p
    prompt_version  INTEGER NOT NULL DEFAULT 1, -- the prompt changed → the cards can be rebuilt
    tokens_in       INTEGER NOT NULL DEFAULT 0,
    tokens_out      INTEGER NOT NULL DEFAULT 0,
    cost_usd        REAL    NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    UNIQUE (item_id, seq)
);
CREATE INDEX idx_cards_project ON cards(project_id, occurred_at DESC);
CREATE INDEX idx_cards_type    ON cards(card_type, occurred_at DESC);
CREATE INDEX idx_cards_ns      ON cards(namespace, occurred_at DESC);

-- ---------------------------------------------------------------------
-- 7. Full-text index (BM25). External content: the text is stored once, in cards.
--    unicode61 + remove_diacritics: works for RU and EN. Russian is not stemmed,
--    so the LLM puts the main word forms of each Russian keyword into keywords.
--    prefix='2 3' speeds up prefix search: "authoriz*".
-- ---------------------------------------------------------------------
CREATE VIRTUAL TABLE cards_fts USING fts5(
    title, keywords, questions, summary, atoms_text,
    content = 'cards',
    content_rowid = 'id',
    tokenize = "unicode61 remove_diacritics 2",
    prefix = '2 3'
);

-- ё/Ё are folded to е/Е on the way into the index (unicode61 does not fold them; see research R4).
-- The same fold must be applied to the query text. Old values in 'delete' use the same wrap
-- so the removed tokens match the indexed ones.
CREATE TRIGGER cards_ai AFTER INSERT ON cards BEGIN
    INSERT INTO cards_fts(rowid, title, keywords, questions, summary, atoms_text)
    VALUES (new.id, replace(replace(new.title,'ё','е'),'Ё','Е'), replace(replace(new.keywords,'ё','е'),'Ё','Е'), replace(replace(new.questions,'ё','е'),'Ё','Е'), replace(replace(new.summary,'ё','е'),'Ё','Е'), replace(replace(new.atoms_text,'ё','е'),'Ё','Е'));
END;
CREATE TRIGGER cards_ad AFTER DELETE ON cards BEGIN
    INSERT INTO cards_fts(cards_fts, rowid, title, keywords, questions, summary, atoms_text)
    VALUES ('delete', old.id, replace(replace(old.title,'ё','е'),'Ё','Е'), replace(replace(old.keywords,'ё','е'),'Ё','Е'), replace(replace(old.questions,'ё','е'),'Ё','Е'), replace(replace(old.summary,'ё','е'),'Ё','Е'), replace(replace(old.atoms_text,'ё','е'),'Ё','Е'));
END;
CREATE TRIGGER cards_au AFTER UPDATE OF title, keywords, questions, summary, atoms_text ON cards BEGIN
    INSERT INTO cards_fts(cards_fts, rowid, title, keywords, questions, summary, atoms_text)
    VALUES ('delete', old.id, replace(replace(old.title,'ё','е'),'Ё','Е'), replace(replace(old.keywords,'ё','е'),'Ё','Е'), replace(replace(old.questions,'ё','е'),'Ё','Е'), replace(replace(old.summary,'ё','е'),'Ё','Е'), replace(replace(old.atoms_text,'ё','е'),'Ё','Е'));
    INSERT INTO cards_fts(rowid, title, keywords, questions, summary, atoms_text)
    VALUES (new.id, replace(replace(new.title,'ё','е'),'Ё','Е'), replace(replace(new.keywords,'ё','е'),'Ё','Е'), replace(replace(new.questions,'ё','е'),'Ё','Е'), replace(replace(new.summary,'ё','е'),'Ё','Е'), replace(replace(new.atoms_text,'ё','е'),'Ё','Е'));
END;

-- ---------------------------------------------------------------------
-- 8. Knowledge graph: entities (technologies, people, topics) and links between cards
-- ---------------------------------------------------------------------
CREATE TABLE entities (
    id              INTEGER PRIMARY KEY,
    kind            TEXT NOT NULL,              -- tech | person | topic | org | file
    name            TEXT NOT NULL,              -- normalized: "sqlite", "fts5"
    display_name    TEXT NOT NULL,
    UNIQUE (kind, name)
);

CREATE TABLE card_entities (
    card_id         INTEGER NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
    entity_id       INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    PRIMARY KEY (card_id, entity_id)
) WITHOUT ROWID;
CREATE INDEX idx_card_entities_entity ON card_entities(entity_id);

CREATE TABLE card_links (
    src_card_id     INTEGER NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
    dst_card_id     INTEGER NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
    relation        TEXT NOT NULL DEFAULT 'related', -- related | supersedes | fixes | continues
    weight          REAL NOT NULL DEFAULT 1.0,
    origin          TEXT NOT NULL DEFAULT 'auto',    -- auto (shared entities/LLM) | manual (from the panel)
    PRIMARY KEY (src_card_id, dst_card_id, relation)
) WITHOUT ROWID;
CREATE INDEX idx_card_links_dst ON card_links(dst_card_id);

-- ---------------------------------------------------------------------
-- 9. Daemon settings (model, provider, half-life, etc.)
-- ---------------------------------------------------------------------
CREATE TABLE settings (
    key             TEXT PRIMARY KEY,
    value           TEXT NOT NULL
) WITHOUT ROWID;

INSERT INTO settings(key, value) VALUES
    ('search.half_life_days', '120'),
    ('search.top_k',          '8'),
    ('search.candidates',     '50'),
    ('llm.provider',          'claude-cli'),
    ('llm.model',             'haiku'),
    ('llm.max_card_chars',    '12000'),
    ('cc.idle_minutes',       '30'),     -- the session went quiet → segments go to the queue
    ('cc.run_min_tool_calls', '40'),     -- threshold of the run mode
    ('cc.run_min_minutes',    '30'),
    ('cc.min_user_turns',     '2'),      -- fewer → skipped without the LLM
    ('cc.min_chars',          '500'),
    ('budget.daily_cards',    '300'),
    ('budget.daily_usd',      '1.00');

-- ---------------------------------------------------------------------
-- 10. Convenient views for the panel and the tray
-- ---------------------------------------------------------------------
CREATE VIEW v_status AS
SELECT
    (SELECT COUNT(*) FROM segments WHERE status = 'pending') AS queue_pending,
    (SELECT COUNT(*) FROM segments WHERE status = 'failed')  AS queue_failed,
    (SELECT COUNT(*) FROM cards)                             AS cards_total,
    (SELECT ROUND(COALESCE(SUM(cost_usd),0), 4) FROM cards)  AS cost_total_usd,
    (SELECT MAX(finished_at) FROM sync_runs WHERE status IN ('ok','partial')) AS last_sync_at;

CREATE VIEW v_source_stats AS
SELECT s.id, s.name, s.kind, s.enabled, s.last_sync_at, s.last_error,
       COUNT(DISTINCT i.id) AS items,
       COUNT(c.id)          AS cards
FROM sources s
LEFT JOIN items i ON i.source_id = s.id
LEFT JOIN cards c ON c.item_id  = i.id
GROUP BY s.id;
