# Research: Scope Isolation

**Feature**: [spec.md](spec.md) · **Date**: 2026-11-27

Facts about the current code that shaped the decisions:

- Migrations are embedded SQL files `internal/store/migrations/NNNN_*.sql`; `SchemaVersion = 7`.
  `TestMigrationMatchesDesignSchema` compares them with `docs/design/schema.sql`.
- `items` (sessions), `segments`, `entities`, `card_links` have no `namespace`; `cards` has it.
  `cards.item_id` links each card to one session; one card batch belongs to one item.
- No code reads git data today. `projects.repo_url` exists but nothing fills it.
- The collector reads the raw `cwd` but stores only a redacted copy in `items.meta_json`. It sees
  `file_path` of Read/Edit/Write tool calls but stores them only as rendered text and a count.
- Config is TOML (`go-toml/v2`) with `config.Error{Path, Line, Column, Msg}`. No hot reload; the
  profile collector reads its path on each sync instead. No direct YAML dependency.
- Periodic work runs as a `Runner` in `internal/app` (`qualityRunner`, `contradictRunner`), appended
  to `runnerGroup` in `app/run.go`.
- Every search path defaults to `namespace = 'personal'`. CLI `search` opens the database read-only
  and calls `search.New(st).Search`.

## R1. Where scope lives in the database

- **Decision**: A new column `scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal',
  'team'))` on `items`, `segments`, `cards`, `entities` and `card_links`. Migration `0008_scope.sql`
  adds the columns; SQLite fills `personal` for every existing row.
- **Rationale**: Clarification 2026-11-27 (scope is separate from `namespace`). A column per table
  keeps every read a simple filter and makes the "default personal" rule a database default, so any
  insert path that forgets scope is safe.
- **Alternatives considered**: (a) extend `namespace` — rejected in clarify; (b) compute scope at
  read time from joins — every reader would repeat the rules, and one missed join leaks data.

## R2. How scope is computed: facts at collect time, scope at recompute time

- **Decision**: The collector stores only **facts**: which repository holds the session working
  folder, which repositories hold the files the session touched, and whether a touched file was
  outside any repository. A single **scope recompute** in the daemon turns facts plus the allowlist
  into scope, in one writer transaction, and propagates it: repositories → items → segments → cards
  → entities → links.
- **Rationale**: One place implements the rules (FR-004, FR-013, FR-014), so collection and recompute
  can never disagree. The recompute needs no session file and no LLM (FR-020). It is idempotent: it
  computes the target state from facts, so an interrupted run is repaired by the next one (FR-021).
- **Safety rule**: New rows start `personal` (column default). Promotion to `team` happens only in
  the recompute. Demotion is immediate where it is cheap: a new `card_entities` row from a personal
  card makes the entity personal in the same transaction; a new link gets `team` only if both cards
  are `team`.
- **Latency**: The recompute runs every 2 minutes and on a wake signal after new items. New team
  sessions become `team` in 2 minutes or less, which is inside FR-019 (5 minutes) and NFR-02.
- **Alternatives considered**: compute scope in the collector at collect time — two code paths for
  the same rules, and the collector would need the allowlist state.

## R3. Reading the git origin

- **Decision**: A new leaf package `internal/gitrepo` (standard library only, no `git` binary):
  - `FindRoot(path)` walks up to the first folder with `.git` (a folder or a file).
  - A `.git` **file** has `gitdir: <path>`. If the gitdir has a `commondir` file (a worktree), the
    config is read from the common dir, so a worktree has the `origin` of its main repository. If not
    (a submodule, `.git/modules/<name>`), the config in that gitdir is used: the submodule's own
    `origin` (FR-011).
  - `Origin(root)` reads `config` with a small INI reader and returns `[remote "origin"] url`. Other
    remotes are ignored (FR-010). `include` and `url.<base>.insteadOf` are not followed.
  - `NormalizeOrigin(url)` returns `host/path` in lower case: removes the scheme, the user part, the
    port and a trailing `.git` or `/`; turns `git@host:owner/name` into `host/owner/name`.
  - A cache keyed by folder avoids repeated walks during one sync.
- **Rationale**: No external process, no PATH dependency, works the same on Windows, Linux and macOS,
  fast enough to check every known repository every 2 minutes. Test-first with fixture repositories
  in `testdata/` (plain folders with a `.git/config` file, a worktree `.git` file, a submodule).
- **Alternatives considered**: `git config --get remote.origin.url` through `exec` — needs git on
  PATH, slow per call, harder to test; `go-git` — a large dependency for one value (constitution VIII).

## R4. YAML for the bundle files

- **Decision**: Add `go.yaml.in/yaml/v3` (the maintained fork of `gopkg.in/yaml.v3` under the YAML
  organization; license MIT and Apache-2.0; pure Go). Decode into `yaml.Node` first, then into
  structs with `KnownFields(true)`.
- **Rationale**: FR-007 needs file, line and column. `yaml.Node` carries `Line` and `Column` for
  every key, so semantic errors (an unknown key, a wide pattern) point at the exact place. Syntax
  errors give the line from the parser; the column is reported as 1 when the parser gives none.
  Feature 032 adds more YAML files (profiles, card types), so a real parser pays off at once.
- **Alternatives considered**: a hand-written subset parser like `brainsync/frontmatter.go` — fine
  for flat keys, but lists and nested maps of 032 would grow it into a YAML parser;
  `go.yaml.in/yaml/v4` — still a release candidate; `gopkg.in/yaml.v3` — archived upstream.

## R5. Bundle and allowlist rules

- **Decision**: A new package `internal/bundle`:
  - `Load(path, folderMap)` reads `bundle.yaml` and `sources.yaml` only (FR-006) and returns a
    `Snapshot`: state (`none`, `ok`, `invalid`), problems with file, line and column, the valid repo
    patterns, the mapped folders, the rejected patterns, and the bundle folder.
  - A pattern is `host/seg/.../last`. `*` may appear only in the last segment and matches within one
    segment (`acme/*`, `acme/kb-*`). A pattern with fewer than 3 segments, or `*` outside the last
    segment, is rejected with a problem; the other patterns stay valid (FR-008).
  - `Match(origin)` compares the normalized origin with each pattern, whole path, case-insensitive.
  - Any problem in a whole file (missing, unreadable, bad YAML, unknown top-level key, wrong
    `version`) makes the snapshot `invalid`: every repository is `personal`, and the previous snapshot
    is not used (FR-017).
- **Rationale**: Pure functions on bytes and paths, so the rules are table-tested without a daemon.
- **Alternatives considered**: putting the rules in `config` — the bundle is a separate file set with
  its own life cycle (FR-088 layers in 032), so it gets its own package.

## R6. Bundle repository and folders

- **Decision**: The repository that holds the bundle folder (`gitrepo.FindRoot(bundlePath)`) is
  `team` with the reason `bundle repository`, with or without a pattern (FR-012), but only while the
  snapshot is `ok`. `folders` names are mapped through `[bundle.folders]` in the local config; a name
  without a mapping is a problem (warning) and is skipped (FR-009). No collector uses folders yet
  (feature 031).
- **Rationale**: An invalid bundle must not keep any `team` mark (fail closed).

## R7. Touched files

- **Decision**: The Claude Code collector collects the paths of `file_path` / `notebook_path` from
  Read, Edit, Write, MultiEdit and NotebookEdit calls, and `path` from Grep and Glob calls. A
  relative path is resolved against the session `cwd`. Each path maps to a repository root through
  `gitrepo.FindRoot` (cached). Bash commands are not parsed.
- **Rationale**: These are the calls that read or change files and that name a path in a structured
  field (spec assumption). Parsing shell commands is not reliable.

## R8. Existing history

- **Decision**: Sessions collected before the upgrade have no repository facts, so they stay
  `personal`. The migration does not try to guess them from the redacted `cwd` in `meta_json`,
  because the touched files of those sessions are unknown, and a guess can promote a session that
  touched personal files.
- **Rationale**: G-6 (a missed `team` mark is acceptable, a wrong one is not). New sessions in team
  repositories become `team` from the upgrade on. A later backfill can be a backlog item.

## R9. Scope change history and the log

- **Decision**: A new table `scope_changes(id, source_kind, source_key, old_scope, new_scope,
  reason, changed_at)`. `source_kind` is `repo` in this feature; `source_key` is the normalized
  origin, or the redacted root path when there is no origin. The recompute inserts one row per
  repository whose scope changes and writes the same fields to the log at `info` level (FR-022).
  A new repository starts as `personal`, so it gets a row only when its first scope is `team`.
- **Rationale**: The history survives log rotation and is ready for `explain_scope` (feature 034).

## R10. Status

- **Decision**: A new single-row table `scope_state(id = 1, bundle_state, message, problems_json,
  last_ok_read_at, checked_at)` that the recompute writes. `status` (CLI and `/status`) reads it plus
  card counts per scope and shows one `Scope:` line; the API gets an optional `Scope *ScopeStatus`
  block, like `Quality` and `Exchange`. With no bundle, the line is `Scope: no bundle · personal N`
  and there is no warning (SC-9).
- **Rationale**: `source_warnings` is tied to a source row and has a fixed kind list; the bundle is
  not a source. The quality and exchange features use the same state-table pattern.

## R11. Search filter

- **Decision**: `search.Query.Scope` and `store.CandidateQuery.Scope` (`""`/`all`, `personal`,
  `team`). A non-empty value adds `AND c.scope = ?` inside the `hits` CTE next to the namespace
  filter, before the BM25 limit. CLI `search` gets `--scope personal|team|all` (default `all`). The
  namespace default (`personal`) does not change. No new index: the filter applies to FTS hits joined
  by row id; the existing performance test gets a case with the scope filter (NFR-01).
- **Rationale**: FR-023, FR-024, FR-026. The API `/search` and MCP keep their behavior; the MCP
  parameter is feature 034.

## R12. Recompute trigger and interval

- **Decision**: `scopeRunner` in `internal/app` (pattern of `qualityRunner`): first run 10 seconds
  after start, then every 2 minutes, plus a wake after the collector stores new repository facts.
  Each run: read the bundle files (size and modification time plus content hash, to skip parsing when
  nothing changed), read `origin` of every known repository, compute the target scope of each
  repository, and call one store method that applies changes and propagates in one transaction. When
  no repository scope changed and no new items arrived, the propagation is skipped.
- **Rationale**: Polling every 2 minutes meets FR-019 for both kinds of change (`sources.yaml` and
  `.git/config`) without a file watcher on every repository.
- **Alternatives considered**: `fsnotify` on `sources.yaml` and every `.git/config` — many watches,
  platform limits, and still a poll for missed events.

## R13. Cards from other paths

- **Decision**: Notes, outcomes, profile cards and imported exchange cards keep the column default
  `personal` (FR-016). Their items are not session items, so the recompute never promotes them: only
  items of the Claude Code source with repository facts can become `team`.
- **Rationale**: No change in those insert paths; a test asserts the scope of each.
