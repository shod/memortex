-- Database of schema version 15 that carries rows in foreign tables (mod_*) that point at
-- cards, items and segments. Copied from the Enterprise fixture with the tables renamed.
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
, segments_new     INTEGER NOT NULL DEFAULT 0, segments_skipped INTEGER NOT NULL DEFAULT 0, lines_total      INTEGER NOT NULL DEFAULT 0, parse_errors     INTEGER NOT NULL DEFAULT 0);
CREATE INDEX idx_sync_runs_source_time ON sync_runs(source_id, started_at DESC);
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
    state           TEXT NOT NULL DEFAULT 'active', open_offset INTEGER NOT NULL DEFAULT 0, file_hash TEXT, -- active | idle | gone (file deleted — the data stays in the database)
    UNIQUE (source_id, path)
);
CREATE INDEX idx_source_files_state ON source_files(state, last_line_at);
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
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')), scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')), repo_id INTEGER REFERENCES scope_repos(id) ON DELETE SET NULL, touched_outside INTEGER NOT NULL DEFAULT 0 CHECK (touched_outside IN (0, 1)), stale_at TEXT, folder_id INTEGER REFERENCES scope_folders(id) ON DELETE SET NULL,
    UNIQUE (source_id, external_id)
);
CREATE INDEX idx_items_project ON items(project_id, occurred_at DESC);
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
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')), scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    UNIQUE (item_id, seq)
);
CREATE INDEX idx_segments_queue ON segments(status, next_attempt_at);
CREATE INDEX idx_segments_batch ON segments(batch_id);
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
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')), uid TEXT, origin TEXT, sync_hash TEXT, scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')), profile_id TEXT NOT NULL DEFAULT 'default', profile_version INTEGER NOT NULL DEFAULT 1,
    UNIQUE (item_id, seq)
);
CREATE INDEX idx_cards_project ON cards(project_id, occurred_at DESC);
CREATE INDEX idx_cards_type    ON cards(card_type, occurred_at DESC);
CREATE INDEX idx_cards_ns      ON cards(namespace, occurred_at DESC);
CREATE VIRTUAL TABLE cards_fts USING fts5(
    title, keywords, questions, summary, atoms_text,
    content = 'cards',
    content_rowid = 'id',
    tokenize = "unicode61 remove_diacritics 2",
    prefix = '2 3'
);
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
CREATE TABLE entities (
    id              INTEGER PRIMARY KEY,
    kind            TEXT NOT NULL,              -- tech | person | topic | org | file
    name            TEXT NOT NULL,              -- normalized: "sqlite", "fts5"
    display_name    TEXT NOT NULL, scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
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
    origin          TEXT NOT NULL DEFAULT 'auto', scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),    -- auto (shared entities/LLM) | manual (from the panel)
    PRIMARY KEY (src_card_id, dst_card_id, relation)
) WITHOUT ROWID;
CREATE INDEX idx_card_links_dst ON card_links(dst_card_id);
CREATE TABLE settings (
    key             TEXT PRIMARY KEY,
    value           TEXT NOT NULL
) WITHOUT ROWID;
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
CREATE TABLE source_warnings (
    id        INTEGER PRIMARY KEY,
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    kind      TEXT NOT NULL,   -- format | retention | root_missing | watch_failed
    message   TEXT NOT NULL,   -- safe text: no collected text, may hold a root path
    raised_at TEXT NOT NULL,
    UNIQUE (source_id, kind)
);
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
, profile_id TEXT NOT NULL DEFAULT 'default', profile_version INTEGER NOT NULL DEFAULT 1);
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
CREATE TABLE mcp_failures (
    id        INTEGER PRIMARY KEY,
    tool      TEXT NOT NULL,   -- MCP tool name
    error     TEXT NOT NULL,   -- safe, redacted error text
    failed_at TEXT NOT NULL    -- UTC
);
CREATE INDEX idx_mcp_failures_time ON mcp_failures(failed_at DESC);
CREATE UNIQUE INDEX idx_cards_origin_uid ON cards(origin, uid);
CREATE TABLE sync_instances (
    id           TEXT PRIMARY KEY,   -- instance id
    name         TEXT NOT NULL,      -- last name from the instance folder header
    folder       TEXT NOT NULL,      -- instance folder name in the sync folder
    last_seen_at TEXT                -- last import run that read the header
);
CREATE TABLE sync_files (
    instance_id TEXT NOT NULL,       -- foreign instance
    rel_path    TEXT NOT NULL,       -- slash path inside the instance folder
    size        INTEGER NOT NULL,    -- size at the last read
    mtime       TEXT NOT NULL,       -- change time at the last read
    hash        TEXT NOT NULL,       -- SHA-256 of the file
    uid         TEXT,                -- card uid from the frontmatter; NULL for a tombstone
    PRIMARY KEY (instance_id, rel_path)
);
CREATE TABLE sync_tombstones (
    origin     TEXT NOT NULL,
    uid        TEXT NOT NULL,
    deleted_at TEXT NOT NULL,        -- from the tombstone file
    PRIMARY KEY (origin, uid)
);
CREATE TABLE sync_pending_links (
    src_origin TEXT NOT NULL,
    src_uid    TEXT NOT NULL,
    dst_origin TEXT NOT NULL,
    dst_uid    TEXT NOT NULL,
    relation   TEXT NOT NULL,
    PRIMARY KEY (src_origin, src_uid, dst_origin, dst_uid, relation)
);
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
CREATE TABLE exchange_warnings (
    id        INTEGER PRIMARY KEY,
    folder    TEXT NOT NULL,         -- instance folder name, or '' for the sync folder
    rel_path  TEXT NOT NULL,         -- '' for a folder warning
    kind      TEXT NOT NULL,         -- placeholder | partial | bad_frontmatter | unknown_format | conflict_copy | bad_header | own_instance_folder | folder_unavailable | write_failed
    message   TEXT NOT NULL,         -- safe text: a file name and a reason, no card text
    raised_at TEXT NOT NULL,
    UNIQUE (folder, rel_path)
);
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
CREATE INDEX idx_cards_uid ON cards(uid);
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
CREATE TABLE scope_repos (
    id            INTEGER PRIMARY KEY,
    root_path     TEXT NOT NULL UNIQUE,        -- repository root, after redact
    origin        TEXT,                        -- host/owner/name, lower case; NULL = no origin remote
    scope         TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    reason        TEXT NOT NULL,               -- 'pattern <p>', 'bundle repository', 'no match', ...
    first_seen_at TEXT NOT NULL,               -- UTC RFC 3339
    checked_at    TEXT NOT NULL                -- last recompute that read this repository
);
CREATE TABLE item_repos (
    item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    repo_id INTEGER NOT NULL REFERENCES scope_repos(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, repo_id)
) WITHOUT ROWID;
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
CREATE TABLE scope_folders (
    id            INTEGER PRIMARY KEY,
    source_id     INTEGER NOT NULL UNIQUE REFERENCES sources(id) ON DELETE CASCADE,
    root_path     TEXT NOT NULL,               -- source root, after redact
    scope         TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    reason        TEXT NOT NULL,               -- 'folder <name>', 'no match', 'bundle invalid', ...
    first_seen_at TEXT NOT NULL,               -- UTC RFC 3339
    checked_at    TEXT NOT NULL                -- last recompute that read this folder
);
CREATE INDEX idx_items_stale ON items(stale_at) WHERE stale_at IS NOT NULL;
CREATE INDEX idx_source_files_hash ON source_files(file_hash) WHERE file_hash IS NOT NULL;
CREATE TABLE "scope_changes" (
    id          INTEGER PRIMARY KEY,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('repo', 'folder')),
    source_key  TEXT NOT NULL,                 -- scope_repos.origin, or root_path when origin is NULL; folder root_path
    old_scope   TEXT NOT NULL CHECK (old_scope IN ('personal', 'team')),
    new_scope   TEXT NOT NULL CHECK (new_scope IN ('personal', 'team')),
    reason      TEXT NOT NULL,
    changed_at  TEXT NOT NULL                  -- UTC RFC 3339
);
CREATE INDEX idx_scope_changes_time ON scope_changes(changed_at DESC);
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
CREATE TABLE mod_schemas (
    id           TEXT NOT NULL,                 -- schema id
    layer        TEXT NOT NULL,                 -- 'bundle' or 'pack:<id>'
    file         TEXT NOT NULL,                 -- masked, relative to the bundle root
    version      INTEGER NOT NULL,              -- 0 when the file is not readable
    title        TEXT NOT NULL,                 -- masked; empty when the file is not readable
    content_hash TEXT NOT NULL,                 -- hash of the file content, 64 hex characters
    state        TEXT NOT NULL CHECK (state IN ('active', 'disabled')),
    loaded_at    TEXT NOT NULL,                 -- UTC RFC 3339
    PRIMARY KEY (id, file)
);
CREATE TABLE mod_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    files         INTEGER NOT NULL DEFAULT 0,   -- files found in the last load
    problems_json TEXT NOT NULL DEFAULT '[]',   -- JSON array of {file, line, column, message, warning}, masked
    checked_at    TEXT                          -- UTC RFC 3339; NULL = no load yet
);
CREATE TABLE mod_flows (
    workflow_id TEXT NOT NULL,                  -- the schema id
    version     INTEGER NOT NULL CHECK (version >= 1),
    hash        TEXT NOT NULL,                  -- SHA-256 of the snapshot, hex
    title       TEXT NOT NULL,                  -- masked schema title
    snapshot    TEXT NOT NULL,                  -- canonical JSON of the loaded schema
    created_at  TEXT NOT NULL,                  -- first load of this version
    updated_at  TEXT NOT NULL,                  -- last snapshot change
    PRIMARY KEY (workflow_id, version)
);
CREATE TABLE mod_cases (
    id               INTEGER PRIMARY KEY,
    workflow_id      TEXT NOT NULL,
    workflow_version INTEGER NOT NULL,          -- the pinned version
    title            TEXT NOT NULL CHECK (title <> ''),  -- masked
    scope            TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    item_id          INTEGER REFERENCES items(id) ON DELETE SET NULL,  -- NULL until the first recompute
    state            TEXT NOT NULL DEFAULT '',  -- cache: state JSON; '' = no cache
    status           TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'overdue', 'stalled', 'closed')),
    next_deadline    TEXT,                      -- cache: NULL when there is none
    deviation_count  INTEGER NOT NULL DEFAULT 0,  -- cache: final, unmarked deviations
    schema_hash      TEXT NOT NULL DEFAULT '',  -- cache: the workflow hash used by the fold
    last_event_id    INTEGER NOT NULL DEFAULT 0,  -- cache: highest event id used by the fold
    event_count      INTEGER NOT NULL DEFAULT 0,  -- cache: number of events used by the fold
    opened_at        TEXT NOT NULL,             -- occurred_at of the opening event
    closed_at        TEXT,                      -- NULL for an open case
    updated_at       TEXT NOT NULL,             -- last cache write
    FOREIGN KEY (workflow_id, workflow_version) REFERENCES mod_flows(workflow_id, version)
);
CREATE INDEX idx_mod_cases_workflow ON mod_cases(workflow_id, workflow_version);
CREATE INDEX idx_mod_cases_item ON mod_cases(item_id);
CREATE INDEX idx_mod_cases_deadline ON mod_cases(next_deadline)
    WHERE next_deadline IS NOT NULL;
CREATE TABLE mod_keys (
    case_id     INTEGER NOT NULL REFERENCES mod_cases(id) ON DELETE CASCADE,
    workflow_id TEXT NOT NULL,                  -- copy of the case workflow id
    name        TEXT NOT NULL,                  -- key name from the schema
    value       TEXT NOT NULL CHECK (value <> ''),  -- masked key value
    UNIQUE (workflow_id, name, value)
);
CREATE INDEX idx_mod_keys_case ON mod_keys(case_id);
CREATE TABLE mod_events (
    id              INTEGER PRIMARY KEY,        -- breaks ties of occurred_at
    case_id         INTEGER NOT NULL REFERENCES mod_cases(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL CHECK (kind IN ('node', 'deviation.accepted')),
    node            TEXT NOT NULL DEFAULT '',   -- node id for 'node'; '' for 'deviation.accepted'
    segment_id      INTEGER REFERENCES segments(id) ON DELETE SET NULL,  -- evidence source segment
    card_id         INTEGER REFERENCES cards(id) ON DELETE SET NULL,     -- evidence card hint
    occurred_at     TEXT NOT NULL,              -- time in the source
    method          TEXT NOT NULL CHECK (method IN ('rule', 'manual')),
    confidence      REAL NOT NULL DEFAULT 1 CHECK (confidence BETWEEN 0 AND 1),
    origin          TEXT NOT NULL DEFAULT 'local',  -- 'local', 'rule:<id>'; masked
    comment         TEXT NOT NULL DEFAULT '',   -- masked user text of a manual event
    target_event_id INTEGER,                    -- deviation.accepted: the causing event
    target_type     TEXT NOT NULL DEFAULT '',   -- deviation.accepted: the deviation type
    scope           TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    created_at      TEXT NOT NULL,              -- insert time
    had_evidence    INTEGER NOT NULL DEFAULT 0 CHECK (had_evidence IN (0, 1))  -- 1: had a card hint or a segment at insert
);
CREATE INDEX idx_mod_events_case ON mod_events(case_id, occurred_at, id);
CREATE INDEX idx_mod_events_segment ON mod_events(segment_id);
CREATE INDEX idx_mod_events_card ON mod_events(card_id);
CREATE UNIQUE INDEX uq_mod_events_evidence ON mod_events(case_id, node, segment_id, occurred_at)
    WHERE kind = 'node' AND segment_id IS NOT NULL;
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
CREATE TABLE mod_route_state (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    last_updated_at TEXT NOT NULL DEFAULT '',   -- cursor part 1: cards.updated_at of the last routed card
    last_card_id    INTEGER NOT NULL DEFAULT 0, -- cursor part 2: cards.id of the last routed card
    started_at      TEXT,                       -- NULL until the first start sets the cursor
    failed          INTEGER NOT NULL DEFAULT 0, -- count of cards that failed
    updated_at      TEXT NOT NULL DEFAULT ''
);
CREATE TABLE mod_route_flows (
    workflow_id      TEXT PRIMARY KEY,
    hash             TEXT NOT NULL,             -- schema hash of the finished or running backfill
    upto_updated_at  TEXT NOT NULL,             -- watermark part 1: the live cursor at the backfill start
    upto_card_id     INTEGER NOT NULL,          -- watermark part 2
    next_occurred_at TEXT NOT NULL DEFAULT '',  -- resume point (order: occurred_at, id)
    next_card_id     INTEGER NOT NULL DEFAULT 0,  -- resume point, with next_occurred_at
    done_at          TEXT                       -- NULL while the backfill runs
);
CREATE INDEX idx_cards_updated ON cards(updated_at, id);
CREATE TABLE mod_unassigned (
    id              INTEGER PRIMARY KEY,
    card_id         INTEGER NOT NULL UNIQUE REFERENCES cards(id) ON DELETE CASCADE,
    reason          TEXT NOT NULL CHECK (reason IN ('several_workflows', 'several_cases', 'no_case', 'no_key')),
    workflow_id     TEXT NOT NULL DEFAULT '',   -- empty for several_workflows
    candidates_json TEXT NOT NULL DEFAULT '[]', -- JSON array of workflow ids or case ids
    keys_json       TEXT NOT NULL DEFAULT '[]', -- JSON array of {name, value}; masked; never in API or status
    scope           TEXT NOT NULL DEFAULT 'personal',  -- copy of the card scope
    created_at      TEXT NOT NULL
);
CREATE INDEX idx_mod_unassigned_reason ON mod_unassigned(reason);
CREATE INDEX idx_mod_unassigned_workflow ON mod_unassigned(workflow_id, reason);
CREATE TABLE mod_corrections (
    id           INTEGER PRIMARY KEY,
    card_id      INTEGER REFERENCES cards(id) ON DELETE SET NULL,
    segment_id   INTEGER REFERENCES segments(id) ON DELETE SET NULL,
    workflow_id  TEXT NOT NULL,                 -- workflow of the old event
    old_case_id  INTEGER NOT NULL,              -- no foreign key: the case can be gone
    old_node     TEXT NOT NULL,
    new_case_id  INTEGER,                       -- NULL for "none"
    new_node     TEXT NOT NULL DEFAULT '',      -- empty for "none"
    new_event_id INTEGER,                       -- the manual event; NULL for "none"
    created_at   TEXT NOT NULL
);
CREATE INDEX idx_mod_corrections_card ON mod_corrections(card_id);
CREATE INDEX idx_mod_corrections_segment ON mod_corrections(segment_id);
CREATE INDEX idx_mod_corrections_workflow ON mod_corrections(workflow_id);
CREATE INDEX idx_cards_segment ON cards(segment_id);
INSERT INTO "sources"("id", "kind", "name", "namespace", "config_json", "cursor", "enabled", "sync_interval_s", "last_sync_at", "last_error", "created_at") VALUES (1, 'claude_code', 'case-evidence', 'personal', '{}', NULL, 1, 900, NULL, NULL, '2026-11-11T09:00:00.000Z');
INSERT INTO "sources"("id", "kind", "name", "namespace", "config_json", "cursor", "enabled", "sync_interval_s", "last_sync_at", "last_error", "created_at") VALUES (2, 'case', 'mod_cases', 'personal', '{}', NULL, 1, 900, NULL, NULL, '2026-11-11T09:00:00.000Z');
INSERT INTO "items"("id", "source_id", "external_id", "kind", "project_id", "title", "url", "author", "meta_json", "started_at", "occurred_at", "created_at", "updated_at", "scope", "repo_id", "touched_outside", "stale_at", "folder_id") VALUES (1, 1, 'case-a1', 'session', NULL, 'Session a1', NULL, NULL, '{}', NULL, '2026-11-10T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', 'team', 1, 0, NULL, NULL);
INSERT INTO "items"("id", "source_id", "external_id", "kind", "project_id", "title", "url", "author", "meta_json", "started_at", "occurred_at", "created_at", "updated_at", "scope", "repo_id", "touched_outside", "stale_at", "folder_id") VALUES (2, 1, 'case-a2', 'session', NULL, 'Session a2', NULL, NULL, '{}', NULL, '2026-11-10T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', 'team', 2, 0, NULL, NULL);
INSERT INTO "items"("id", "source_id", "external_id", "kind", "project_id", "title", "url", "author", "meta_json", "started_at", "occurred_at", "created_at", "updated_at", "scope", "repo_id", "touched_outside", "stale_at", "folder_id") VALUES (3, 1, 'case-a3', 'session', NULL, 'Session a3', NULL, NULL, '{}', NULL, '2026-11-10T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', 'team', 3, 0, NULL, NULL);
INSERT INTO "items"("id", "source_id", "external_id", "kind", "project_id", "title", "url", "author", "meta_json", "started_at", "occurred_at", "created_at", "updated_at", "scope", "repo_id", "touched_outside", "stale_at", "folder_id") VALUES (4, 1, 'case-b1', 'session', NULL, 'Session b1', NULL, NULL, '{}', NULL, '2026-11-10T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', 'personal', NULL, 0, NULL, NULL);
INSERT INTO "items"("id", "source_id", "external_id", "kind", "project_id", "title", "url", "author", "meta_json", "started_at", "occurred_at", "created_at", "updated_at", "scope", "repo_id", "touched_outside", "stale_at", "folder_id") VALUES (5, 1, 'case-b2', 'session', NULL, 'Session b2', NULL, NULL, '{}', NULL, '2026-11-10T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', 'personal', NULL, 0, NULL, NULL);
INSERT INTO "items"("id", "source_id", "external_id", "kind", "project_id", "title", "url", "author", "meta_json", "started_at", "occurred_at", "created_at", "updated_at", "scope", "repo_id", "touched_outside", "stale_at", "folder_id") VALUES (6, 2, '1', 'case', NULL, 'Case alpha', NULL, NULL, '{}', NULL, '2026-11-10T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', 'team', NULL, 0, NULL, NULL);
INSERT INTO "items"("id", "source_id", "external_id", "kind", "project_id", "title", "url", "author", "meta_json", "started_at", "occurred_at", "created_at", "updated_at", "scope", "repo_id", "touched_outside", "stale_at", "folder_id") VALUES (7, 2, '2', 'case', NULL, 'Case beta', NULL, NULL, '{}', NULL, '2026-11-10T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', 'personal', NULL, 0, NULL, NULL);
INSERT INTO "items"("id", "source_id", "external_id", "kind", "project_id", "title", "url", "author", "meta_json", "started_at", "occurred_at", "created_at", "updated_at", "scope", "repo_id", "touched_outside", "stale_at", "folder_id") VALUES (8, 1, 'case-queued', 'session', NULL, 'Session queued', NULL, NULL, '{}', NULL, '2026-11-10T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', 'personal', NULL, 0, NULL, NULL);
INSERT INTO "segments"("id", "item_id", "seq", "kind", "from_uuid", "to_uuid", "started_at", "ended_at", "text", "text_chars", "stats_json", "content_hash", "redactions", "batch_id", "status", "skip_reason", "attempts", "next_attempt_at", "last_error", "created_at", "scope") VALUES (1, 1, 1, 'dialog', NULL, NULL, '2026-11-10T09:00:00.000Z', '2026-11-10T09:01:00.000Z', 'Text of a1', 10, '{}', 'f55ff16f66f43360266b95db6f8fec01d76031054306ae4a4b380598f6cfd114', 0, NULL, 'carded', NULL, 0, NULL, NULL, '2026-11-11T09:00:00.000Z', 'team');
INSERT INTO "segments"("id", "item_id", "seq", "kind", "from_uuid", "to_uuid", "started_at", "ended_at", "text", "text_chars", "stats_json", "content_hash", "redactions", "batch_id", "status", "skip_reason", "attempts", "next_attempt_at", "last_error", "created_at", "scope") VALUES (2, 2, 1, 'dialog', NULL, NULL, '2026-11-10T09:00:00.000Z', '2026-11-10T09:01:00.000Z', 'Text of a2', 10, '{}', '2c3a4249d77070058649dbd822dcaf7957586fce428cfb2ca88b94741eda8b07', 0, NULL, 'carded', NULL, 0, NULL, NULL, '2026-11-11T09:00:00.000Z', 'team');
INSERT INTO "segments"("id", "item_id", "seq", "kind", "from_uuid", "to_uuid", "started_at", "ended_at", "text", "text_chars", "stats_json", "content_hash", "redactions", "batch_id", "status", "skip_reason", "attempts", "next_attempt_at", "last_error", "created_at", "scope") VALUES (3, 3, 1, 'dialog', NULL, NULL, '2026-11-10T09:00:00.000Z', '2026-11-10T09:01:00.000Z', 'Text of a3', 10, '{}', 'f46dd28a5499d8efef0b8fb8ee1ec1c5a5e407c9381741d576ba8deb4f59ec3f', 0, NULL, 'carded', NULL, 0, NULL, NULL, '2026-11-11T09:00:00.000Z', 'team');
INSERT INTO "segments"("id", "item_id", "seq", "kind", "from_uuid", "to_uuid", "started_at", "ended_at", "text", "text_chars", "stats_json", "content_hash", "redactions", "batch_id", "status", "skip_reason", "attempts", "next_attempt_at", "last_error", "created_at", "scope") VALUES (4, 4, 1, 'dialog', NULL, NULL, '2026-11-10T09:00:00.000Z', '2026-11-10T09:01:00.000Z', 'Text of b1', 10, '{}', '7dc96f776c8423e57a2785489a3f9c43fb6e756876d6ad9a9cac4aa4e72ec193', 0, NULL, 'carded', NULL, 0, NULL, NULL, '2026-11-11T09:00:00.000Z', 'personal');
INSERT INTO "segments"("id", "item_id", "seq", "kind", "from_uuid", "to_uuid", "started_at", "ended_at", "text", "text_chars", "stats_json", "content_hash", "redactions", "batch_id", "status", "skip_reason", "attempts", "next_attempt_at", "last_error", "created_at", "scope") VALUES (5, 5, 1, 'dialog', NULL, NULL, '2026-11-10T09:00:00.000Z', '2026-11-10T09:01:00.000Z', 'Text of b2', 10, '{}', '4814d92093ac8a0f4a2163ab87dee509ba306a58f5888be0edcb2fcd0712028b', 0, NULL, 'carded', NULL, 0, NULL, NULL, '2026-11-11T09:00:00.000Z', 'personal');
INSERT INTO "segments"("id", "item_id", "seq", "kind", "from_uuid", "to_uuid", "started_at", "ended_at", "text", "text_chars", "stats_json", "content_hash", "redactions", "batch_id", "status", "skip_reason", "attempts", "next_attempt_at", "last_error", "created_at", "scope") VALUES (6, 8, 1, 'dialog', NULL, NULL, '2026-11-10T09:00:00.000Z', '2026-11-10T09:01:00.000Z', 'Text of queued', 14, '{}', 'd36be6494248ee06ac18f38ea1119dfe4699fdcfcbbcc30a2e4f1ccbce68dfac', 0, NULL, 'carded', NULL, 0, NULL, NULL, '2026-11-11T09:00:00.000Z', 'personal');
INSERT INTO "cards"("id", "item_id", "segment_id", "batch_id", "seq", "project_id", "namespace", "card_type", "title", "summary", "keywords", "questions", "atoms_json", "atoms_text", "importance", "pinned", "occurred_at", "model", "prompt_version", "tokens_in", "tokens_out", "cost_usd", "created_at", "updated_at", "uid", "origin", "sync_hash", "scope", "profile_id", "profile_version") VALUES (1, 1, 1, NULL, 1, NULL, 'personal', 'note', 'Card of segment', 'Summary in two sentences.', '', '', '[]', '', 2, 0, '2026-11-10T09:00:00.000Z', NULL, 1, 0, 0, 0.0, '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '01JTEST0000000000000000001', '01J00000000000000000000TST', NULL, 'team', 'default', 1);
INSERT INTO "cards"("id", "item_id", "segment_id", "batch_id", "seq", "project_id", "namespace", "card_type", "title", "summary", "keywords", "questions", "atoms_json", "atoms_text", "importance", "pinned", "occurred_at", "model", "prompt_version", "tokens_in", "tokens_out", "cost_usd", "created_at", "updated_at", "uid", "origin", "sync_hash", "scope", "profile_id", "profile_version") VALUES (2, 2, 2, NULL, 1, NULL, 'personal', 'note', 'Card of segment', 'Summary in two sentences.', '', '', '[]', '', 2, 0, '2026-11-10T09:00:00.000Z', NULL, 1, 0, 0, 0.0, '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '01JTEST0000000000000000002', '01J00000000000000000000TST', NULL, 'team', 'default', 1);
INSERT INTO "cards"("id", "item_id", "segment_id", "batch_id", "seq", "project_id", "namespace", "card_type", "title", "summary", "keywords", "questions", "atoms_json", "atoms_text", "importance", "pinned", "occurred_at", "model", "prompt_version", "tokens_in", "tokens_out", "cost_usd", "created_at", "updated_at", "uid", "origin", "sync_hash", "scope", "profile_id", "profile_version") VALUES (3, 3, 3, NULL, 1, NULL, 'personal', 'note', 'Card of segment', 'Summary in two sentences.', '', '', '[]', '', 2, 0, '2026-11-10T09:00:00.000Z', NULL, 1, 0, 0, 0.0, '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '01JTEST0000000000000000003', '01J00000000000000000000TST', NULL, 'team', 'default', 1);
INSERT INTO "cards"("id", "item_id", "segment_id", "batch_id", "seq", "project_id", "namespace", "card_type", "title", "summary", "keywords", "questions", "atoms_json", "atoms_text", "importance", "pinned", "occurred_at", "model", "prompt_version", "tokens_in", "tokens_out", "cost_usd", "created_at", "updated_at", "uid", "origin", "sync_hash", "scope", "profile_id", "profile_version") VALUES (4, 4, 4, NULL, 1, NULL, 'personal', 'note', 'Card of segment', 'Summary in two sentences.', '', '', '[]', '', 2, 0, '2026-11-10T09:00:00.000Z', NULL, 1, 0, 0, 0.0, '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '01JTEST0000000000000000004', '01J00000000000000000000TST', NULL, 'personal', 'default', 1);
INSERT INTO "cards"("id", "item_id", "segment_id", "batch_id", "seq", "project_id", "namespace", "card_type", "title", "summary", "keywords", "questions", "atoms_json", "atoms_text", "importance", "pinned", "occurred_at", "model", "prompt_version", "tokens_in", "tokens_out", "cost_usd", "created_at", "updated_at", "uid", "origin", "sync_hash", "scope", "profile_id", "profile_version") VALUES (5, 5, 5, NULL, 1, NULL, 'personal', 'note', 'Card of segment', 'Summary in two sentences.', '', '', '[]', '', 2, 0, '2026-11-10T09:00:00.000Z', NULL, 1, 0, 0, 0.0, '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '01JTEST0000000000000000005', '01J00000000000000000000TST', NULL, 'personal', 'default', 1);
INSERT INTO "cards"("id", "item_id", "segment_id", "batch_id", "seq", "project_id", "namespace", "card_type", "title", "summary", "keywords", "questions", "atoms_json", "atoms_text", "importance", "pinned", "occurred_at", "model", "prompt_version", "tokens_in", "tokens_out", "cost_usd", "created_at", "updated_at", "uid", "origin", "sync_hash", "scope", "profile_id", "profile_version") VALUES (6, 6, NULL, NULL, 0, NULL, 'personal', 'case', 'Case alpha', 'Feature flow: open. Steps 1/3. Next: Plan. Deviations: 0.', 'feature-flow, alpha', '', '[]', '', 2, 0, '2026-11-10T09:00:00.000Z', NULL, 1, 0, 0, 0.0, '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '01JTEST0000000000000000006', '01J00000000000000000000TST', NULL, 'team', 'default', 1);
INSERT INTO "cards"("id", "item_id", "segment_id", "batch_id", "seq", "project_id", "namespace", "card_type", "title", "summary", "keywords", "questions", "atoms_json", "atoms_text", "importance", "pinned", "occurred_at", "model", "prompt_version", "tokens_in", "tokens_out", "cost_usd", "created_at", "updated_at", "uid", "origin", "sync_hash", "scope", "profile_id", "profile_version") VALUES (7, 7, NULL, NULL, 0, NULL, 'personal', 'case', 'Case beta', 'Feature flow: open. Steps 1/3. Next: Plan. Deviations: 0.', 'feature-flow, beta', '', '[]', '', 2, 0, '2026-11-10T09:00:00.000Z', NULL, 1, 0, 0, 0.0, '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '01JTEST0000000000000000007', '01J00000000000000000000TST', NULL, 'personal', 'default', 1);
INSERT INTO "cards"("id", "item_id", "segment_id", "batch_id", "seq", "project_id", "namespace", "card_type", "title", "summary", "keywords", "questions", "atoms_json", "atoms_text", "importance", "pinned", "occurred_at", "model", "prompt_version", "tokens_in", "tokens_out", "cost_usd", "created_at", "updated_at", "uid", "origin", "sync_hash", "scope", "profile_id", "profile_version") VALUES (8, 8, 6, NULL, 1, NULL, 'personal', 'note', 'Card of segment', 'Summary in two sentences.', '', '', '[]', '', 2, 0, '2026-11-10T09:00:00.000Z', NULL, 1, 0, 0, 0.0, '2026-11-11T09:00:00.000Z', '2026-11-11T09:00:00.000Z', '01JTEST0000000000000000008', '01J00000000000000000000TST', NULL, 'personal', 'default', 1);
INSERT INTO "settings"("key", "value") VALUES ('budget.daily_cards', '300');
INSERT INTO "settings"("key", "value") VALUES ('budget.daily_usd', '1.00');
INSERT INTO "settings"("key", "value") VALUES ('cc.idle_minutes', '30');
INSERT INTO "settings"("key", "value") VALUES ('cc.min_chars', '500');
INSERT INTO "settings"("key", "value") VALUES ('cc.min_user_turns', '2');
INSERT INTO "settings"("key", "value") VALUES ('cc.run_min_minutes', '30');
INSERT INTO "settings"("key", "value") VALUES ('cc.run_min_tool_calls', '40');
INSERT INTO "settings"("key", "value") VALUES ('contradict.daily_usd', '0.20');
INSERT INTO "settings"("key", "value") VALUES ('contradict.max_pairs', '3');
INSERT INTO "settings"("key", "value") VALUES ('feedback.reason_max', '500');
INSERT INTO "settings"("key", "value") VALUES ('llm.max_card_chars', '12000');
INSERT INTO "settings"("key", "value") VALUES ('llm.model', 'haiku');
INSERT INTO "settings"("key", "value") VALUES ('llm.price_in_usd_per_mtok', '0.10');
INSERT INTO "settings"("key", "value") VALUES ('llm.price_out_usd_per_mtok', '0.50');
INSERT INTO "settings"("key", "value") VALUES ('llm.provider', 'claude-cli');
INSERT INTO "settings"("key", "value") VALUES ('llm.timeout_s', '300');
INSERT INTO "settings"("key", "value") VALUES ('markdown.max_file_bytes', '1048576');
INSERT INTO "settings"("key", "value") VALUES ('markdown.max_segment_chars', '8000');
INSERT INTO "settings"("key", "value") VALUES ('quality.dup_threshold_pct', '80');
INSERT INTO "settings"("key", "value") VALUES ('quality.thin_chars', '40');
INSERT INTO "settings"("key", "value") VALUES ('quality.unused_days', '30');
INSERT INTO "settings"("key", "value") VALUES ('quality.worst_limit', '20');
INSERT INTO "settings"("key", "value") VALUES ('search.candidates', '50');
INSERT INTO "settings"("key", "value") VALUES ('search.feedback_useful_pct', '120');
INSERT INTO "settings"("key", "value") VALUES ('search.feedback_wrong_pct', '30');
INSERT INTO "settings"("key", "value") VALUES ('search.half_life_days', '120');
INSERT INTO "settings"("key", "value") VALUES ('search.stale_pct', '30');
INSERT INTO "settings"("key", "value") VALUES ('search.top_k', '8');
INSERT INTO "quality_state"("id", "built_at", "cards_checked", "duration_ms", "status", "error_class") VALUES (1, NULL, 0, 0, 'never', '');
INSERT INTO "scope_repos"("id", "root_path", "origin", "scope", "reason", "first_seen_at", "checked_at") VALUES (1, '/work/ev1', 'github.com/acme/ev1', 'team', 'test', '2026-11-11T09:00:00Z', '2026-11-11T09:00:00Z');
INSERT INTO "scope_repos"("id", "root_path", "origin", "scope", "reason", "first_seen_at", "checked_at") VALUES (2, '/work/ev2', 'github.com/acme/ev2', 'team', 'test', '2026-11-11T09:00:00Z', '2026-11-11T09:00:00Z');
INSERT INTO "scope_repos"("id", "root_path", "origin", "scope", "reason", "first_seen_at", "checked_at") VALUES (3, '/work/ev3', 'github.com/acme/ev3', 'team', 'test', '2026-11-11T09:00:00Z', '2026-11-11T09:00:00Z');
INSERT INTO "scope_state"("id", "bundle_state", "bundle_path", "bundle_id", "message", "problems_json", "last_ok_read_at", "checked_at") VALUES (1, 'none', NULL, NULL, NULL, '[]', NULL, '2026-11-11T09:00:00Z');
INSERT INTO "scope_changes"("id", "source_kind", "source_key", "old_scope", "new_scope", "reason", "changed_at") VALUES (1, 'repo', 'github.com/acme/ev1', 'personal', 'team', 'test', '2026-11-11T09:00:00Z');
INSERT INTO "scope_changes"("id", "source_kind", "source_key", "old_scope", "new_scope", "reason", "changed_at") VALUES (2, 'repo', 'github.com/acme/ev2', 'personal', 'team', 'test', '2026-11-11T09:00:00Z');
INSERT INTO "scope_changes"("id", "source_kind", "source_key", "old_scope", "new_scope", "reason", "changed_at") VALUES (3, 'repo', 'github.com/acme/ev3', 'personal', 'team', 'test', '2026-11-11T09:00:00Z');
INSERT INTO "profile_state"("id", "bundle_state", "problems_json", "checked_at", "requeued_total", "packs_json", "custom_types") VALUES (1, 'none', '[]', NULL, 0, '[]', 0);
INSERT INTO "mod_schemas"("id", "layer", "file", "version", "title", "content_hash", "state", "loaded_at") VALUES ('feature-flow', 'bundle', 'feature-flow.yaml', 1, 'Feature flow', 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa', 'active', '2026-11-11T09:00:00Z');
INSERT INTO "mod_state"("id", "files", "problems_json", "checked_at") VALUES (1, 1, '[]', '2026-11-11T09:00:00Z');
INSERT INTO "mod_flows"("workflow_id", "version", "hash", "title", "snapshot", "created_at", "updated_at") VALUES ('feature-flow', 1, 'hash-feature-flow', 'Flow feature-flow', '{"id":"feature-flow"}', '2026-11-10T09:00:00.000Z', '2026-11-10T09:00:00.000Z');
INSERT INTO "mod_cases"("id", "workflow_id", "workflow_version", "title", "scope", "item_id", "state", "status", "next_deadline", "deviation_count", "schema_hash", "last_event_id", "event_count", "opened_at", "closed_at", "updated_at") VALUES (1, 'feature-flow', 1, 'Team feature', 'team', 6, '{"v":1}', 'open', NULL, 0, 'hash-feature-flow', 1, 1, '2026-11-10T09:00:00.000Z', NULL, '2026-11-10T09:00:00.000Z');
INSERT INTO "mod_cases"("id", "workflow_id", "workflow_version", "title", "scope", "item_id", "state", "status", "next_deadline", "deviation_count", "schema_hash", "last_event_id", "event_count", "opened_at", "closed_at", "updated_at") VALUES (2, 'feature-flow', 1, 'Personal feature', 'personal', 7, '{"v":1}', 'open', NULL, 0, 'hash-feature-flow', 2, 1, '2026-11-10T09:00:00.000Z', NULL, '2026-11-10T09:00:00.000Z');
INSERT INTO "mod_keys"("case_id", "workflow_id", "name", "value") VALUES (1, 'feature-flow', 'feature', 'alpha');
INSERT INTO "mod_keys"("case_id", "workflow_id", "name", "value") VALUES (1, 'feature-flow', 'ticket', 'T-100');
INSERT INTO "mod_keys"("case_id", "workflow_id", "name", "value") VALUES (2, 'feature-flow', 'feature', 'beta');
INSERT INTO "mod_events"("id", "case_id", "kind", "node", "segment_id", "card_id", "occurred_at", "method", "confidence", "origin", "comment", "target_event_id", "target_type", "scope", "created_at", "had_evidence") VALUES (1, 1, 'node', 'spec', 1, 1, '2026-11-10T09:00:00.000Z', 'rule', 0.9, 'rule:test', '', NULL, '', 'team', '2026-11-10T09:00:00.000Z', 1);
INSERT INTO "mod_events"("id", "case_id", "kind", "node", "segment_id", "card_id", "occurred_at", "method", "confidence", "origin", "comment", "target_event_id", "target_type", "scope", "created_at", "had_evidence") VALUES (2, 2, 'node', 'spec', 4, 4, '2026-11-10T09:00:00.000Z', 'rule', 0.9, 'rule:test', '', NULL, '', 'personal', '2026-11-10T09:00:00.000Z', 1);
INSERT INTO "mod_events"("id", "case_id", "kind", "node", "segment_id", "card_id", "occurred_at", "method", "confidence", "origin", "comment", "target_event_id", "target_type", "scope", "created_at", "had_evidence") VALUES (3, 1, 'node', 'plan', 2, 2, '2026-11-10T10:00:00.000Z', 'rule', 0.9, 'rule:test', '', NULL, '', 'team', '2026-11-10T10:00:00.000Z', 1);
INSERT INTO "mod_events"("id", "case_id", "kind", "node", "segment_id", "card_id", "occurred_at", "method", "confidence", "origin", "comment", "target_event_id", "target_type", "scope", "created_at", "had_evidence") VALUES (4, 1, 'node', 'implement', 3, 3, '2026-11-10T11:00:00.000Z', 'rule', 0.9, 'rule:test', '', NULL, '', 'team', '2026-11-10T11:00:00.000Z', 1);
INSERT INTO "mod_events"("id", "case_id", "kind", "node", "segment_id", "card_id", "occurred_at", "method", "confidence", "origin", "comment", "target_event_id", "target_type", "scope", "created_at", "had_evidence") VALUES (5, 2, 'node', 'plan', 5, 5, '2026-11-10T10:00:00.000Z', 'rule', 0.9, 'rule:test', '', NULL, '', 'personal', '2026-11-10T10:00:00.000Z', 1);
INSERT INTO "mod_route_state"("id", "last_updated_at", "last_card_id", "started_at", "failed", "updated_at") VALUES (1, '2026-11-10T09:00:00.000Z', 5, '2026-11-11T09:00:00.000Z', 0, '2026-11-11T09:00:00.000Z');
INSERT INTO "mod_route_flows"("workflow_id", "hash", "upto_updated_at", "upto_card_id", "next_occurred_at", "next_card_id", "done_at") VALUES ('feature-flow', 'hash-feature-flow', '2026-11-10T09:00:00.000Z', 5, '', 0, '2026-11-11T09:00:00.000Z');
INSERT INTO "mod_unassigned"("id", "card_id", "reason", "workflow_id", "candidates_json", "keys_json", "scope", "created_at") VALUES (1, 8, 'no_case', 'feature-flow', '[]', '[{"name":"feature","value":"gamma"}]', 'personal', '2026-11-10T09:00:00.000Z');
INSERT INTO "mod_corrections"("id", "card_id", "segment_id", "workflow_id", "old_case_id", "old_node", "new_case_id", "new_node", "new_event_id", "created_at") VALUES (1, 5, 5, 'feature-flow', 2, 'plan', NULL, '', NULL, '2026-11-10T09:00:00.000Z');
PRAGMA user_version = 15;
