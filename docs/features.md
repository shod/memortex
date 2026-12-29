# memortex features

A complete list of what memortex does. For the reason behind the project, read
[`intent.md`](intent.md). For the exact requirements, read [`prd.md`](prd.md). For the design,
read [`design/architecture.md`](design/architecture.md).

memortex is a local "second brain" for AI agents. A background daemon collects your work history,
turns it into short search cards with a cheap LLM, and gives the cards to any agent over MCP.

## Status legend

| Mark | Meaning |
|---|---|
| **Ready** | Implemented and in the main branch |
| **In progress** | A feature branch exists, not merged yet |
| **Planned** | In the PRD, not implemented |

## 1. Automatic collection

The daemon fills the memory on its own. You do not write notes, and the agent does not call a "save" tool.

| Feature | Status | Description |
|---|---|---|
| Claude Code collector | Ready | Reads the session files (`*.jsonl`) incrementally. It watches the folders with `fsnotify` and also runs on a timer. |
| Import of old history | Ready | On the first start, the daemon reads the sessions that are already on disk. Claude Code deletes old sessions after 30 days; memortex keeps them. |
| Segments | Ready | The collector splits a session into dialogs and runs. A long autonomous run becomes one digest, not thousands of lines. |
| Fast availability | Ready | A finished session is searchable in 45 minutes or less. An open session grows as a segment and closes after a quiet period. |
| Own sessions skipped | Ready | Sessions that the daemon starts to make cards are not collected again. |
| Retention warning | Ready | The daemon warns when `cleanupPeriodDays` in Claude Code is below 365 or not set. It never changes that file. |
| Format warnings | Ready | An unknown input format or a bad line gives a counter and a warning. The daemon does not crash. |
| Projects from the folder | Ready | The project comes from the working folder (`cwd`) of the session. |
| Worktree projects | Ready | Worktree folders (Claude Code, herdr, Orca) belong to the main project. |
| Project rules in config | Planned | `[[projects.map]]` maps a folder prefix to a project slug (feature 017). |
| Markdown source | Ready | User guide: [`markdown-source.md`](markdown-source.md). Reads `*.md` and `*.txt` files of local folders or git repositories (FR-85). A file is one segment; a long file is split by `##` headings. It watches with `fsnotify` and also runs a full check on a timer. An unchanged file spends no LLM call. A moved file keeps its card. Frontmatter becomes card fields without an LLM. A bad file gives a counter and a warning. |
| Stale cards | Ready | A deleted file keeps its cards, marked stale. Stale cards rank lower (`search.stale_pct`). `search --no-stale` leaves them out. |
| Due items | Ready | User guide: [`due-items.md`](due-items.md). Notes with a `next_action_date` in the past, today or soon, and tracked notes that nobody changed for a long time. `memortex due`, the MCP tool `list_due` and the `due:` line in `status`. No LLM call. |
| Other sources | Planned | Git and Spec Kit files, Gmail, Notion, Cursor. |

## 2. Secret masking

Secret masking runs before any text goes to the database, an LLM, a log or an export.

- Tokens, keys and passwords become `[REDACTED:<type>]`.
- The daemon saves the count of replacements.
- Tests cover each supported type. The goal is 0 leaked secrets on the control set.
- The API events, the logs and the card exchange files are masked too.

## 3. Card generation

A card is one topic or episode. It is not one session.

| Feature | Status | Description |
|---|---|---|
| Card format | Ready | Title, summary, keywords, likely questions, atoms (facts, decisions, errors, fixes, commands), entities, importance and a link to the source. |
| Card types | Ready | `note`, `decision`, `task`, `error_fix`, `howto`, `person`, `idea`, `run`. |
| Three LLM providers | Ready | `claude-cli` (runs `claude -p`, a subscription is enough), `anthropic-api` (a cheap model, needs `ANTHROPIC_API_KEY`) and `codex-cli` (runs `codex exec` with your Codex login). Select one with `llm.provider`. A change applies from the next card call, without a restart. The config key `[llm] provider` can also select the provider, also before the first start. |
| Validation and retry | Ready | The daemon accepts only an answer that matches the JSON schema. An invalid answer gets one retry. Then the backoff is 15 min, 1 h, 6 h, and the final status is `failed` after 4 attempts. |
| Daily budget | Ready | Limits on the number of cards and on the cost per day. At the limit, the daemon pauses until midnight. |
| Cost accounting | Ready | Each card records its model, prompt version, tokens and cost. |
| No repeated cost | Ready | Unchanged text is not sent to the LLM again (`content_hash`). |
| Limit handling | Ready | A subscription or API limit pauses the worker until the reset time. The pause belongs to the provider that reported the limit. |
| Entities and links | Ready | Cards share entities (tech, person, topic, org, file). The daemon links related cards without an LLM. |
| Contradictions | Ready | A cheap LLM finds cards that replace (`supersedes`) or contradict (`conflicts`) each other. This has its own daily budget. You can reject a wrong link with `reject-link`. |

## 4. Search

Search is local and fast. It uses no embeddings, no network and no LLM.

- **Ranking:** BM25 on SQLite FTS5 with column weights (title 5, keywords 4, questions 3, summary 2, atoms 1).
- **Corrections:** an importance multiplier and a freshness half-life (120 days by default). Pinned cards do not age.
- **Feedback factor:** a card with more `wrong` marks than `useful` marks gets 30% of its score. A card with more `useful` marks gets 120%.
- **Query handling:** Russian and English tokens, prefix search for words of 4 or more characters, safe handling of special characters. A bad query never causes an error.
- **Filters:** namespace, project, card type, period and scope (`memortex search --scope personal|team|all`).
- **Speed:** top 8 cards in 100 ms or less on 10,000 cards.
- **Namespaces:** personal and work data are kept apart.

## 5. MCP server

`memortex mcp` serves MCP over STDIO. It works with Claude Code, Claude Desktop and other MCP clients.
Answers are short: 8 cards by default, each with title, summary, project, date, type and an id.

| Tool | Writes? | What it does |
|---|---|---|
| `search` | no | Finds cards by a natural-language query, with filters. |
| `search_context` | no | The same ranked search, for the specify stage of a new feature. |
| `get_card` | no | Returns one full card with atoms and a link to the source. |
| `recent` | no | Returns the latest cards, for all projects or one project. |
| `about_me` | no | Returns your pinned profile cards and the active projects of the last 30 days. |
| `get_project_summary` | no | Returns one project in depth: path, active period, technologies, decisions, latest work. |
| `get_decisions` | no | Returns the decisions of a project, newest first. |
| `find_similar_features` | no | Finds similar features or fixes in other projects. |
| `list_due` | no | Returns the due items of the markdown notes: overdue, due today, upcoming and stalled. See [`due-items.md`](due-items.md). |
| `record_outcome` | yes | Saves the result of a finished task. |
| `record_note` | yes | Saves a short decision or note. |
| `rate_card` | yes | Marks a card as `useful` or `wrong`. |
| `explain_scope` | no | Says why a path, a repository URL or a card is `personal` or `team`. |
| `list_sources` | no | Lists the repositories and folders with their scope, inside the client ceiling. |

Important rules:

- Every tool that returns data takes an optional `scope`. A client profile (`memortex mcp --profile <name>`) sets a ceiling that a call cannot widen. See [`mcp-setup.md`](mcp-setup.md#scope-and-client-profiles).
- The three write tools send the data to the daemon. The MCP process never writes to the database.
- Each tool description names the work stage when to use it.
- The profile comes from the `profile.md` file and is indexed as pinned `person` cards.
- The server reports its own tool failures to the daemon. `status` shows the count.
- MCP over HTTP (with a token) is **Planned**.

### Session start hook

A Claude Code `SessionStart` hook can run `memortex decisions --limit 10`. The agent then starts
with the decisions of the current project already in its context. The hook never blocks the session.
See [`session-start-hook.md`](session-start-hook.md).

## 6. Work outcomes and notes

- `record_outcome` saves the result of a finished task as an outcome card plus decision cards, in one transaction. The same content a second time creates nothing (`duplicate: true`).
- `memortex note` and `record_note` save a manual decision or note.
- The text is validated, masked and hashed before it is stored.

## 7. Card quality and feedback

| Feature | Status | Description |
|---|---|---|
| Useful or wrong marks | Ready | An agent (`rate_card`), the CLI (`memortex rate`) or the panel can mark a card. A reason (500 characters or less) is masked. |
| Usage counters | Ready | The daemon counts how often a card is returned and opened. |
| Thin cards | Ready | A card with short text, or a summary that only repeats the title, is marked. |
| Near-duplicates | Ready | Groups of cards with an overlap of 80% or more are found. |
| Quality report | Ready | Rebuilt every hour (and on request). It is in `status`, the panel page `/quality` and the TUI. |
| Effect on search | Ready | Marks change the ranking (see section 4). |

## 8. Daemon and operation

`memortex run` is one background process. It is the only writer of the database.

- **Single instance:** a lock file stops a second `run`.
- **Autostart:** `install-autostart` and `uninstall-autostart`, without administrator rights. Windows uses the registry `Run` key. macOS uses a LaunchAgent. Linux is not supported yet.
- **Scheduler:** source sync with intervals, a skip of a busy source, one run after sleep, and a manual trigger.
- **Pause and resume:** the pause survives a restart.
- **Graceful shutdown:** open transactions roll back. Segments in `processing` return to the queue.
- **Migrations:** schema versions use `PRAGMA user_version`. The daemon applies them at start, forward only, without data loss. The current version is 18. A module keeps its own migration track in the table `module_migrations`.
- **Config:** `config.toml` is created from a commented template on the first start. The priority is flag, then environment variable, then file. Most settings change without a restart.
- **Logs:** JSON in a file with rotation by size. Secrets never go to the log.
- **Resource use:** 100 MB RAM or less and under 1% CPU when idle.
- **Platforms:** Windows 11 (main), macOS arm64 (preview, no tray yet), Linux (no autostart yet).

## 9. Command line

`memortex [--config <path>] [--data-dir <path>] [--log-level <level>] <command>`

| Command | What it does |
|---|---|
| `run` | Runs the daemon. |
| `status [--json]` | Shows the daemon state, queue, costs, warnings, MCP failures, one quality line and one scope line. |
| `stop` | Asks the running daemon to stop through the local API and waits until it stops. It does not stop `memortex mcp` processes. It does not work with `api_port = 0`. Exit codes: 0 stopped, 5 not running, 1 still running or state unknown, 2 wrong arguments. |
| `search [--scope personal\|team\|all] <query>` | Searches the cards. Flags come before the query. |
| `recent`, `decisions`, `card <id>` | Read-only memory reads. They give the same answers as the MCP tools. |
| `due [--days N] [--owner NAME] [--scope personal\|team\|all] [--limit N] [--json]` | Shows the due items of the markdown notes. It gives the same answer as `list_due`. See [`due-items.md`](due-items.md). |
| `note` | Saves a manual decision or note through the daemon. |
| `rate <id> useful\|wrong` | Marks a card. |
| `reject-link` | Rejects a wrong `supersedes` or `conflicts` link. |
| `mcp` | Serves MCP on stdin and stdout. |
| `export` | Exports the cards to an Obsidian folder. |
| `exchange` | Runs the card exchange with your other machines now. |
| `backfill-projects` | Links old sessions and cards to projects (stop the daemon first). |
| `install-autostart`, `uninstall-autostart` | Turns the start at logon on or off. |
| `doctor [--json] [--llm]` | Runs end-to-end checks, see section 13. |
| `bundle check [--json]` | Checks the settings bundle and prints its problems. Needs no daemon. |
| `version` | Prints the version and the edition (`edition: community`, or `edition: enterprise (<modules>)` in a build with modules). |

## 10. Interfaces

All three interfaces are separate programs. They use only the local API. They never open the database.

### Tray (`memortex-tray`)

- An icon that shows the state: blue works, yellow is paused or has a warning, red is stopped. The shape also changes per state.
- A tooltip with counters.
- A menu: a disabled first item with the daemon version and edition (`Daemon <version> · CE` or `· EE`; `Daemon: not available` without a connection), sync now, pause, open interface, logs, restart daemon, exit.

### Terminal UI (`memortex-tui`)

- Search with filters, a card list with scores, a card view with atoms and a source link.
- A `recent` feed by days.
- The daemon status, including the quality line and the config info (key `i`). The state line shows `v<version> CE` or `EE`.
- A "Marked wrong by feedback" notice on cards with negative feedback.

### Web panel (`memortex-panel`)

A local web interface on `127.0.0.1` (port 47822 by default). It uses Go templates and htmx. No Node and no CDN.

- The "Files and locations" block starts with a `daemon` line: the version and the edition (Community Edition (CE) or Enterprise Edition (EE)).
- Summary: progress by source, latest cards, quick search, spend for the day and month.
- Search with filters and scores, and a card page with a feedback form.
- A feed by days and projects.
- Sources, queue and cost.
- Settings (provider, model, budget, and others).
- Quality page `/quality`.
- Live updates from the daemon through SSE.
- A strict content security policy.

A graph view of cards and entities is **Planned**.

## 11. Local API

A REST and SSE server on `127.0.0.1` for the tray, the TUI and the panel.

- **Read:** `/status`, `/search`, `/cards`, `/cards/{id}`, `/graph`, `/sources`, `/projects`, `/queue`, `/costs`, `/settings`, `/quality`.
- **Control:** `PATCH /settings`, `POST /sync`, `/sync/pause`, `/sync/resume`, `/exchange`, `/shutdown`, `/feedback`, `/usage`, `/outcomes`, `/links/reject`, `/quality/rebuild`.
- **Events (`GET /events`):** `sync.started`, `sync.finished`, `segment.queued`, `card.created`, `budget.exhausted`, `format.warning`, `retention.warning`, `feedback.recorded`, `quality.built`.
- **Access:** a token in the `api.token` file (permissions `0600`) is required on each request. CORS is closed. The default port is 47821, and `0` turns the API off.
- **Safety:** the API opens a read-only database connection. Event texts are masked. An API failure never stops the daemon.

## 12. Export and exchange between machines

### Obsidian export

- One `.md` file per card, with frontmatter and `[[...]]` links to related cards and entities.
- The export is incremental: only changed notes are written.
- Run it with `memortex export` or set `[export] obsidian_dir` in the config.
- Text is masked before the write. The export never writes to the database.

### Card exchange (brain sync)

Two or more instances (for example a home PC and a Cloud PC) exchange cards through a shared folder, such as OneDrive.

- Each daemon writes only to its own instance folder and only reads the others.
- Cards have a `uid` and an `origin`. Only the author machine changes a card.
- Export and import filters: `sync.export_projects`, `sync.import_projects`, `sync.import_namespaces`.
- A deleted card becomes a tombstone file (kept for 30 days).
- No LLM is used. No duplicates are created.
- Triggers: at start, every 15 minutes, 30 seconds after a new card, and on request.
- Bad or partial files give a warning and never stop the run.

## 13. Diagnostics

| Feature | Status | Description |
|---|---|---|
| `status` | Ready | Shows the daemon, queue, budget, warnings, exchange state, MCP failures and quality. |
| Source warnings | Ready | `format`, `retention`, `root_missing` and `watch_failed`. |
| `doctor` | Ready | Real end-to-end checks with one line per check (OK, WARN, FAIL) and a fix hint. It checks the daemon, the database schema, the agent MCP entry, a real MCP handshake, a test write through the daemon, the session start hook, `cleanupPeriodDays`, and recent sessions. The `--llm` flag also checks the LLM provider. `--json` gives machine-readable output. Exit code 0 means no FAIL. The command never changes your configuration. |

## 14. Privacy and security

- All data stays on your machine. Only the LLM provider and the sources you connect get requests.
- The local API listens on `127.0.0.1` only and checks a token.
- Masking covers the database, the LLM input, the logs, the API events, the export and the exchange files.
- Only the daemon writes to the database.
- No cloud service and no account.

### Scope

Every item has a scope: `personal` or `team`. The default is `personal`.
User guide: [`team-scope.md`](team-scope.md).

| Feature | Status | Description |
|---|---|---|
| Scope | Ready | Each session, segment, card, entity and link is `personal` or `team`. Derived data takes the strictest scope of its sources. |
| Allowlist from a bundle | Ready | Only `sources.yaml` of a settings bundle can make a repository `team`. It matches the normalized `origin`. The repository that holds the bundle is `team` while the bundle is valid. |
| Fail closed | Ready | A missing or invalid bundle, a missing repository root or no `origin` give `personal`. The last valid list is not used. |
| Recompute without re-indexing | Ready | A change of the allowlist or of an `origin` changes scope in 5 minutes or less. |
| Scope history | Ready | Each scope change is logged: source, old scope, new scope, reason, time. |
| Scope in `status` and `search` | Ready | `status` shows the bundle state, the problems and the counts per scope. `search --scope` filters cards. |
| Scope in MCP, client profiles | Ready | `scope` argument on every data tool, `[mcp.profiles.<name>]` with a ceiling, `memortex mcp --profile`, and the tools `explain_scope` and `list_sources`. See [`team-scope.md`](team-scope.md#5-scope-in-mcp-and-client-profiles). |
| Team-only mode | Ready | `[instance] mode = "team-only"`: personal data never enters the database. See [`team-scope.md`](team-scope.md#6-team-only-mode). |

## 15. Installation and platforms

| System | Ways to install |
|---|---|
| Windows (amd64) | Scoop, or the PowerShell install script |
| macOS (arm64, preview) | Homebrew cask, or the install script. Binaries are not signed by Apple. |
| Linux (amd64) | The install script |

All binaries build with `CGO_ENABLED=0`. The one exception is the macOS tray, which needs CGO.
Details: [`installation.md`](installation.md) and [`mcp-setup.md`](mcp-setup.md).

## 16. Out of scope

- A cloud service and a shared server. A team contour through shared files is planned (section 17).
- Vector search, embeddings and RAG infrastructure.
- A shared live database or network access between machines.
- Replacing Obsidian or Notion as a note editor.
- A mobile app.

## 17. Planned

- More sources: git and Spec Kit, Gmail and Notion, Cursor.
- MCP over HTTP with a token.
- A graph view of cards and entities in the panel.
- Linux autostart and the macOS tray.
- Team contour (intent 0.4), the rest after the markdown source (feature 031): settings
  bundles with card prompt profiles and scope in MCP (features 032 and 034). Due items
  (feature 033) are built.
