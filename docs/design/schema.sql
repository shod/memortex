-- =====================================================================
--  Second Brain — SQLite schema (schema version 18, PRAGMA user_version = 18)
--  Daemon: Go + modernc.org/sqlite; search: FTS5 + BM25 + a freshness factor
--  Data flow: sources -> source_files (read position) -> items (session/mail)
--             -> segments (text pieces, queue) -> cards (LLM) -> cards_fts (index)
-- =====================================================================

PRAGMA journal_mode = WAL;        -- readers (MCP, panel) do not block the writer (daemon)
PRAGMA foreign_keys = ON;
PRAGMA busy_timeout = 5000;
PRAGMA user_version = 13;     -- schema version for migrations

-- ---------------------------------------------------------------------
-- 1. Sources and their sync state
-- ---------------------------------------------------------------------
CREATE TABLE sources (
    id              INTEGER PRIMARY KEY,
    kind            TEXT NOT NULL,              -- claude_code | codex | github | gitlab | gmail | notion | obsidian | markdown | manual | outcome (agent outcomes)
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
    error           TEXT,
    -- collector counters (migration 0002)
    segments_new     INTEGER NOT NULL DEFAULT 0, -- new segments per run
    segments_skipped INTEGER NOT NULL DEFAULT 0, -- segments marked skipped
    lines_total      INTEGER NOT NULL DEFAULT 0, -- JSONL lines read
    parse_errors     INTEGER NOT NULL DEFAULT 0  -- lines that did not parse as JSON
);
CREATE INDEX idx_sync_runs_source_time ON sync_runs(source_id, started_at DESC);
-- The last finished run of each source for the status (migration 0018).
CREATE INDEX idx_sync_runs_source_finished
    ON sync_runs(source_id, finished_at DESC, id DESC) WHERE finished_at IS NOT NULL;

-- Active source warnings (migration 0002): one row per kind.
-- The collector raises and clears them; `status` shows them to the user.
CREATE TABLE source_warnings (
    id        INTEGER PRIMARY KEY,
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    kind      TEXT NOT NULL,   -- format | retention | root_missing | watch_failed
    message   TEXT NOT NULL,   -- safe text: no collected text, may contain the root path
    raised_at TEXT NOT NULL,
    UNIQUE (source_id, kind)
);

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
    open_offset     INTEGER NOT NULL DEFAULT 0, -- start of the open segment in the file (migration 0002); the file is re-read from here
    item_id         INTEGER REFERENCES items(id) ON DELETE SET NULL,
    state           TEXT NOT NULL DEFAULT 'active', -- active | idle | gone (file deleted — the data stays in the database)
    file_hash       TEXT,                       -- migration 0009: 'sha256:<hex>' of the raw file bytes (markdown); NULL for other kinds
    UNIQUE (source_id, path)
);
CREATE INDEX idx_source_files_state ON source_files(state, last_line_at);
CREATE INDEX idx_source_files_hash ON source_files(file_hash) WHERE file_hash IS NOT NULL;  -- move and revive lookup

-- ---------------------------------------------------------------------
-- 4. Items: one session / mail / issue / page. Metadata only.
--    The text lives in segments (a mail has one segment, a session has many).
-- ---------------------------------------------------------------------
CREATE TABLE items (
    id              INTEGER PRIMARY KEY,
    source_id       INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    external_id     TEXT NOT NULL,              -- sessionId, message-id, issue number, page id
    kind            TEXT NOT NULL,              -- session | email | issue | pr | commit | page | note | outcome | file (markdown)
    project_id      INTEGER REFERENCES projects(id) ON DELETE SET NULL,
    title           TEXT,                       -- for a session: the first user request (truncated)
    url             TEXT,                       -- link to the original or a file path
    author          TEXT,
    meta_json       TEXT NOT NULL DEFAULT '{}', -- cwd, gitBranch, CLI version, etc.
    started_at      TEXT,
    occurred_at     TEXT NOT NULL,              -- time of the last event (the base for freshness)
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    scope           TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    repo_id         INTEGER REFERENCES scope_repos(id) ON DELETE SET NULL, -- repository of the working folder
    touched_outside INTEGER NOT NULL DEFAULT 0 CHECK (touched_outside IN (0, 1)), -- sticky
    stale_at        TEXT,                       -- migration 0009: UTC RFC 3339; the markdown file is gone or its source is removed; NULL = active
    folder_id       INTEGER REFERENCES scope_folders(id) ON DELETE SET NULL, -- migration 0009: folder of a markdown item
    UNIQUE (source_id, external_id)
);
CREATE INDEX idx_items_project ON items(project_id, occurred_at DESC);
CREATE INDEX idx_items_stale ON items(stale_at) WHERE stale_at IS NOT NULL;  -- stale counts for `status`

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
    status          TEXT NOT NULL DEFAULT 'pending', -- pending | processing | carded | skipped | failed | open (an open segment of a session that is still growing)
    skip_reason     TEXT,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TEXT,
    last_error      TEXT,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    scope           TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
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
    card_type       TEXT NOT NULL DEFAULT 'note', -- note | decision | task | error_fix | howto | person | idea | run | outcome (outcome — from the agent only, no LLM)
    title           TEXT NOT NULL,
    summary         TEXT NOT NULL,              -- 2–4 sentences: "what this is about"
    keywords        TEXT NOT NULL DEFAULT '',   -- keywords + word forms/synonyms in RU/EN (LLM)
    questions       TEXT NOT NULL DEFAULT '',   -- questions the card answers (LLM)
    atoms_json      TEXT NOT NULL DEFAULT '[]', -- [{"type":"decision|error|fact|command|...","text":"verbatim"}]; the types reason | rejected | problem are written only by the agent outcome path
    atoms_text      TEXT NOT NULL DEFAULT '',   -- flat text of the atoms for FTS
    importance      INTEGER NOT NULL DEFAULT 1, -- 1..3 from the LLM; 4 = agent outcome (checked in the store Go code: 1..4); a multiplier in ranking
    pinned          INTEGER NOT NULL DEFAULT 0, -- a pinned card does not age ("who am I", key decisions)
    occurred_at     TEXT NOT NULL,              -- copy of items.occurred_at for freshness without a JOIN
    -- origin and cost
    model           TEXT,                       -- claude-haiku-…, claude -p, codex-default
    prompt_version  INTEGER NOT NULL DEFAULT 1, -- the prompt changed → the cards can be rebuilt
    tokens_in       INTEGER NOT NULL DEFAULT 0,
    tokens_out      INTEGER NOT NULL DEFAULT 0,
    cost_usd        REAL    NOT NULL DEFAULT 0,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    -- exchange between instances (migration 0005): NULL for old cards until EnsureCardIdentity fills them
    uid             TEXT,                       -- ULID, set on insert, never changes
    origin          TEXT,                       -- instance id of the author
    sync_hash       TEXT,                       -- hash of the imported note; NULL for own cards
    scope           TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    profile_id      TEXT NOT NULL DEFAULT 'default', -- migration 0010: prompt profile that made the card
    profile_version INTEGER NOT NULL DEFAULT 1,      -- migration 0010: version of that profile
    UNIQUE (item_id, seq)
);
CREATE INDEX idx_cards_project ON cards(project_id, occurred_at DESC);
-- Drift check: which cards were made with an older profile version (migration 0010).
CREATE INDEX idx_cards_profile ON cards(profile_id, profile_version);
CREATE INDEX idx_cards_type    ON cards(card_type, occurred_at DESC);
CREATE INDEX idx_cards_ns      ON cards(namespace, occurred_at DESC);
-- SQLite treats NULLs as distinct, so the unique index allows the NULL rows of old cards.
CREATE UNIQUE INDEX idx_cards_origin_uid ON cards(origin, uid);
-- Cards are looked up by uid alone; the unique index (origin, uid) does not serve that (migration 0006).
CREATE INDEX idx_cards_uid ON cards(uid);
-- Covering index for the card counts and the cost sum of the status (migration 0018).
CREATE INDEX idx_cards_counts
    ON cards(item_id, scope, project_id, occurred_at, uid, sync_hash, cost_usd);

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
    scope           TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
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
    scope           TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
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
    ('budget.daily_usd',      '1.00'),
    ('llm.timeout_s',              '300'),   -- migration 0003
    ('llm.price_in_usd_per_mtok',  '0.10'),
    ('llm.price_out_usd_per_mtok', '0.50'),
    ('contradict.max_pairs',       '3'),      -- migration 0006
    ('contradict.daily_usd',       '0.20'),
    ('quality.thin_chars',         '40'),     -- migration 0007
    ('quality.dup_threshold_pct',  '80'),
    ('quality.unused_days',        '30'),
    ('quality.worst_limit',        '20'),
    ('search.feedback_wrong_pct',  '30'),
    ('search.feedback_useful_pct', '120'),
    ('feedback.reason_max',        '500'),
    ('search.stale_pct',           '30'),     -- migration 0009
    ('markdown.max_segment_chars', '8000'),
    ('markdown.max_file_bytes',    '1048576');

-- ---------------------------------------------------------------------
-- 9a. Card generation (migration 0003)
-- ---------------------------------------------------------------------
-- One row per provider call (all outcomes); the daily budget is computed from it.
CREATE TABLE llm_calls (
    id             INTEGER PRIMARY KEY,
    batch_id       INTEGER NOT NULL,   -- no FK: the segments of the batch can be deleted later
    item_id        INTEGER REFERENCES items(id) ON DELETE SET NULL,
    part           INTEGER NOT NULL DEFAULT 0,  -- part of a large segment; 0 = the whole segment
    attempt        INTEGER NOT NULL,   -- 1 = first request, 2 = retry with the validation error
    provider       TEXT NOT NULL,      -- claude-cli | anthropic-api | codex-cli
    model          TEXT NOT NULL,
    prompt_version INTEGER NOT NULL,
    outcome        TEXT NOT NULL CHECK (outcome IN ('cards', 'skip', 'invalid', 'error', 'limit')),
    cards          INTEGER NOT NULL DEFAULT 0,  -- cards saved from this call
    tokens_in      INTEGER NOT NULL DEFAULT 0,
    tokens_out     INTEGER NOT NULL DEFAULT 0,
    cost_usd       REAL NOT NULL DEFAULT 0,
    cost_reported  INTEGER NOT NULL DEFAULT 0,  -- 1 when the provider reported the cost
    error          TEXT,               -- safe text, up to 500 characters
    started_at     TEXT NOT NULL,
    ended_at       TEXT NOT NULL,
    budget_day     TEXT NOT NULL,      -- local date YYYY-MM-DD of ended_at
    profile_id      TEXT NOT NULL DEFAULT 'default', -- migration 0010: prompt profile of the call
    profile_version INTEGER NOT NULL DEFAULT 1       -- migration 0010: version of that profile
);
CREATE INDEX idx_llm_calls_day ON llm_calls(budget_day);
CREATE INDEX idx_llm_calls_batch ON llm_calls(batch_id);

-- The single state row of the card generator; only the generator writes it, `status` reads it.
CREATE TABLE carder_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    state         TEXT NOT NULL,       -- idle | working | paused_budget | paused_limit | not_ready | stopped
    reason        TEXT,                -- safe text
    resume_at     TEXT,                -- UTC; set for the two pause states
    provider      TEXT,
    model         TEXT,
    exhausted_day TEXT,                -- last budget day with a budget.exhausted event
    updated_at    TEXT NOT NULL
);

-- ---------------------------------------------------------------------
-- 9b. MCP tool failures (migration 0004)
-- ---------------------------------------------------------------------
-- One row per failed MCP tool call; the failure list for the user is built from it.
CREATE TABLE mcp_failures (
    id        INTEGER PRIMARY KEY,
    tool      TEXT NOT NULL,   -- name of the MCP tool
    error     TEXT NOT NULL,   -- safe error text, masked
    failed_at TEXT NOT NULL    -- UTC
);
CREATE INDEX idx_mcp_failures_time ON mcp_failures(failed_at DESC);

-- ---------------------------------------------------------------------
-- 9c. Card exchange between instances (migration 0005, feature 020)
--     The cards columns uid, origin, sync_hash are in section 6.
-- ---------------------------------------------------------------------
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

-- ---------------------------------------------------------------------
-- 9d. Card contradiction detection (migration 0006, feature 023)
--     Cards are referenced by uid, which survives re-processing.
-- ---------------------------------------------------------------------
-- One row per scanned card.
CREATE TABLE contradiction_scans (
    card_uid        TEXT PRIMARY KEY,
    text_hash       TEXT NOT NULL,     -- SHA-256 hex of title + "\n" + summary at scan time
    status          TEXT NOT NULL CHECK (status IN ('done', 'retry', 'failed')),
    attempts        INTEGER NOT NULL DEFAULT 0,  -- failed attempts since the last success
    next_attempt_at TEXT,              -- RFC 3339 UTC; set for retry
    last_error      TEXT,              -- masked, up to 500 characters
    scanned_at      TEXT NOT NULL
);

-- One row per checked pair.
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

-- Metering of every LLM call of the detection.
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

-- ---------------------------------------------------------------------
-- 9e. Card quality and card feedback (migration 0007, feature 028)
--     Marks, counters and usage are keyed on card_uid (no foreign key) because a batch
--     re-process deletes cards and inserts new ids with the same uid. A row whose uid has
--     no card is an orphan: reads never count it and each quality build deletes it.
--     card_quality is rebuilt every hour, so it keeps card_id with ON DELETE CASCADE.
-- ---------------------------------------------------------------------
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

-- ---------------------------------------------------------------------
-- 9b. Scope isolation (migration 0008, feature 030)
--     Every row of items, segments, cards, entities and card_links has a scope column:
--     'personal' (default) or 'team'. A row is 'team' only when every source of the row is 'team'.
-- ---------------------------------------------------------------------
CREATE TABLE scope_repos (
    id            INTEGER PRIMARY KEY,
    root_path     TEXT NOT NULL UNIQUE,        -- repository root, after redact
    origin        TEXT,                        -- host/owner/name, lower case; NULL = no origin remote
    scope         TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    reason        TEXT NOT NULL,               -- 'pattern <p>', 'bundle repository', 'no match', ...
    first_seen_at TEXT NOT NULL,               -- UTC RFC 3339
    checked_at    TEXT NOT NULL                -- last recompute that read this repository
);

-- Migration 0009 (feature 031): one row per markdown source; the scope runner recomputes it.
CREATE TABLE scope_folders (
    id            INTEGER PRIMARY KEY,
    source_id     INTEGER NOT NULL UNIQUE REFERENCES sources(id) ON DELETE CASCADE,
    root_path     TEXT NOT NULL,               -- source root, after redact
    scope         TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    reason        TEXT NOT NULL,               -- 'folder <name>', 'no match', 'bundle invalid', ...
    first_seen_at TEXT NOT NULL,               -- UTC RFC 3339
    checked_at    TEXT NOT NULL                -- last recompute that read this folder
);

CREATE TABLE item_repos (
    item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    repo_id INTEGER NOT NULL REFERENCES scope_repos(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, repo_id)
) WITHOUT ROWID;

CREATE TABLE scope_changes (
    id          INTEGER PRIMARY KEY,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('repo', 'folder')),  -- 'folder' since migration 0009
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

-- Migration 0010 (feature 032): prompt profiles. Empty until the profile runner registers them.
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

-- Team-only purge audit (feature 034): one row per deleted source.
CREATE TABLE scope_deletions (
    id          INTEGER PRIMARY KEY,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('repo', 'folder')),
    source_key  TEXT NOT NULL,                  -- origin, or root path without origin; redacted
    reason      TEXT NOT NULL,                  -- reason of the scope change, for example 'no match'
    items       INTEGER NOT NULL,               -- number of deleted items
    cards       INTEGER NOT NULL,               -- number of deleted cards
    deleted_at  TEXT NOT NULL                   -- UTC RFC 3339
);

CREATE INDEX idx_scope_deletions_time ON scope_deletions(deleted_at DESC);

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

-- =====================================================================
--  Migration 0016 (feature 044): the module contract.
--  The core migrations 0011, 0012, 0014 and 0015 are reserved and have no file: the workflow
--  tables moved to an Enterprise extension (module track "workflows"). The two
--  card indexes below are created with IF NOT EXISTS, so the step passes on a database that
--  already has them from the old steps.
-- =====================================================================

-- The live cursor of a module reads cards by (updated_at, id).
CREATE INDEX idx_cards_updated ON cards(updated_at, id);

-- Readers of the newest card of a segment (the evidence scope of a module, feature 039).
CREATE INDEX idx_cards_segment ON cards(segment_id);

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
