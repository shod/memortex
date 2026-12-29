# memortex architecture

Entry point for agents: what the system is, what parts it has and where the details are.
Requirements and features are in [`../prd.md`](../prd.md). The reason for it all is in [`../intent.md`](../intent.md).

## Idea

A local "second brain" for AI agents. A background daemon collects the work history by itself
(Claude Code and Codex sessions, Markdown folders, later git, mail, Notion), turns it into short search cards with a cheap LLM,
and gives them to any agent through MCP. Search is full-text BM25 in SQLite FTS5
with a freshness correction, **without embeddings and without an LLM at search time**.

The source of the idea is the video by Vladilen Minin "A second brain for AI for 138 RUB" (2026-11-03):
connectors → secret masking → SQLite FTS5 → cards from a cheap model → MCP;
sync every 15 minutes; weight half-life of 120 days; top 8 cards in about 0.1 s.

## Components

```text
 Sources                        memortex (Go, one process, the only database writer)
 ───────                        ─────────────────────────────────────────────────────────
 Claude Code (*.jsonl) ──┐      collector → redact → segments (queue) → carder (LLM) → cards
 Codex (rollout *.jsonl) ┤
 git / Spec Kit (v2)   ──┼────▶        │                                               │
 Gmail, Notion (v2)    ──┘             └──────────── SQLite (WAL, FTS5) ◀──────────────┘
                                                        │
                         ┌──────────────────────────────┼─────────────────────────┐
                         ▼                              ▼                         ▼
                   MCP (STDIO/HTTP)             REST + SSE 127.0.0.1         .md export
                   Claude Code, Desktop,        TUI, tray, panel             Obsidian vault
                   Codex, Cursor                (all in Go)
```

| Component | Package | What it does |
|---|---|---|
| Storage | `internal/store` | schema ([`schema.sql`](schema.sql)), migrations, repositories; WAL |
| Search | `internal/search` | BM25 with column weights × importance × half-life ([`search.sql`](search.sql)) |
| Scope | `internal/gitrepo`, `internal/bundle`, `internal/app/scope.go`, `internal/app/repoprobe.go`, `internal/store/scope.go` | `personal` or `team` scope of every item; `gitrepo` finds the repository root and `origin` without the `git` binary; `bundle` reads `bundle.yaml` and `sources.yaml` and matches origins; `scopeRunner` recomputes scope ([section below](#scope-isolation), [spec](../../specs/030-scope-isolation/spec.md)) |
| Masking | `pkg/redact` | secrets → `[REDACTED:type]` before the write to the database |
| Collectors | `internal/collector/*` | incremental read of the sources → `items` + `segments` ([Claude Code spec](spec-collector-claude-code.md), [Codex dialect](#codex-collector-and-the-dialect-seam)) |
| Queue | `internal/queue` | batches of segments, daily budget, backoff |
| Carder (card builder) | `internal/carder` | one worker: takes a batch from the queue, calls the LLM through a provider (`internal/carder/claudecli`, `internal/carder/anthropicapi` or `internal/carder/codexcli`), validates and masks the answer, writes the cards ([`card-prompt.md`](card-prompt.md), [`card.schema.json`](card.schema.json)) |
| MCP server | `internal/mcpserver` | fourteen tools: `search`, `get_card`, `recent`, `about_me`, `get_project_summary`, `search_context`, `find_similar_features`, `get_decisions`, `record_outcome`, `record_note`, `rate_card`, `list_due`, `explain_scope`, `list_sources` (a module can add tools, [section](#extension-api-and-modules)); only `record_outcome`, `record_note` and `rate_card` write, and they write through the local API ([section](#agent-work-outcomes-and-mcp-failures), [feedback section](#card-quality-and-feedback)) |
| Card quality | `internal/quality`, `internal/app/quality.go` | thin cards, near-duplicate groups, validation and masking of card feedback; the `qualityRunner` of the daemon rebuilds the marks; no I/O of its own ([section below](#card-quality-and-feedback), [spec](../../specs/028-card-quality-feedback/spec.md)) |
| Work outcomes | `internal/outcome` | validation, masking, hash and build of the feature outcome cards; `Recorder` writes them through `internal/store` |
| Local API | `internal/api`, `pkg/apiproto` | REST + SSE for the tray, TUI and panel, token, 127.0.0.1 only ([section below](#local-api)) |
| Configuration | `internal/config` | `config.toml`, default paths, overrides flag > env > file ([contract](../../specs/002-daemon-runtime/contracts/config.md)); at start `run` calls `config.EnsureFile`, which creates a commented `config.toml` from the template when no file exists and never changes an existing file ([template contract](../../specs/024-config-first-run/contracts/config-template.md)) |
| Logs | `internal/logging` | `slog` JSON to a file and text to the console, protection against secret leaks, rotation by size |
| Platform | `internal/platform` | OS-specific code: single-instance lock, autostart (HKCU `Run`), console detection |
| Scheduler | `internal/app/scheduler` | source sync: intervals, skip of a busy source, one run after sleep, `Trigger` ([contract](../../specs/002-daemon-runtime/contracts/scheduler.md)) |
| Assembly | `internal/app`, `cmd/memortex` | CLI commands (`run`, `status`, `search`, `mcp`, `export`, `due`, `bundle`, `version`, `install-autostart`, `uninstall-autostart`), daemon lifecycle ([CLI contract](../../specs/002-daemon-runtime/contracts/cli.md)) |
| Extension API | `ext`, `ext/extmain`, `ext/exttest`, `internal/exthost` | public API of the modules and its host side; the core never imports a module ([section](#extension-api-and-modules)) |
| Tray | `cmd/memortex-tray`, `internal/tray` (`fyne.io/systray`, no cgo) | state icon, tooltip with counters, menu; talks to the daemon only through `pkg/apiclient` (local API and SSE), no database ([contracts](../../specs/008-tray-app/contracts/)) |
| TUI | `cmd/memortex-tui`, `internal/tui` (Bubble Tea) | search, cards, the `recent` feed, status; data only through `pkg/apiclient` (local API): no database, no `redact`, no file writes ([decision](tui-decision.md)). Look: color roles, frame, glyphs and screen mockups in [`tui-visual.md`](tui-visual.md) |
| Panel | `cmd/memortex-panel`, `internal/panel` (Go `html/template` + htmx 2.0.11, browser), embedded files in `internal/panel/web` | summary, search, cards, feed, sources, queue and cost, settings; default port 47822, strict CSP, live updates through SSE `/live`; talks to the daemon only through `pkg/apiclient`: no database, no `redact` ([decision](panel-decision.md), [spec](../../specs/009-panel/spec.md)) |
| Obsidian export | `internal/export/obsidian`, `internal/app/export.go`, `internal/app/export_cli.go` | `.md` notes in the Obsidian folder: a snapshot of cards, entities and projects from `store.ReadOnly`, masking through `pkg/redact`, a manifest of written files, only changed notes are written; does not write to the database; started by the daemon (`[export] obsidian_dir`) or by the `export` command ([spec](../../specs/010-obsidian-export/spec.md), [command contract](../../specs/010-obsidian-export/contracts/export-cli.md)) |
| Card exchange | `internal/brainsync`, `internal/app/exchange.go`, `internal/app/exchange_cli.go` | exchange of cards between instances through a shared sync folder (`[sync] dir`): export of own cards as `.md` notes with `uid` and `origin`, scan of foreign instance folders, import through `internal/store`, tombstones for deleted cards; the daemon runs it in `exchangeRunner`, the command `exchange` and `POST /exchange` run it by hand ([section below](#card-exchange-between-instances), [spec](../../specs/020-brain-sync/spec.md)) |

The dependency rules between packages are fixed in [`.go-arch-lint.yml`](../../.go-arch-lint.yml)
and are checked in `mise run check`.

### Claude Code collector

The package `internal/collector/claudecode` reads the session files `*.jsonl` and puts `items` and `segments` into
`internal/store`. Details: [spec](spec-collector-claude-code.md) and `specs/004-claude-code-collector/`.

- **Watcher.** It watches the roots with `fsnotify`. When a path is quiet for 5 seconds, it asks for a
  sync. While open segments exist, it asks for a sync once more every minute, to close the segments after
  silence (`cc.idle_minutes`). A root that cannot be watched gives the warning `watch_failed`.
  The scheduler timer stays as the fallback path.
- **Open segment.** The last segment of a session grows, so it is stored with the status `open`.
  The field `source_files.open_offset` is the start of this segment in the file. Each pass reads the file from
  `open_offset`, rebuilds the segment and replaces it. A closed segment gets `pending` or `skipped`.
- **Masking.** Each part of the collected text goes through `pkg/redact` before the write to the database,
  including before the join and the cut of the digest. The decision to exclude by `cwd` is made on the raw `cwd`.
- **Warnings.** The table `source_warnings` (one row per kind: `format`, `retention`,
  `root_missing`, `watch_failed`). The collector raises and clears them, writes to the log once, and `status` shows them.
- **Migration 0002.** Adds `source_files.open_offset`, the segment status `open`, the `sync_runs`
  counters (`segments_new`, `segments_skipped`, `lines_total`, `parse_errors`) and the table
  `source_warnings`. This migration set the schema version to 2 (`PRAGMA user_version = 2`). The current
  schema version is 18. Migration 0016 adds the module tables `module_migrations` and `module_items`, the view
  `ext_cards` and two indexes. Migration 0017 changes data only: it keeps at most 30 auto related links per
  card (issue #108), and it always keeps the links between the cards of one outcome item. Migration 0018
  adds two indexes for `GET /status` (issue #115). The numbers 0011, 0012, 0014 and 0015 are reserved and have no file. [`schema.sql`](schema.sql) matches the result of all migrations.

#### Projects from `cwd`

The project is defined by the working folder of the session (`cwd`), not by the path. The function `ProjectFromCwd` in
`internal/store` takes the last part of the path: this is the project name, and its lower-case form is the slug. The same slug
means the same project, and a nested folder is a separate project. An empty path, a drive, a UNC root and the home folder
give no project. `cwd` goes through `pkg/redact` before the slug is calculated. The command `backfill-projects`
uses the same function for old data. Details: `specs/015-auto-projects/` (research R1, R2).

### Codex collector and the dialect seam

The collector engine of `internal/collector/claudecode` is shared by two agents. The interface `Dialect`
(`dialect.go`) holds what differs per agent: `Name`, `NewParser`, `MaxDepth`, `IsSessionFile`, `ExternalID`
and `Retention`. Everything else is common: the watcher, open segments, masking, warnings, the `cwd`
exclusion and the digest. Details: `specs/013-more-agent-collectors/` (plan, research, contracts).

- **Claude Code dialect.** `<root>/<project folder>/<file>.jsonl`, one event per line.
- **Codex dialect** (`internal/collector/codex`). There are four default roots: `$CODEX_HOME/sessions`
  (day folders `YYYY/MM/DD`), `$CODEX_HOME/archived_sessions` (flat), `<home>/.codex/sessions` and
  `<home>/.codex/archived_sessions` (on Windows: `%CODEX_HOME%` and `%USERPROFILE%`). A root whose
  variable is not set is dropped. When `CODEX_HOME` equals `<home>/.codex`, the same folder is listed twice,
  and the collector keeps the first one (paths compared after `filepath.Clean`, without letter case on
  Windows). Each session file is found once, and the watcher watches each folder once. The parser reads `item_completed` items and the older
  `event_msg` types. A `plan_update` becomes `TodoWrite`, and an unknown item becomes a generic marker.
  `Options.QuietMissingRoots` is set only when the source uses the default roots, so a missing default
  root raises no `root_missing` warning. Roots that the user configured still raise it.
  `Event.ItemStream` and `Block.Label` carry the Codex-specific data.
- **Wiring.** `ensureCodexSource` creates the default `codex` source row. `codexSet` in `internal/app/collectors.go`
  builds one collector per source on the shared `claudeCodeSet` options (the team-only gate, the repository
  probe and the wake of the scope runner). The daemon watches the roots of `claude_code` and `codex`.
- **Switches.** `[collectors]` in `config.toml` turns an agent collector off: no source read, watcher or new card
  from its queue; stored data stays ([spec](../../specs/042-agent-collector-switch/spec.md)).

Known limits:

- Codex cloud tasks are not collected, because they leave no local files.
- Codex items get no team scope yet: `itemScopeExpr` in `internal/store/scope.go` has no `codex` branch.
  This is an open decision.
- Search results carry a source name only for Markdown cards.

### Carder

The package `internal/carder` makes cards from batches of segments. Details: `specs/005-card-generation/`
(research R1…R15, [data model](../../specs/005-card-generation/data-model.md), contracts).

- **Worker.** `Carder.Run` is a `Runner` of the daemon. It takes one batch at a time (FR-005). After a batch it takes
  the next one at once. If the queue is empty, the budget is used up or a limit pause is active, the worker waits for a timer:
  60 seconds for an empty queue. The clock comes through `carder.Clock`, so tests do not sleep. The assembly (`internal/app/carder.go`)
  starts the scheduler and the carder together; a carder error goes to the log and does not stop the daemon.
- **Batch steps.** (1) Repeat: if all text of the batch was already processed with the same `prompt_version`, the statuses
  are copied without an LLM call (R10). (2) The input is built from the header and the segments, and the text goes through `pkg/redact`.
  A segment that is too large goes in parts. (3) The provider call. (4) Validation of the answer; on error one
  retry with the error text (FR-008). (5) The answer and the error text are masked. (6) One transaction writes
  the cards, entities, auto links and `llm_calls` rows.
- **Providers.** The interface `carder.Provider`: `Name`, `Ready`, `Call`. The name is read from the setting
  `llm.provider` again for each batch, so a provider change needs no restart (FR-020). A settings write of an
  `llm.*` or `budget.*` key wakes the worker, so the change applies from the next card call.
  The provider factories are registered by `internal/app`: the package `carder` cannot import the providers.
  - `claude-cli` (`internal/carder/claudecli`): the `claude` command from `PATH`, a call on the subscription. The flags are in
    [`card-prompt.md`](card-prompt.md) §3. No API key is needed.
  - `anthropic-api` (`internal/carder/anthropicapi`): the official Go SDK
    `github.com/anthropics/anthropic-sdk-go/v2`. The key comes only from the variable `ANTHROPIC_API_KEY`
    (it goes to the header `X-Api-Key`). The alias `haiku` becomes `claude-haiku-5-5`, other values
    go to the API as they are. The cost is calculated from the tokens and the prices `llm.price_*_usd_per_mtok`.
  - `codex-cli` (`internal/carder/codexcli`): the `codex` command from `PATH`, a call with the user's Codex login.
    The call contract is in [`card-prompt.md`](card-prompt.md) §3. The cost is an estimate from the tokens and the
    same prices. A model that is not a Codex model is recorded as `codex-default`.
  - A subscription or API limit (429, 529) gives `LimitError`. The batch returns without an attempt, the carder
    sets a pause until the reset time (1 hour by default). The SDK does not retry a 429 answer by itself.
    The pause belongs to the provider that reported the limit: after a change of `llm.provider` it does not hold.
- **State.** One row of the table `carder_state`: `idle`, `working`, `paused_budget`, `paused_limit`,
  `paused_user`, `not_ready`, `stopped`. The state `not_ready` means the provider is not ready (no `claude` or `codex`
  command, no key or no Codex login):
  batches are not taken, the reason is safe, one `error` entry goes to the log per pair "provider + reason",
  and the check repeats on each pass. A provider can also report "not ready" during a call (for example, no Codex
  login). Then the batch goes back to the queue without an attempt. The state `stopped` means the carder run ended with an error: the
  daemon keeps running, the reason is redacted and cut to 200 characters, and a daemon restart starts the
  carder again. `memortex status` reads this row ([contract](../../specs/005-card-generation/contracts/status-output.md)).
- **Budget.** The table `llm_calls` keeps one row for each call (cards, skip, invalid answer,
  error, limit) with tokens, cost and `budget_day` (local date). Before a batch the carder
  compares the sum for the day with `budget.daily_cards` and `budget.daily_usd`. A started call always
  finishes. The event `budget.exhausted` goes once a day.
- **Entities and links.** In the same transaction as the cards, `entities` and `card_entities` are written, then
  the auto links `card_links` (`relation='related'`, `origin='auto'`): ≥2 shared entities, or the same project within ±7 days and ≥1
  shared entity. Links are written in both directions.
- **Migration 0003.** Adds `llm_calls`, `carder_state` and the settings `llm.timeout_s`,
  `llm.price_in_usd_per_mtok`, `llm.price_out_usd_per_mtok`. Schema version 3.

### Local API

The package `internal/api` is an HTTP server on `127.0.0.1`; the response types are in `pkg/apiproto`.
Details: `specs/007-local-api/` (contracts [`http-api.md`](../../specs/007-local-api/contracts/http-api.md),
[`access.md`](../../specs/007-local-api/contracts/access.md), [`events.md`](../../specs/007-local-api/contracts/events.md),
[`status-delta.md`](../../specs/007-local-api/contracts/status-delta.md)). The assembly is `internal/app/api.go`.

- **Endpoints.** Read: `GET /status`, `/search`, `/cards`, `/cards/{id}`, `/graph`, `/sources`, `/projects`,
  `/queue`, `/costs`, `/settings`. Control: `PATCH /settings`, `POST /sync`, `POST /sync/pause`,
  `POST /sync/resume`, `POST /exchange` (one card exchange now; `409 exchange_off` when `sync.dir` is not set,
  `409` when a run is busy), `POST /shutdown` (reply `202`, then a clean stop of the daemon). Event stream:
  `GET /events` (SSE). Another path gives `404`, another method gives `405`.
- **Status info.** `GET /status` has an `info` object: the config file path, whether it exists, the data
  folder, log and token file paths (the path only, never the token), the API port, the instance name and
  the sync folder. The TUI status screen (key `i`) and the panel settings page show it
  ([contract](../../specs/024-config-first-run/contracts/status-info.md)).
- **Access.** The server listens only on `127.0.0.1`. The token is the file `api.token` in the config folder (permissions
  `0600`); the daemon creates it at the first start. The client sends `Authorization: Bearer <token>`. The token does not
  go to the log or to the responses.
- **Port.** The key `api_port` in `config.toml`: 47821 by default, `0` turns the API off. The daemon writes to
  `run.json` the field `api_addr` (when the API listens) or `api_state` and `api_reason` (`port_in_use`,
  `listen_error`, `token_error`). An API failure does not stop the daemon; `status` shows the reason.
- **Reading.** The API opens its own read-only connection to the database (like `status`), so requests do not wait for
  the single write connection. A write of settings goes through the daemon connection.
- **Settings.** The registry of user settings (`llm.*`, `budget.*`, `search.*`, `cc.*`) checks the type
  and the range; `PATCH /settings` writes all changes in one transaction. The `daemon.*` keys are not
  in the registry: `GET` and `PATCH` do not see them. The budget limits (keys, defaults, ranges) are in
  `internal/queue/limits.go`; both the carder and the API read them.
- **Pause.** `POST /sync/pause` and `/sync/resume` write the settings `daemon.paused` and `daemon.paused_since`
  in one transaction (`internal/app/pause.go`). The pause survives a restart. The scheduler does not take new
  runs, the carder gets the state `paused_user`; `status` shows "Paused: yes (since …)".
- **Events.** The hub (`api.Hub`) hands out events to the `/events` streams. A publish does not block the daemon: each
  stream has a buffer for 256 events; on overflow events are lost, and the stream sends a `dropped` frame
  with a counter. At most 16 streams at the same time, the next one gets `503`
  (`too_many_streams`). There is no replay (`Last-Event-ID` is ignored): after a reconnect
  the client reads `/status`.

```text
 scheduler ──── sync.started, sync.finished, segment.queued ──┐
 carder ─────── card.created, budget.exhausted ───────────────┼─▶ Hub ─▶ GET /events (SSE)
 store (hook) ─ format.warning, retention.warning ────────────┘
```

The texts in the events (`title`, `message`) have already gone through `pkg/redact`.

### Card exchange between instances

The package `internal/brainsync` exchanges cards between instances (for example a home PC and a Cloud PC)
through a shared sync folder. Details: `specs/020-brain-sync/` ([plan](../../specs/020-brain-sync/plan.md),
[research](../../specs/020-brain-sync/research.md), [exchange flow](../../specs/020-brain-sync/exchange-flow.md)).

- **Folders.** Each daemon writes only to its own instance folder inside `sync.dir` and only reads the other
  instance folders. A file service such as OneDrive copies the files. The daemons never connect to each other.
  The import never changes or removes a file in a foreign instance folder.
- **Export.** `Export` writes own cards only, as `.md` notes with the frontmatter fields `uid` and `origin`.
  Text goes through `pkg/redact` before it is written. Only changed notes are rewritten. A deleted card
  becomes a tombstone file; the tombstone is removed after 30 days. The export filter `sync.export_projects`
  (`ExportFilter`) limits the notes to the own cards of the listed projects; a card without a project is not
  written. A note that the filter no longer allows is removed and counted as `filtered`, not as a tombstone.
  Tombstones use the full own card set, so a deleted card of any project still gets one when its note is in
  the folder.
- **Import.** `Scan` (or `ScanFiltered` with the import filter `sync.import_projects` and
  `sync.import_namespaces`) reads the foreign folders and returns one batch per instance. `store.ApplyImport`
  is the only writer: a new `(origin, uid)` adds a card, a different hash updates it, the same hash changes
  nothing, a tombstone removes the card and its links. A card with a tombstone pair is never inserted again.
  Entities are matched by `(kind, name)`, projects by slug. Automatic links are computed without an LLM.
  A manual link to a card that is not here yet waits in `sync_pending_links`.
- **Filter fingerprint.** A fingerprint row of the filter is kept in the state of each instance. A changed
  filter makes the next import read the folder again.
- **Bad files.** A placeholder, a partial file, a bad frontmatter, an unknown format and a conflict copy give
  a warning and never stop the run. An unreadable or missing sync folder skips the run with the warning
  `folder_unavailable`. Warning texts hold no card text.
- **Triggers.** `exchangeRunner` (`internal/app/exchange.go`) is a `Runner` of the daemon. It runs an
  exchange at start (`start`), every 15 minutes (`timer`), 30 seconds after the last new card (`card`,
  through `Wake`), and on request (`manual`: `POST /exchange` and the command `memortex exchange`).
  One run at a time holds the lock file in the own instance folder. A failed run never stops the loop.
- **State.** After each run `recordExchange` writes the single row of `exchange_state` (counts, status
  `ok`, `partial`, `failed` or `skipped`, error class only) and replaces the rows of `exchange_warnings`.
  `status` shows them.
- **Schema.** Migration 0005 (schema version 5) adds the columns `cards.uid`, `cards.origin` and
  `cards.sync_hash`, the unique index `idx_cards_origin_uid`, and the tables `sync_instances`,
  `sync_files`, `sync_tombstones`, `sync_pending_links`, `exchange_state` and `exchange_warnings`.
  [`schema.sql`](schema.sql) matches the result of migrations 0001 to 0005.
- **Arch rule.** The component `brainsync` in [`.go-arch-lint.yml`](../../.go-arch-lint.yml) may depend on
  `store`, `redact`, `export` and `platform`. Only `app` uses it.

```text
 home-pc daemon ── export own cards ──▶ sync_dir/home-pc/ ── file service copies ──▶ cloudpc daemon
 home-pc daemon ◀── import (ApplyImport) ── sync_dir/cloudpc/ ◀── export own cards ── cloudpc daemon
```

### Agent work outcomes and MCP failures

Details: `specs/018-mcp-agent-tools/` (contracts [`mcp-tools.md`](../../specs/018-mcp-agent-tools/contracts/mcp-tools.md),
[`http-api.md`](../../specs/018-mcp-agent-tools/contracts/http-api.md)).

- **Outcome write path.** The MCP process does not open the database for writing. The tool `record_outcome` sends the outcome to the
  local API: `POST /outcomes`. The daemon stays the only writer. The steps in the daemon:
  `internal/outcome` `Validate` → `Mask` (`pkg/redact`) → `Hash` → `Build` → `RecordOutcome` in
  `internal/store`. The outcome card and the decision cards are written in one transaction. The same hash a second time
  gives `duplicate: true` and creates no cards. If the daemon is not running, the tool returns an error and saves
  nothing.
- **Package `internal/outcome`.** The input struct `Input`, `Validate` (field limits, a list of `FieldProblem`),
  `Mask`, `Hash` (the same text gives the same hash), `Build` (cards for `store.OutcomeRecord`) and
  `Recorder.Record`, which ties these steps together. The dependency rules are the component `outcome` in
  [`.go-arch-lint.yml`](../../.go-arch-lint.yml).
- **Failure path.** After each tool call with `isError: true` or a JSON-RPC error, the MCP server sends in the
  background `{tool, at, error}` to `POST /mcp/failures` (timeout 2 s, without the call arguments). The daemon writes a
  row to the table `mcp_failures` (migration 0004, schema version 4) and at each write removes the rows
  older than 7 days. `GET /status` returns the field `mcp_failures` (a counter for 24 hours and the last failures);
  `memortex status`, the TUI, the tray and the panel show the line `MCP failures (24 h): N`.
  If the daemon is not running, the server writes one line to stderr.

### Card quality and feedback

The package `internal/quality` scores the cards and checks the feedback on them. It depends only on `store`
and `redact` (component `quality` in [`.go-arch-lint.yml`](../../.go-arch-lint.yml)). Only `app` wires it in.
Details: `specs/028-card-quality-feedback/`.

- **Quality marks.** `thin.go` marks a thin card: a short text (`quality.thin_chars`, reason `short`) or a
  summary that only repeats the title (reason `repeats_title`). `dups.go` finds groups of near-duplicate
  cards by token overlap (`quality.dup_threshold_pct`, default 80). `tokens.go` makes the tokens for both.
- **Feedback.** `feedback.go` has `ValidateFeedback` (verdict `useful` or `wrong`, reason up to
  `feedback.reason_max` = 500 runes) and `MaskFeedback`, which masks the reason through `pkg/redact`.
- **Runner.** `qualityRunner` (`internal/app/quality.go`) is a `Runner` of the daemon. The first build runs
  1 minute after the start. Then it builds every 60 minutes, and also on `Wake` and `RequestRebuild`. A
  failed build never stops the loop. The error class is only `store_read` or `store_write`; it never holds
  card text.
- **Write paths.** The daemon is still the only writer of the database.
  - MCP tool `rate_card` (input `id`, `verdict`, optional `reason`) -> `POST /feedback` -> `store.AddFeedback`.
  - MCP usage middleware (after a successful call of a tool that shows cards) -> `POST /usage` ->
    `store.AddUsage`. The post runs in the background and a failed post is silent.
  - Panel feedback form -> `POST /cards/{id}/feedback` on the panel -> `POST /feedback` on the daemon
    through `pkg/apiclient`. The panel never opens the database.
- **Schema.** Migration 0007 (schema version 7) adds the tables `card_quality` (marks of the last build, keyed
  on `card_id`, rebuilt every hour), `quality_state` (one row: `built_at`, `cards_checked`, `duration_ms`,
  `status` `never`, `ok` or `failed`, `error_class`), `card_feedback` (one row per mark; the same card, verdict, source and client within 10 minutes is not stored again), `card_feedback_counts`
  (counters `useful` and `wrong` per card) and `card_usage` (counters `returns` and `opens` per card). Marks,
  counters and usage are keyed on `card_uid`, with no foreign key, because a batch re-process gives a card
  a new id with the same uid. A row whose uid has no card is an orphan: reads never count it and each build
  deletes it. The migration also adds the settings `quality.*`, `search.feedback_wrong_pct`,
  `search.feedback_useful_pct` and `feedback.reason_max`.

```text
 agent ── rate_card ──▶ MCP ── POST /feedback ──▶ daemon ── store.AddFeedback ──▶ card_feedback, card_feedback_counts
 agent ── search and 6 more tools ──▶ MCP ── POST /usage ──▶ daemon ── store.AddUsage ──▶ card_usage
 panel form ── POST /cards/{id}/feedback ──▶ panel ── POST /feedback ──▶ daemon
 qualityRunner (1 min after start, every 60 min, Wake) ── build ──▶ card_quality, quality_state
```

### Scope isolation

Every session, segment, card, entity and link has a `scope`: `personal` or `team`. Details:
`specs/030-scope-isolation/` ([plan](../../specs/030-scope-isolation/plan.md),
[research](../../specs/030-scope-isolation/research.md),
[data model](../../specs/030-scope-isolation/data-model.md),
[contracts](../../specs/030-scope-isolation/contracts/)).

- **Fail-closed rule.** Everything starts `personal`. A repository becomes `team` only when a valid bundle
  exists and either one of its `repos` patterns matches the normalized `origin` or the repository holds
  the bundle itself. An invalid or missing bundle, a missing repository root or no `origin` give `personal`.
  The last valid allowlist is not used. Derived data takes the strictest scope of its sources.
- **`internal/gitrepo`.** A leaf package, standard library only. It finds the repository root of a path
  (a plain repository, a worktree or a submodule), reads `origin` from `.git/config` and normalizes it to
  `host/owner/name`. It does not call the `git` binary.
- **`internal/bundle`.** `Load` reads `bundle.yaml` and `sources.yaml` and returns a snapshot: state, id,
  patterns, folders and problems with file, line and column. A pattern has `*` only in the last segment;
  a wider pattern is rejected. Only `app` wires it in.
- **Facts, not scope.** The Claude Code collector stores facts only: the repository of the working folder,
  the repositories of the touched files and a flag for a file outside any repository. It reaches
  `internal/app/repoprobe.go` through the small `RepoProbe` interface and does not import `gitrepo`.
- **Runner.** `scopeRunner` (`internal/app/scope.go`) is a `Runner` of the daemon. It runs 10 seconds after
  the start, every 2 minutes and on `Wake`. It reads the bundle files and the `origin` of each known
  repository, then calls `store.ApplyScope`. If the size, the modification time and the hash of both
  bundle files did not change, it reuses the last valid snapshot and skips the parse. It caches a new
  snapshot only when the bundle is valid and the files did not change during the parse. A failed run never stops the loop.
- **One transaction.** `store.ApplyScope` sets the scope of repositories and propagates it to items, cards,
  entities and links, and writes the history table `scope_changes` (source, old scope, new scope, reason,
  time). A change of the allowlist or of an `origin` needs no re-indexing.
- **Masking.** Repository roots and origins go through `pkg/redact` before the database or the log.
- **Read side.** Search takes a scope filter, and `memortex search --scope personal|team|all` sets it.
  `status` and `GET /status` show the bundle state, the problems and the card counts per scope.
- **Schema.** Migration 0008 (schema version 8) adds the column `scope` to five tables and the tables
  `scope_repos`, `item_repos`, `scope_changes` and `scope_state`.
- **Arch rule.** The components `gitrepo` and `bundle` in [`.go-arch-lint.yml`](../../.go-arch-lint.yml) are
  leaves. Only `app` uses them.
- **Packs, profiles and card types.** Feature 032 adds packs, card prompt profiles, path rules and
  custom card types to the same bundle. Layout, layer order and an example:
  [settings-bundle.md](settings-bundle.md). The prompt block of a profile:
  [card-prompt.md](card-prompt.md#profile-block).
- **Module folders.** A module can register a folder of the bundle. The core never reads it
  ([extension API](#extension-api-and-modules)).

```text
 collector ── facts (repo, touched files) ──▶ SQLite ◀── store.ApplyScope ◀── scopeRunner (10 s, 2 min, Wake)
                                                                                 ▲           ▲
                                                           bundle.Load (sources.yaml)    gitrepo (origin)
```

### Markdown source

The package `internal/collector/markdown` reads `*.md` and `*.txt` files of configured local folders or git
repositories and puts them into `internal/store` as `items` and `segments`. It is the second collector after
Claude Code. Details: `specs/031-markdown-source/`
([plan](../../specs/031-markdown-source/plan.md),
[research](../../specs/031-markdown-source/research.md),
[data model](../../specs/031-markdown-source/data-model.md)).

- **Walk and rules.** A full walk of a root selects files by the extensions `.md` and `.txt` (fixed, there is no include key) and the exclude globs. `.git/` and the
  settings bundle folder are always excluded. A file above `markdown.max_file_bytes` is skipped. A file above
  the split threshold is cut by `##` headings; each part is one segment of kind `doc`.
- **Changes without a read.** A file with the same size and modification time is not read. A changed file is
  read and hashed (`source_files.file_hash`, `sha256:<hex>`). An unchanged hash spends no LLM call. A moved
  file is found by its hash and its name, keeps its card and gets the new path. A deleted file is not removed.
- **Watcher.** `fsnotify` watches the root and each folder that the rules do not skip, and adds a new folder
  when it appears. A path must be quiet for 2 seconds (debounce); then the watcher asks for a pass over the
  dirty files only. On Windows `fsnotify` allocates one buffer per folder, so the watcher sets 4 KB per
  folder (64 KB by default). A small buffer can overflow on a burst of events (a `git pull`). Every
  watcher error is treated as possible loss of events: it raises `watch_failed` and asks for a full
  check, which costs about 0.6 s for 10,000 unchanged files. The request can be merged into a run
  that is already active, so the timer full check (every 2 minutes) is the fallback.
- **`internal/store/docs.go`.** `ApplyDocUpdate` stores one file in one writer transaction: it keeps the
  segments whose text did not change, replaces the others (a removed segment takes the cards of its batch
  with it), sets the repository and clears `stale_at`. `MoveDoc` changes the source folder and the path of
  an item, rewrites the segment headers, and refreshes the scope of this item. `MarkDocsStale` sets
  `stale_at` for gone files. `DocCounters` and `FrontmatterErrors` feed `status`.
- **Frontmatter.** YAML frontmatter is parsed without an LLM and stored as card fields. A broken block gives
  the warning `md_frontmatter` with file, line and column; the file is still indexed.
- **Stale cards.** A deleted file keeps its cards, and `items.stale_at` records the time. Search multiplies
  the score of a stale card by `search.stale_pct` (default 30 percent). `memortex search --no-stale` leaves
  stale cards out. An MCP answer and an API card have the field `stale_since`. A file that comes back clears
  `stale_at`.
- **Scope.** Migration 0009 adds the table `scope_folders` (one row per markdown source). A folder maps to
  `team` through the `folders` of `sources.yaml` (feature 030); the scope runner computes it. A file is `team` when its folder or its
  git repository is `team`; otherwise it is `personal`. A folder root is stored with
  `redact.Secrets()`. If masking changes the root, the folder is `personal` with the reason `root masked`.
  The root is shown with `redact.Default()`. A move to a source with another scope refreshes the scope of
  the item, its segments and its cards at once.
- **Masking.** The text of each file goes through `pkg/redact` before the database.
- **Warnings.** The table `source_warnings` has one row per kind: `md_frontmatter`, `md_not_text` (invalid
  UTF-8 in the file or a NUL byte in the first 8 KB), `md_too_large`, `md_read_failed`, `root_missing` and
  `watch_failed`. The collector raises and clears them, except `watch_failed`: the daemon raises it on a
  watcher error or when the watcher cannot start or cannot watch a folder, and clears it after the next
  full check that ends without error while the watcher runs on every folder (or when the watcher
  starts with every watch added). It stays while the watcher cannot start. The daemon never stops on a
  bad file. A broken `[[markdown.sources]]` entry is disabled; the daemon logs it at start and
  `status` shows it.
- **Status.** `status` and `GET /status` have the block "Markdown sources": one line per source with the scope,
  the files, the skipped files, the errors, the stale cards and the time of the last full check, and
  one line per warning.
- **Schema.** Migration 0009 (schema version 9) adds the table `scope_folders`, the columns `items.stale_at`,
  `items.folder_id` and `source_files.file_hash`, and a rebuilt `scope_changes` table (it also logs folder
  changes). No existing item becomes stale.

```text
 files ── fsnotify (2 s debounce) / timer / overflow ──▶ markdown.Collector ── store.ApplyDocUpdate / MoveDoc / MarkDocsStale ──▶ SQLite
                                                                                                          ▲
                                                         scopeRunner (folders of sources.yaml) ── scope_folders
```

## Extension API and modules

The core is the open-source part. Enterprise parts plug into it through a public extension API
and never through `internal/` packages. The API has version v0: a release can change it before v1.
The guide for module authors is [`modules.md`](../modules.md).

- **Public packages.** `ext` has the types and the `Registry`. `ext/extmain` has `Main`, the entry
  point of a build. `ext/exttest` starts the real daemon in a test. A module imports only `ext`,
  `ext/extmain`, `ext/exttest` and `pkg/*`. No exported signature has a type from `internal/`; the
  test `ext/signature_test.go` checks this.
- **Module.** A module has a `Name()` and a `Register(r *ext.Registry)` method. `Register` only
  declares items and does no I/O. The `Registry` accepts tools, routes, commands, jobs, a migration
  track, derived card kinds, bundle folders, event names, status blocks, hooks and the table
  `[modules.<name>]` of the config.
- **Host.** `internal/exthost` is the host side. It reads the items of all modules, builds the
  daemon, the CLI and the MCP process, and stops the start when two modules claim the same name,
  tool, route, command, table or bundle folder. The error names both owners.
- **Open-source build.** `cmd/memortex` calls `extmain.Main` with no module. A build with modules
  has its own `main` package that passes them. `memortex version` prints the edition:
  `edition: community` (Community Edition, CE), or `edition: enterprise (<modules>)` (Enterprise
  Edition, EE). `GET /status` has the same value in the field `edition`; the tray, the TUI and the
  panel show it as `CE` or `EE`.
- **Data.** A module has its own migration track (the table `module_migrations`) and writes only
  its own tables. It reads cards through `Cards()` or the view `ext_cards`, and creates derived
  cards with `UpsertDerivedCard`. Derived items without an owner row are `personal` (fail closed).
- **Safety.** Text from a collected source goes through `pkg/redact` before a module stores,
  publishes, logs or exports it. A module log line is a fixed message. A bad bundle file of a module
  gives a problem record with no file content.
- **Bundle.** A module can read its own folder of the settings bundle. `memortex bundle check`
  loads the bundle and prints the problems of the core and of the modules, and the folders that no
  module reads (`skipped`).
- **Arch rule.** The components `ext`, `extmain`, `exttest` and `exthost` in
  [`.go-arch-lint.yml`](../../.go-arch-lint.yml) limit the dependencies. The core never imports
  a module.

```text
 module ── Register ──▶ ext.Registry ──▶ exthost ──┬─▶ daemon (jobs, routes, hooks, migrations)
                                                   ├─▶ MCP process (tools)
                                                   └─▶ CLI (commands, bundle check)
```

## Key decisions

| Decision | Why |
|---|---|
| Go, one `.exe`, `CGO_ENABLED=0` | simple code for AI generation, fast compiler, no C toolchain on Windows |
| SQLite + FTS5 + BM25, no vectors | free, instant, does not break when the model changes; the LLM puts the Russian word forms into `keywords` |
| The daemon is the only writer | WAL: MCP and the panel read without blocking the write |
| A card = a topic/episode, not a session | a session is cut into segments by messages; long agent runs use the `run` mode with a digest |
| LLM only at indexing time | search needs no network and no cost; a daily budget |
| The UI is separate from the daemon | indexing works when the UI is closed; the UI can be rewritten |
| TUI, tray and panel in Go, no React/TS | one stack and one set of tests; the panel is a local web UI in the browser; the graph is postponed |
| Personal and work data are split by `namespace` | work data (Cloud PC) is connected later and separately |
| Scope is a column, not a namespace | namespace is about the topic, scope is about access; scope fails closed to `personal` |
| A deleted file makes its cards stale, not deleted | the knowledge may still be true; stale cards rank lower and `--no-stale` hides them |

## State

These features are done, plus the MCP extension (018), card quality (028), scope isolation (030), the markdown source (031) and due items (033):

- 001: storage and search (`internal/store`, `internal/search`);
- 002: daemon runtime (`internal/config`, `internal/logging`, `internal/platform`,
  `internal/app`, `internal/app/scheduler`);
- 003: secret masking (`pkg/redact`);
- 004: Claude Code collector (`internal/collector/claudecode`, `internal/queue`);
- 005: card generation (`internal/carder`, `internal/carder/claudecli`, `internal/carder/anthropicapi`);
- 043: the `codex-cli` provider (`internal/carder/codexcli`);
- 006: MCP server (`internal/mcpserver`, `internal/collector/profile`);
- 018: agent tools and work outcomes (`internal/mcpserver`, `internal/outcome`, `POST /outcomes`, `POST /mcp/failures`);
- 007: local API (`internal/api`, `pkg/apiproto`, `internal/app/api.go`, `internal/app/pause.go`);
- 008: tray (`cmd/memortex-tray`, `internal/tray`; data only through `pkg/apiclient`);
- 014: TUI (`cmd/memortex-tui`, `internal/tui`; data only through `pkg/apiclient`);
- 009: panel (`cmd/memortex-panel`, `internal/panel`, `internal/panel/web`; data only through
  `pkg/apiclient`). Milestone M2 completes the interface: the TUI, the tray and the panel are ready;
- 028: quality and feedback of cards (`internal/quality`, `internal/app/quality.go`, `rate_card`,
  `POST /feedback`, `POST /usage`; schema version 7);
- 030: scope isolation (`internal/gitrepo`, `internal/bundle`, `internal/app/scope.go`,
  `internal/store/scope.go`, `search --scope`; schema version 8);
- 031: markdown source (`internal/collector/markdown`, `internal/store/docs.go`, `internal/app/markdown.go`,
  `search --no-stale`; schema version 9);
- 033: due items (`internal/mcpserver/due.go`, `internal/mcpserver/due_select.go`, `internal/store/due.go`,
  `internal/config/due.go`, `internal/app/due_cli.go`; `list_due`, `memortex due`, the `due:` line in
  `status`; no schema change).

The collector (004), the carder (005) and the Obsidian export (010) call `pkg/redact`: the export masks
each text field before the file names and the note text. Masking inside the logger stays open (research R12 of feature 003): either
`.go-arch-lint.yml` changes, or the calling code masks the text before the write to the log. The carder does not write the text
of segments, cards and answers to the log.

The command `mcp` is no longer a stub: it is described by the
[contract of feature 006](../../specs/006-mcp-server/contracts/cli-mcp.md). The command `status` and `run.json`
are extended by the [delta of feature 007](../../specs/007-local-api/contracts/status-delta.md).
