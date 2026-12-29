# PRD: memortex — a second brain for AI agents

> Version: 0.1.27 · Updated: 2026-12-29 · Owner: Oleg Shmyk
> Layer: constitution → intent → **PRD** → specs. Why and the success criteria: [`intent.md`](intent.md) (G-n, SC-n).
> Design details: [`design/`](design/). Specs refer to the IDs of this document (US-n, FR-nn, NFR-nn, §n).

## §1. Overview

A background daemon for Windows, Linux and macOS (`memortex`, Go) collects the history of work with AI
agents, turns it into short search cards with a cheap LLM, stores them in a local SQLite database and
serves them to any agent over MCP. Search is BM25 (SQLite FTS5) with a recency factor, without
embeddings and without an LLM at search time. A separate tray app shows the state and opens a panel
to browse the database. Architecture: [`design/architecture.md`](design/architecture.md).

## §2. User stories

- **US-1**: As an AI agent user, I connect the MCP server, and the agent at once finds my past decisions, fixed bugs and project context from a natural-language query.
- **US-2**: As a user, in a new account or a new agent I get the profile "who I am and what I work on" with one query, so I do not explain it again.
- **US-3**: As a user, I do nothing by hand: finished Claude Code sessions get into the database on their own.
- **US-4**: As a user, after an overnight autonomous agent run on a specification, I find one summary card of the run and separate cards only for significant events.
- **US-5**: As a user, I am sure that tokens and passwords from my sessions get neither into the database nor to the LLM.
- **US-6**: As a user, I see in the tray whether indexing runs, whether there are errors and how much was spent.
- **US-7**: As a user, I search and browse cards in the panel, and I see a feed by project and a graph of links.
- **US-8**: As a user, I set the budget and the model for cards, and I get no unexpected costs.
- **US-9**: As a user, I can open the database as an Obsidian vault without a panel of its own.
- **US-10**: As a user, I connect more sources: git/Spec Kit, Gmail, Notion, other agents.
- **US-11**: As a user who also works in a team, I am sure that my personal history never appears in answers of the team level: everything is personal until an allowlist names it as team knowledge.
- **US-12**: As a user, I point the daemon at a folder or a git repository with markdown files (notes, a team knowledge repository), and the agent finds their content like my sessions.
- **US-13**: As a team, we keep what is specific to us (shared sources, card types, parsing profiles) in one settings bundle, so each member's instance works by the same rules and the core stays general.
- **US-14**: As a user, I ask the agent what is due, and it lists the items whose date in the file frontmatter has come or passed.
- **US-15**: As a team member, I run an instance that holds team knowledge only, so nothing personal can enter its database.

## §3. Functional requirements

### §3.1 Storage and search

- **FR-01**: The database schema follows [`design/schema.sql`](design/schema.sql): sources, source files, records, segments (the queue), cards, the FTS5 index, entities, links, settings, status views. The first schema version is 1. Each migration (FR-02) raises the version. Version 7 (feature 028) adds card feedback marks, card usage and the card quality report. Version 8 (feature 030) adds the scope of items, segments, cards, entities and links, and the tables `scope_repos`, `item_repos`, `scope_changes` and `scope_state`. Version 9 (feature 031) adds the table `scope_folders`, the columns `items.stale_at`, `items.folder_id` and `source_files.file_hash`, and the `folder` kind in `scope_changes`.
- **FR-02**: Schema migrations are versioned with `PRAGMA user_version`. The daemon applies them at start, forward only and without data loss. A module can add its own migration track (FR-02 applies to it too): own version numbers, own tables, and no change to a core migration or a core table ([`modules.md`](modules.md)).
- **FR-03**: Search returns the top-K cards by BM25 with column weights (title 5, keywords 4, questions 3, summary 2, atoms 1), an importance multiplier, a weight half-life (120 days by default; pinned cards do not age) and a feedback factor: more `wrong` marks than `useful` marks give 30% of the score (`search.feedback_wrong_pct`), more `useful` than `wrong` give 120% (`search.feedback_useful_pct`), otherwise 100%. Pinned cards get the factor too — [`design/search.sql`](design/search.sql) (BM25 part; the factor is applied in `internal/search/rank.go`).
- **FR-04**: The user query is turned into an FTS5 expression: RU/EN tokenization, prefix search for words of 4 or more characters, escaping of special characters. Syntactically wrong input does not cause an error.
- **FR-05**: Search filters by namespace, project, card type and period.
- **FR-06**: Settings (thresholds, model, budget, half-life) are stored in the `settings` table and change without a restart.

### §3.2 Daemon

- **FR-10**: One executable file, `memortex.exe` (`memortex` on Linux and macOS). Subcommands: `run` (background), `status` (includes one `Quality:` line with the card quality summary), `stop` (stop the running daemon through the local API and wait until it stops; exit code 0 when it stopped, 5 when no daemon runs, 1 when the daemon still runs or its state is unknown, 2 for wrong arguments), `search <query>`, `mcp` (MCP over STDIO), `note` (a manual decision or note through the daemon), `decisions`, `recent`, `card <id>` (read-only memory reads, the same answers as the MCP tools), `reject-link` (reject a wrong `supersedes` or `conflicts` link between two cards), `rate <id> useful|wrong [--reason]` (mark a card as useful or wrong), `doctor [--json] [--llm]` (check why an agent does not see the memory; `--json` prints a machine-readable report, `--llm` also probes the LLM provider), `due [--days N] [--owner NAME] [--scope personal|team|all] [--limit N] [--json]` (list due items of the markdown notes, the same answer as `list_due`; `status` shows the line `due: N overdue` when an enabled markdown source exists), `bundle check [--json]` (load the configured settings bundle and print its problems; exit code 1 on an error-level problem, 3 when no bundle is configured; it needs no daemon) and `version` (prints the version and a second line `edition: community`, or `edition: enterprise (<modules>)` in a build with modules).
- **FR-11**: On Windows, the config is in `%APPDATA%\memortex\config.toml` and the data (database, logs) is in `%LOCALAPPDATA%\memortex\`. On Linux, the data folder is `$XDG_DATA_HOME/memortex/` (fallback `~/.local/share/memortex/`). On macOS, the config is `~/Library/Application Support/memortex/config.toml` and the data is in the same folder. Flags and environment variables override the paths.
- **FR-12**: Only one `run` instance works at a time (a lock file). A second start reports that the daemon already runs.
- **FR-13**: Autostart at user login (`install-autostart` / `uninstall-autostart`) without administrator rights: on Windows through the per-user registry `Run` key, on macOS through a LaunchAgent in `~/Library/LaunchAgents`. On Linux, autostart is not supported yet: `install-autostart` reports that the platform is unsupported.
- **FR-14**: Graceful shutdown on a signal: unfinished transactions roll back, and segments in the `processing` status go back to the queue.
- **FR-15**: Logs go to a file with rotation. Secrets are not written to the log.

### §3.3 Secret masking

- **FR-20**: Before it is written to the database, all text is masked: secrets are replaced with `[REDACTED:<type>]`, and the count of replacements is saved. The masking is the public package `pkg/redact`; a module uses it too for the text that it stores, logs, exports or sends to an LLM.
- **FR-21**: The supported types and patterns are in [`design/spec-collector-claude-code.md` §9](design/spec-collector-claude-code.md). The set is extensible, and tests cover each type.

### §3.4 Claude Code collector

- **FR-30**: The collector implements [`design/spec-collector-claude-code.md`](design/spec-collector-claude-code.md) in full: file discovery, incremental reading, normalization, dialog/run segmentation, run compression, filters, first start, the acceptance criteria in §12.
- **FR-31**: At start, the daemon checks `cleanupPeriodDays` in the Claude Code settings and warns if the value is below 365 or not set. It does not change the settings file.
- **FR-32**: Sessions that the daemon itself starts to generate cards are not indexed.
- **FR-33**: Each agent collector (Claude Code, Codex, Cursor) has an on/off switch in `config.toml`; the default is on. An off collector reads no session files and creates no segments; its queued segments wait with no LLM call; its stored data stays searchable; `status` shows it as `disabled (config)`.

### §3.5 Card generation

- **FR-40**: The card maker builds the input and the system prompt per [`design/card-prompt.md`](design/card-prompt.md) and accepts only an answer that is valid against [`design/card.schema.json`](design/card.schema.json).
- **FR-41**: Providers: `claude-cli` (`claude -p`, subscription), `anthropic-api` (a cheap model) and `codex-cli` (`codex exec`, the user's Codex login). The choice is in the settings (`llm.provider`) and applies without a restart. The interface allows other providers.
- **FR-42**: An invalid answer gets one retry with the error text. Then the backoff is 15 min → 1 h → 6 h between attempts, and the final status is `failed` after 4 attempts.
- **FR-43**: Daily limits on the number of cards and on the cost. At the limit, the daemon pauses until midnight and raises the `budget.exhausted` event.
- **FR-44**: The model, the prompt version, the tokens and the cost of each card are recorded.
- **FR-45**: Card entities are saved to the graph. Links between cards are built without an LLM from shared entities and the project (`card-prompt.md` §4). The daemon also links contradicting cards with the cheap LLM (`supersedes`, `conflicts`), within the budget of FR-43 (`contradict.max_pairs`, `contradict.daily_usd`).
- **FR-46**: Reprocessing does not spend LLM calls on unchanged text (`content_hash`).

### §3.6 MCP server

- **FR-50**: An MCP server over STDIO (the official Go SDK) with fourteen tools: `search(query, project?, type?, limit?)`, `get_card(id)` (with atoms and a link to the source), `recent(project?, days?)`, `about_me()`, `get_project_summary`, `search_context`, `find_similar_features`, `get_decisions`, `record_outcome`, `record_note`, `rate_card(id, verdict, reason?)` (mark a card useful or wrong), `list_due(scope?, owner?, days?, limit?)` (due items of the markdown notes, FR-87), `explain_scope(path? | url? | card_id?, scope?)` (the scope of a source or a card, FR-97) and `list_sources(scope?, kind?, limit?)` (sources inside the client ceiling, FR-97). Every tool that returns data also takes `scope?` (FR-94).
- **FR-51**: `about_me` returns the pinned profile cards and a summary of the active projects of the last 30 days.
- **FR-52**: The user profile is kept in the `profile.md` file (the path is in the settings) and is indexed as pinned cards of the `person` type.
- **FR-53**: Tool answers are compact: 8 cards by default, each with title, summary, project, date, type and the id for `get_card`. A card with feedback marks also has a `feedback` object (`useful`, `wrong`, `marked_wrong`). A card without marks has no `feedback` object.
- **FR-54**: MCP over HTTP (Streamable HTTP) with a token, to connect from outside the machine. It is off by default.

### §3.7 Local API

- **FR-60**: REST on `127.0.0.1`: `/status`, `/search`, `/cards/{id}`, `/cards`, `/graph`, `/sources`, `/projects`, `/sync`, `/exchange`, `/queue`, `/costs`, `/settings`, `/links/reject`, `/feedback` (POST, a useful or wrong mark), `/usage` (POST, which cards an agent received), `/quality` (GET, the quality report), `/quality/rebuild` (POST, build the report now), `/doctor/probe` (POST, the write probe of `doctor`: one writer transaction that inserts, reads back and rolls back a probe row). A module can add its own routes.
- **FR-61**: SSE `/events`: `sync.started`, `sync.finished`, `segment.queued`, `card.created`, `budget.exhausted`, `format.warning`, `retention.warning`, `feedback.recorded` (`card_id`, `verdict`), `quality.built` (`built_at`, `status`). A module can publish its own event names.
- **FR-62**: Each request checks the token from the local config file. CORS is closed.

### §3.8 Tray, TUI and panel

Three separate clients of the local API, all in Go. The tray and the TUI have no webview. The panel is a local web interface in the browser.
Decisions: [`design/tui-decision.md`](design/tui-decision.md), [`design/panel-decision.md`](design/panel-decision.md).

- **FR-70**: The `memortex-tray` tray app (Go, no webview) shows the state with an icon and a tooltip with counters. The icon color shows the state: blue works, yellow is paused or has a warning, red is stopped (daemon not available). The icon shape also differs per state (idle, syncing, warning, paused, daemon not available).
- **FR-71**: The tray menu: sync now, pause, open interface, logs, restart daemon, exit. "Open interface" opens the panel if it is installed, otherwise `memortex-tui` in a terminal.
- **FR-72**: The panel summary page: progress by source, the latest cards, quick search, the spend for the day and the month.
- **FR-73**: The `memortex-panel` panel (Go `html/template` + htmx, in the browser on `127.0.0.1`): search with filters and scores, a card, a feed by days and projects, sources, queue and cost, settings, and a quality page `/quality` (the card quality report, useful and wrong marks).
- **FR-74** *(postponed, after M2)*: A graph of cards and entities. A click on a node opens the card.
- **FR-75**: The `memortex-tui` TUI in the terminal: search with filters, a card list, the card view, the `recent` feed and the daemon status. The status view has a `quality` line (the card quality summary). The card view shows "Marked wrong by feedback" for a card with more `wrong` marks than `useful` marks.
- **FR-76**: The tray, the TUI and the panel work only through the local API (FR-60…FR-62) and do not open the database themselves.

### §3.9 Export and more sources

- **FR-80**: Export of cards to an Obsidian vault: one `.md` per card with frontmatter and `[[...]]` links to related cards and entities. The export is incremental.
- **FR-81**: A git/Spec Kit source: commits and `specs/*/{spec,plan,tasks}.md` of local repositories.
- **FR-82**: Gmail and Notion sources.
- **FR-83**: Collectors of other agents (Codex, Cursor) through the common collector interface.
- **FR-84**: Card exchange between memortex instances through files in a cloud folder (OneDrive): in both directions, without an LLM, without duplicates. Only the author machine (origin) changes a card.
- **FR-85**: A markdown source: `*.md` and `*.txt` files of configured local folders or git repositories, with exclude globs (`.git/` and the settings bundle folder are always excluded). One file is one segment; a file above a size threshold is split by `##` headings. Reading is incremental (`fsnotify` plus `content_hash`, FR-46): an unchanged file spends no LLM call, a moved file keeps its card and updates the path, a deleted file marks its card as stale. YAML frontmatter is parsed without an LLM and stored as card fields. Text is masked first (FR-20). A broken file gives a counter and a warning (NFR-06).
- **FR-87**: Due items: the MCP tool `list_due(scope?, owner?, days?, limit?)` and the command `memortex due` list cards from markdown sources (FR-85) whose frontmatter date field (`next_action_date` by default, configurable) is on or before today plus N days, and items with no change for more than a configured number of days. No LLM. `status` shows the count of overdue items.

### §3.10 Scope and settings bundles

The team contour of intent 0.4 (G-6, G-7). All of it is optional: an instance without a bundle works as before (SC-9).

- **FR-88**: A settings bundle is a folder with a fixed layout (`bundle.yaml`, `sources.yaml`, `card-types/`, `profiles/`, `packs/<id>/`); its path is in the local config. The bundle may live in a git repository, in a plain folder or anywhere else on disk: the core does not depend on its location. Layers from general to specific: built-in defaults, packs enabled in `bundle.yaml`, the bundle itself, the local config (paths and keys only; it cannot widen scope). An item with the same id on a higher layer replaces the lower one. Bundle errors are reported with file, line and column, like `config.toml`; a broken part is disabled and the rest keeps working. The core ships no industry packs.
- **FR-86**: Card prompt profiles and custom card types. A profile (rules `path glob → profile` in the bundle) adds instructions to the system prompt (FR-40) and restricts the allowed card types. `card-types/` declares card types that extend `card.schema.json`; a card with an undeclared type is invalid. The profile id and version are stored on each card (FR-44); after a profile change, only cards made with that profile are queued again, within the budget (FR-43). Profiles never affect scope.
- **FR-90**: Each indexed item (session, segment, card, entity, link) has a scope: `personal` or `team`. The default is `personal`. Derived data takes the strictest scope of its sources; a session that touched files of another scope is `personal`.
- **FR-91**: The scope `team` is set only by the allowlist `sources.yaml` of the bundle (FR-88): `repos` patterns `host/owner/name` with `*` only in the last segment (wider patterns are rejected with a warning), matched against the normalized `origin` URL, ignoring case; `folders` logical names, mapped to local paths in the local config. A git repository that holds the bundle is `team`. A missing or invalid allowlist makes every item `personal` for team queries and raises a warning in `status` and the log; the last valid list is not used.
- **FR-92**: A change of the allowlist or of a repository `origin` recomputes scope without re-indexing, in 5 minutes or less.
- **FR-93**: Each scope change of a source is logged: source, old scope, new scope, reason, time.
- **FR-94**: Each MCP tool that returns data takes an optional `scope` (`personal` | `team` | `all`), and each returned item has a `scope` field. The default scope is in the config.
- **FR-95**: A client profile (per MCP connection) has `max_scope` and `default_scope`. The effective scope is the intersection of the requested scope and the ceiling; a parameter cannot widen it.
- **FR-96**: The instance mode `team-only` indexes only allowlisted sources: personal data does not enter its database at all.
- **FR-97**: The MCP tools `explain_scope` (the scope of a source or an item, the normalized origin and the matched rule) and `list_sources` (sources with their scope, within the client ceiling). The tray shows item counts per scope, the allowlist state and the time of its last successful read.

### §3.11 Workflows and cases

Enterprise module; not part of this document.
Its requirements are in the Enterprise area.

## §4. Non-functional requirements

- **NFR-01**: Top-8 search takes 100 ms or less on 10,000 cards (SC-1).
- **NFR-02**: A new session is available to search 45 min or less after the last message (SC-2).
- **NFR-03**: Idle use is 100 MB RAM or less and under 1% CPU (SC-7).
- **NFR-04**: `CGO_ENABLED=0`; one `go build` builds each command on Windows, Linux and macOS. The only exception is `memortex-tray` on macOS: `fyne.io/systray` needs CGO (Cocoa), so the macOS tray builds with `CGO_ENABLED=1` and only on macOS (locally or on a macOS CI runner).
- **NFR-05**: Only the daemon writes to the database. Readers work in parallel (WAL).
- **NFR-06**: An unknown input format does not crash the daemon: a line parse error gives a counter and a warning.
- **NFR-07**: All `mise run check` gates are green on every change.
- **NFR-08**: Test coverage of the packages `redact`, `collector`, `search` and `queue` is 80% of lines or more.
- **NFR-09**: On a control set of personal and team sources with shared words, queries of the team level return 0 personal items (SC-8).

## §5. Split into features for Spec Kit

The order follows the dependencies. M1 is the MVP (agents get memory), M2 is the interface, M3 is more sources, M4 is the team contour (intent 0.4), M5 was workflows and cases (§3.11; it moved to the Enterprise area), M6 is the open-core split (the extension API).

| # | Feature (specs/ folder) | Stage | Covers | Depends on |
|---|---|---|---|---|
| 001 | `001-storage-search` | M1 | FR-01…FR-06, NFR-01, NFR-05 | — |
| 002 | `002-daemon-runtime` | M1 | FR-10…FR-15, NFR-03, NFR-04 | 001 |
| 003 | `003-secret-redaction` | M1 | FR-20, FR-21 | — |
| 004 | `004-claude-code-collector` | M1 | FR-30…FR-32, NFR-02, NFR-06 | 001, 002, 003 |
| 005 | `005-card-generation` | M1 | FR-40…FR-46 | 001, 004 |
| 006 | `006-mcp-server` | M1 | FR-50…FR-53 | 001 |
| 007 | `007-local-api` | M2 | FR-60…FR-62 | 001, 002 |
| 008 | `008-tray-app` | M2 | FR-70, FR-71, FR-76, NFR-04 | 007, 014 |
| 009 | `009-panel` | M2 | FR-72, FR-73, FR-76, NFR-04 | 007, 008, 014 |
| 010 | `010-obsidian-export` | M2 | FR-80 | 001, 005 |
| 011 | `011-git-speckit-source` | M3 | FR-81 | 004 |
| 012 | `012-mail-notion-sources` | M3 | FR-82 | 004 |
| 013 | `013-more-agent-collectors` | M3 | FR-83 | 004, 006 |
| 014 | `014-tui` | M2 | FR-75, FR-76, NFR-04, NFR-05 | 007 |
| 016 | `016-worktree-projects` | M1 | FR-05, FR-50 | 015 |
| 017 | `017-project-map` | M1 | FR-05, FR-50 | 016 |
| 018 | `018-mcp-agent-tools` | M1 | FR-50, FR-53, FR-60, FR-20 | 001, 006, 007 |
| 020 | `020-brain-sync` | M3 | FR-84, FR-80 | 001, 010 |
| 021 | `021-macos-support` | M3 | FR-10, FR-11, FR-13, FR-71, NFR-04 | 002, 008, 009, 014 |
| 022 | `022-manual-notes-cli` | M1 | FR-10, FR-50, FR-20 | 018 |
| 023 | `023-card-contradictions` | M2 | FR-10, FR-43, FR-45, FR-50, FR-60, FR-73, FR-75 | 005, 006, 022 |
| 028 | `028-card-quality-feedback` | M2 | FR-03, FR-05, FR-06, FR-10, FR-20, FR-50, FR-53, FR-60, FR-61, FR-62, FR-73, FR-75, FR-76, FR-80, FR-84, NFR-01, NFR-03, NFR-05 | 006, 007, 009, 014, 018, 022, 023 |
| 029 | `029-doctor-command` | M2 | FR-10, FR-60, FR-62, NFR-05 | 007, 018 |
| 030 | `030-scope-isolation` | M4 | FR-88 (loading `bundle.yaml` and `sources.yaml` only), FR-90…FR-93, NFR-09 | 001, 004 |
| 031 | `031-markdown-source` | M4 | FR-85, FR-20, FR-46, NFR-06 | 004, 030 |
| 032 | `032-bundles-and-profiles` | M4 | FR-86, FR-88, FR-40, FR-43, FR-44 | 005, 030, 031 |
| 033 | `033-due-items` | M4 | FR-87, FR-10, FR-50, FR-53 | 006, 031 |
| 034 | `034-scope-mcp-profiles` | M4 | FR-94…FR-97, FR-50, FR-70 | 006, 030 |
| 042 | `042-agent-collector-switch` | M3 | FR-33, FR-11 | 004 |
| 043 | `043-codex-cli-provider` | M3 | FR-41 | 005 |
| 044 | `044-open-core-split` | M6 | FR-02, FR-10, FR-20, FR-50, FR-60, FR-61, FR-87 | 006, 007, 030, 032 |

The M2 order for the interface: 007 → 014 → 008 → 009. All clients use one Go stack, and the panel is built last.
The graph (FR-74) is not part of M2.

> **Note (2026-11-17): §5 table vs `specs/` folders.** The table above does not match the real Spec Kit features.
>
> - **Specs without a row in the table** (add rows with the IDs from their `## Traceability`):
>   - `015-auto-projects` — FR-05, FR-50.
>   - `019-complete-project-list` — FR-60, FR-62, FR-73, FR-75, FR-76.
>   - `024-config-first-run` — FR-10, FR-11, FR-15, FR-60, FR-62, FR-73, FR-75, FR-76, FR-84.
>   - `025-sync-export-filter` — FR-05, FR-20, FR-80, FR-84.
>   - `026-tui-visual-refresh` — FR-70, FR-73, FR-75, FR-76, NFR-04.
> - **Rows without a spec folder** (not specified yet):
>   - `017-project-map` (M1). Its dependency 016 is done; the §5 input for 017 is ready.
>   - `021-macos-support` (M3). FR-11 and FR-13 describe macOS, but no feature implements it yet.
>   - `011`, `012`, `013` (M3). Planned after M1, as the text below says. FR-54 (MCP over HTTP),
>     FR-81, FR-82 and FR-83 have no implementation.
> - **FR-74** (graph) stays postponed and has no feature.
> - **Open tasks in finished features.** Most are manual checks or measurements on Windows:
>   005 T050, 008 T051–T052, 009 T042–T043, 010 T027, 014 T035–T036, 018 T064, 023 T033,
>   024 T020, 026 T035. In 025, T022 is open, but `internal/config/template.toml` already has
>   `export_projects`; check it and mark the task done. (028 T054 was closed on 2026-11-18.)

### Input for `/speckit-specify` per feature

Copy it into the command as it is. For details, follow the links.

- **001**: "SQLite storage and search for memortex: the schema version 1 from docs/design/schema.sql with migrations through user_version, a repository layer, BM25 search with column weights, importance and half-life per docs/design/search.sql, building the FTS5 query from RU/EN text, filters. Covers FR-01…FR-06, NFR-01, NFR-05."
- **002**: "The daemon skeleton: the subcommands run/status/search/mcp/version, the Windows config and data paths, a single instance, autostart at login without administrator rights, graceful shutdown, logs with rotation, a sync scheduler. Covers FR-10…FR-15, NFR-03, NFR-04."
- **003**: "A secret masking library: the types and patterns from docs/design/spec-collector-claude-code.md §9, an entropy check, a replacement counter, table tests for each type. Covers FR-20, FR-21."
- **004**: "A Claude Code session collector strictly per docs/design/spec-collector-claude-code.md, including the acceptance criteria in §12 and the test data in §13. Covers FR-30…FR-32, NFR-02, NFR-06."
- **005**: "Card generation: batches of segments, the prompt and the JSON schema from docs/design/card-prompt.md and card.schema.json, the providers claude-cli and anthropic-api, validation and retry, backoff, a daily budget, cost accounting, entities and links without an LLM. Covers FR-40…FR-46."
- **006**: "An MCP server over STDIO on the official Go SDK: the tools search, get_card, recent, about_me; the profile from profile.md as pinned cards. Covers FR-50…FR-53."
- **007**: "A local REST + SSE API on 127.0.0.1 with a token for the TUI, the tray and the panel. Covers FR-60…FR-62."
- **008**: "The memortex-tray tray app in pure Go without a webview, a separate command cmd/memortex-tray: icon states and a tooltip with counters, a menu (sync, pause, open interface, logs, restart daemon, exit). Open interface opens the panel if it is installed, otherwise memortex-tui in a terminal. The link to the daemon is only the local API and SSE. Build with CGO_ENABLED=0 on Windows and Linux. Covers FR-70, FR-71, FR-76, NFR-04."
- **009**: "The memortex-panel panel as a local web interface per docs/design/panel-decision.md: a separate command cmd/memortex-panel on 127.0.0.1, pages on Go html/template and htmx, files embedded through embed, no node and no CDN. Pages: summary, search with filters and scores, a card, a feed by days and projects, sources, queue and cost, settings. The tray opens the panel with a link that has a one-time token, and the panel swaps it for a cookie. Data only through the local API with the same client as memortex-tui; daemon events from SSE /events pass to the browser. The graph is out of scope. Build with CGO_ENABLED=0 on Windows and Linux. Covers FR-72, FR-73, FR-76, NFR-04."
- **010**: "Incremental export of cards to an Obsidian vault. Covers FR-80."
- **013**: "Collector of Codex sessions for memortex, through the common collector interface. Covers FR-83 (Codex part). Same pipeline as the Claude Code collector (specs/004, docs/design/spec-collector-claude-code.md): read the session files of Codex incrementally, split them into dialogs and runs, compress long autonomous runs into digests, and save segments for card generation. The source kind is `codex`; the store already allows this kind, and the daemon now warns once about an unknown kind `codex`. Replace the warning with a real collector. Rules: the project comes from the working folder (cwd) of the session and uses the existing rules (specs/015-auto-projects, 016-worktree-projects, 017-project-map); all collected text goes through pkg/redact before the database; an unknown input format or a bad line gives a counter and a warning, and the daemon does not crash; sessions that the daemon starts itself are not collected; import of the old history on the first start; a finished session is searchable in 45 minutes or less. Reuse the code shared with the Claude Code collector instead of copying it; move shared parts to the common collector layer only if needed. Tests use fixtures in testdata/ and include a seeded secret. Out of scope: the Cursor collector (a separate feature after this one), MCP over HTTP (FR-54, backlog #37), and any change of the Claude Code collector behavior. Traceability: FR-83, feature 013 `013-more-agent-collectors`, NFR-02, NFR-06, intent G-1."
- **014**: "The memortex-tui terminal interface on Bubble Tea (Bubbles, Lip Gloss) as a separate command cmd/memortex-tui. Screens: search with the filters project and type and an input field, a card list with a score, a card view with atoms and a link to the source, a recent feed by days, the daemon status. Data only through the local REST API on 127.0.0.1 with the token from the config file; updates through SSE /events. There is no direct SQLite access. If the daemon is not available, the TUI shows a clear error and retries the connection. Build with CGO_ENABLED=0 on Windows and Linux. The Update logic is covered by tests without a terminal. Covers FR-75, FR-76, NFR-04, NFR-05."
- **016**: "Worktree folders belong to the main project. Before the rule "last folder" (specs/015-auto-projects, research R2), the function ProjectFromCwd compares the cwd after redact with the worktree patterns, ignoring case: `<path>\<repo>\.claude\worktrees\<name>[\…]` → `<repo>` (Claude Code); `<any path>\.herdr\worktrees\<repo>\<name>[\…]` → `<repo>` (herdr); `<root>\<repo>\<name>[\…]` → `<repo>` for each `<root>` from the new config list `projects.worktree_roots` (Orca, for example `C:\Work\orca`; empty by default). A masked worktree name does not stop the match. The collector and backfill-projects use one function. Nested folders that are not worktrees follow rule 015. Test data: 4 real cases from specs/015-auto-projects/checklists/manual-check.md. Aliases and project merging are out of scope. Covers FR-05, FR-50."
- **017**: "Explicit project rules in the config. A new list `[[projects.map]]`, each rule has the fields `prefix` (an absolute folder) and `slug`, and an optional field `name`. ProjectFromCwd first compares the cwd after redact with the map rules, then with the worktree patterns from specs/016-worktree-projects, then with rule 015. The comparison is by path segments, ignoring case and the kind of separator, as in 016; with several matches the longest `prefix` wins. Example: `prefix = 'C:\Projects\scribe'`, `slug = 'scribe'` — sessions in `C:\Projects\scribe\apps\mobile\lib\features` go to the project `scribe`. Config check at start: a relative path, a drive root, an empty or wrong slug, a repeated `prefix` — an error with the key position. The collector and backfill-projects use one function. Relinking sessions that are already linked to a project is a question for clarify. Merging and renaming existing projects are out of scope. Covers FR-05, FR-50."
- **021**: "macOS (arm64) support for memortex, memortex-tui, memortex-panel and memortex-tray. Add macOS branches in internal/platform with the darwin build tag: config and data paths in ~/Library/Application Support/memortex (FR-11); autostart through a LaunchAgent plist in ~/Library/LaunchAgents and launchctl, without administrator rights (FR-13); open folders and URLs with the open command instead of xdg-open; terminal detection with TIOCGETA; the tray item 'Open interface' starts memortex-tui in a new Terminal.app window (FR-71). The existing Linux branch keeps its behavior. Build: mise tasks build:cross:*:darwin for the daemon, TUI and panel with CGO_ENABLED=0; memortex-tray for macOS builds with CGO_ENABLED=1 only on macOS, in a separate task and a separate CI job on a macOS runner (NFR-04). Tests for platform logic run without a real launchctl and without a real tray. Apple code signing and notarization are out of scope; the README explains how to remove the quarantine attribute. Intel Macs (amd64) are a question for clarify. Covers FR-10, FR-11, FR-13, FR-71, NFR-04."
- **030**: "Scope isolation for memortex. Every indexed item (session, segment, card, entity, link) gets a scope `personal` or `team`; the default is `personal`. `team` is set only when the source matches the allowlist `sources.yaml` of the settings bundle, a folder whose path is in the local config; the core does not depend on where the bundle lives. This feature loads only `bundle.yaml` and `sources.yaml` from the bundle. Allowlist: `repos` patterns `host/owner/name` with `*` only in the last segment, patterns wider than `host/owner/*` are rejected with a warning; `folders` logical names mapped to local paths in the local config. A repository matches by its normalized `origin` URL (no scheme, no `.git`, ssh and https as `host/owner/name`, ignoring case); only `origin` counts; a repository without a remote is `personal`; a git submodule is judged by its own origin. A git repository that holds the bundle is always `team`. Derived data takes the strictest scope of its sources; a session that touched files of another scope, or that runs outside a git repository, is `personal`. A missing or invalid `sources.yaml` makes every item `personal` for team queries and shows a warning in status and logs; the last valid list is not used. A change of `sources.yaml` or of a repository `origin` recomputes scope without re-indexing, in 5 minutes or less; each change is logged (source, from, to, reason, time). The next schema version. An instance without a bundle behaves as before (intent SC-9). Decide in clarify: a separate `scope` column next to `namespace` (recommended: namespace is about the topic, scope is about access) or an extension of namespace. Out of scope: the MCP scope parameter and client profiles (feature 034), profiles and card types of the bundle (feature 032), MCP over HTTP. Covers FR-88 (loading only), FR-90…FR-93, NFR-09; intent G-6, SC-8, SC-9."
- **031**: "A markdown source for memortex: index `*.md` and `*.txt` files of configured local folders or git repositories, with exclude globs in the config; `.git/` and the settings bundle folder are always excluded. One file is one segment; a file longer than a threshold is split by `##` headings. Incremental with fsnotify and `content_hash` (FR-46): an unchanged file spends no LLM call, a file moved between folders keeps its card and updates the path, a deleted file marks the card as stale and does not remove it. YAML frontmatter is parsed without an LLM and stored as card fields. All text goes through pkg/redact before the database. Scope comes from feature 030 (the origin of the repository, or the folder mapping). An unknown or broken file gives a counter and a warning, and the daemon does not crash. Acceptance: a new file that arrives with `git pull` is searchable in 5 minutes or less. Out of scope: git commits and Spec Kit files (feature 011), Gmail and Notion. Covers FR-85, FR-20, FR-46, NFR-06; intent G-1, G-3."
- **032**: "Settings bundles, layers, card prompt profiles and custom card types for memortex. Layers from general to specific: built-in defaults shipped with memortex, packs (folders `packs/<id>/` inside the bundle, enabled in `bundle.yaml`), the bundle itself (path from feature 030), the local config (paths and keys only, it cannot widen scope). A profile or a card type with the same id on a higher layer replaces the lower one; `status` shows which layer gave each profile. The bundle folder `profiles/` holds rules `path glob → profile`; a profile adds instructions to the system prompt of docs/design/card-prompt.md and restricts the allowed card types. The bundle folder `card-types/` declares custom card types that extend card.schema.json; a card with an undeclared type fails validation. Profiles change only how text is parsed and never affect scope. Errors in a bundle (unknown type, broken YAML) are reported with file, line and column like config.toml; a broken profile is disabled and the rest of the bundle keeps working. The core ships no industry packs and no team-specific card types: tests use a fixture pack in testdata/, and the docs show one short example. The profile id and version are stored on each card next to the prompt version (FR-44); after a profile change only cards made with that profile are queued again, within the daily budget (FR-43). Out of scope: a UI or an API to edit bundles. Covers FR-86, FR-88, FR-40, FR-43, FR-44; intent G-7."
- **033**: "Due items for memortex: an MCP tool `list_due(scope?, owner?, days?)` and a CLI command `memortex due` list cards from markdown sources (feature 031) whose frontmatter date field (`next_action_date` by default, the field name is in the config) is on or before today plus N days, and items with no change for more than a configured number of days, sorted by date; each item has title, owner, next action, date and file path. No LLM. `status` shows one line with the count of overdue items. The tool respects scope (feature 030). Covers FR-87, FR-10, FR-50, FR-53."
- **034**: "Scope in MCP and client profiles for memortex: every MCP tool that returns data takes an optional `scope` (`personal` | `team` | `all`) and returns a `scope` field on every item; the default scope is in the config. A client profile has `max_scope` and `default_scope`; the effective scope is the intersection of the requested scope and the ceiling, and a parameter cannot widen it. An instance mode `team-only` indexes only allowlisted sources, so personal data never enters its database. New tools: `explain_scope` (the scope of a source or an item, the normalized origin and the matched rule or 'no match') and `list_sources` (a client with the ceiling `team` does not see personal sources, even by name). The tray shows item counts per scope, the allowlist state and the time of its last successful read. Out of scope: MCP over HTTP and tokens (FR-54). Covers FR-94…FR-97, FR-50, FR-70; intent G-6, SC-8."
- **042**: "A config switch for each agent session collector of memortex: Claude Code, Codex and Cursor, default on. An off collector starts no watcher and no scan, reads no session files and creates no segments or queue entries; segments of this agent already in the card queue wait with no LLM call until the switch is on again. Stored data is never deleted and stays in search, MCP and exports; a switch that goes on again continues from the saved read positions with no duplicates. An off agent with no source gets no default source. `status`, the TUI and the panel show the source as `disabled (config)` with no new warnings. The switch can only turn a collector off, never force a disabled source on. A change applies after a restart. The Cursor key is reserved for the Cursor collector; feature 013 must honor the Codex key. Out of scope: config roots for collectors and live reload. Covers FR-33, FR-11; backlog #71."
- **043**: "A third card provider for memortex: `codex-cli` runs `codex exec` with the user's own Codex login. The user selects it with `llm.provider`; the default stays `claude-cli`. It serves card calls, contradiction checks and `doctor --llm`. A missing command, a missing login and a usage limit keep the segments waiting. The call runs in a read-only sandbox with no web search, no subagents and a reduced environment. Out of scope: a local LLM provider, a provider for each source and a filter by project at collection. Covers FR-41, FR-40…FR-46, FR-10."
- **044**: "Open-core split for memortex: a public extension API (`ext`, `ext/extmain`, `ext/exttest`) through which a module adds tools, routes, commands, jobs, migration tracks, derived card kinds, bundle folders, events, status and hooks; the config table `[modules.<name>]`; `bundle check`; the `edition` line of `version`. The core builds and works with no module and ships no workflow or case code; workflows and cases become the first Enterprise module in the Enterprise area. The core documents, the architecture and the OpenAPI file lose the case text. Covers FR-02, FR-10, FR-20, FR-50, FR-60, FR-61, FR-87; intent G-7 and the section \"Open source and Enterprise\"."

Features 011–013 are specified after M1, when it is clear which sources give more value.
Features 030–034 (M4): 030 → 031 → 033 and 032; 034 starts when a second person runs an instance.

## §6. Out of scope

See intent: OOS-1…OOS-5 and OOS-7 (OOS-6 was removed in intent 0.2; OOS-1 was narrowed in intent 0.4: a team contour through shared files is in scope, a shared server is not). A Cloud PC exchanges cards through files (020, FR-84); there is no shared live database and no network access between machines.

## §7. Open questions

- The default card provider: `claude -p` (subscription, limits) or a cheap model through the API (cents, no subscription limits). Decide in feature 005 after a measurement on real sessions.
- Where to keep `profile.md`: in the project repository or in `%APPDATA%`.
- The repository host (GitHub or GitLab): CI depends on it (now it is GitHub Actions).
- ~~The tray library for 008~~: decided, `fyne.io/systray` v1.12.2; the build with `CGO_ENABLED=0` on Windows and Linux is checked (research R1 of feature 008).

## Changelog

- 2026-11-03 0.1 — initial version
- 2026-11-04 0.1.1 — FR-01: schema version is 1 ("v2" was the design revision); spec 001 clarification
- 2026-11-09 0.1.2 — §7: tray library decided, `fyne.io/systray` v1.12.2 (feature 008, research R1)
- 2026-11-09 0.1.3 — §5 input for 009: the sentence about `internal/redact` is removed; the panel shows text from the local API as is (already masked by the daemon), clarification 2026-11-08 in spec 009
- 2026-11-10 0.1.4 — §5: feature 017 `017-project-map` (explicit path → project rules in the config), after 016
- 2026-11-13 0.1.5 — macOS support (intent 0.2, OOS-6 removed): §1, FR-10, FR-11, FR-13 cover macOS; NFR-04 allows CGO only for `memortex-tray` on macOS; §5: feature 021 `021-macos-support`
- 2026-11-14 0.1.6 — feature 022 `022-manual-notes-cli`: FR-10 lists `note`, `decisions`, `recent`, `card`; FR-50 has ten tools with `record_note`; §5 row 022
- 2026-11-15 0.1.7 — feature 023 `023-card-contradictions`: FR-10 adds `reject-link`; FR-45 adds LLM links `supersedes` and `conflicts` within the budget; FR-60 adds `/links/reject`; §5 row 023
- 2026-11-17 0.1.8 — §5: note about the gaps between the feature table and `specs/` (missing rows, features without a spec, open tasks)
- 2026-11-18 0.1.9 — feature 028 `028-card-quality-feedback`: FR-03 adds the feedback factor; FR-10 adds `rate` and the `status` quality line; FR-50 has eleven tools with `rate_card`; FR-60 adds `/feedback`, `/usage`, `/quality`, `/quality/rebuild`; FR-61 adds `feedback.recorded` and `quality.built`; FR-73 adds the quality page; §5 row 028
- 2026-11-18 0.1.10 — feature 028, the rest: FR-01 names the current schema version 7; FR-53 adds the `feedback` object in tool answers; FR-75 adds the TUI quality line and the "Marked wrong by feedback" line; §5 note lists the open task 028 T054. FR-01, FR-53 and FR-75 are translated to English
- 2026-11-18 0.1.11 — Linux is a target platform: §1, FR-10, FR-11 and FR-13 name Linux (XDG data folder; autostart not supported yet)
- 2026-11-18 0.1.12 — the whole document is translated to English; FR-70 names the tray icon colors (blue works, yellow paused or warning, red stopped); §5 note: 028 T054 is closed
- 2026-11-23 0.1.13 — feature 029 `029-doctor-command`: FR-10 adds `doctor [--json] [--llm]`; FR-60 adds `/doctor/probe` (the write probe); §5 row 029
- 2026-11-28 0.1.17 — feature 030 `030-scope-isolation`: FR-01 names the current schema version 8 (the scope column and the tables `scope_repos`, `item_repos`, `scope_changes`, `scope_state`)
- 2026-11-28 0.1.18 — feature 031 `031-markdown-source`: FR-01 names the current schema version 9 (the table `scope_folders`, the columns `items.stale_at`, `items.folder_id`, `source_files.file_hash`); FR-85 is implemented (031 T052, the manual check on Windows, is still open)
- 2026-11-29 0.1.19 — feature 033 `033-due-items`: FR-10 adds `due [--days N] [--owner NAME] [--scope personal|team|all] [--limit N] [--json]` and the `status` line `due: N overdue`; FR-50 has twelve tools with `list_due(scope?, owner?, days?, limit?)`; FR-87 adds the `limit` parameter; FR-87 is implemented (033 T031, the manual check on Windows, passed)
- 2026-11-30 0.1.21 — feature 034 `034-scope-mcp-profiles`: FR-50 has fourteen tools with `explain_scope` and `list_sources`; every data tool takes `scope?` (FR-94); FR-10 `mcp` takes `[--profile <name>]` (FR-95); config keys `[instance] mode`, `[mcp] default_scope` and `[mcp.profiles.<name>]` (FR-94…FR-96)
- 2026-11-29 0.1.20 — an Enterprise module feature: §5 dependencies changed (the row moved to the Enterprise area in 0.1.26)
- 2026-11-27 0.1.16 — §3.11 got its own intent and a traceability line (these moved to the Enterprise area in 0.1.26)
- 2026-11-27 0.1.15 — an Enterprise module (workflows and cases): US-16…US-19, new §3.11 with FR-100…FR-110, NFR-10, §5 stage M5 with rows and inputs (all moved to the Enterprise area in 0.1.26)
- 2026-11-27 0.1.14 — team contour (intent 0.4): US-11…US-15; FR-85 (markdown source), FR-87 (due items); new §3.10 with FR-86 (profiles and custom card types), FR-88 (settings bundles and layers), FR-90…FR-93 (scope, allowlist, recompute, log), FR-94…FR-97 (scope in MCP, client profiles, `team-only`, `explain_scope`, `list_sources`); NFR-09; §5 stage M4 with rows and inputs 030–034; §6 names OOS-7 and the narrowed OOS-1
- 2026-12-01 0.1.22 — feature 042 `042-agent-collector-switch`: new FR-33 (on/off switch per agent collector); §5 row and input 042. §5 row 013 no longer lists FR-54 (deferred to backlog #37); the 013 input names backlog #37
- 2026-12-04 0.1.23 — an Enterprise module feature: FR-61 and FR-108 changed (moved to the Enterprise area in 0.1.26); schema version 15 with the index `idx_cards_segment`
- 2026-12-04 0.1.24 — an Enterprise module feature: FR-60 got read endpoints (moved to the Enterprise area in 0.1.26)
- 2026-12-05 0.1.25 — an Enterprise module feature: FR-106 is implemented; FR-50, FR-10 and FR-60 changed and got the error code `conflict` (the module parts moved to the Enterprise area in 0.1.26)
- 2026-12-10 0.1.26 — feature 044 `044-open-core-split` (intent 0.6): FR-02 allows module migration tracks; FR-10 drops the case commands and adds `bundle check` and the `edition` line of `version`; FR-20 names `pkg/redact`; FR-50 has fourteen tools; FR-60 and FR-61 drop the case routes and events; §3.11 becomes a pointer to the Enterprise area; US-16…US-19 and NFR-10 move to the Enterprise area; §5 loses the rows and inputs of the Enterprise module, stage M6 and row and input 044 added
- 2026-12-29 0.1.27 — feature 043 `043-codex-cli-provider` (intent 0.7): FR-41 names three providers; §5 row and input 043
