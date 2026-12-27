---

description: "Task list for feature 031: markdown source"
---

# Tasks: Markdown Source

**Input**: Design documents from `/specs/031-markdown-source/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (segmentation, parsers, the
segment diff, ranking, scope rules). Red tests come with a compiling API stub (project memory
"test-first stub pattern"): stub bodies return "not implemented", and only the fields that the red
tests use are added.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US5)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.
All stored and printed text, frontmatter values and paths pass `internal/redact` (constitution II).
The new package `internal/collector/markdown` is inside the existing `collector` component
(`mayDependOn: [store, redact]`); it must not import `gitrepo`, `bundle` or `config` (research R1).

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: the spec follow-up, the package skeleton and the fixtures.

- [x] T001 Check that `specs/031-markdown-source/spec.md` FR-003 lists the card exchange folder (`sync.dir`, feature 020) and that FR-027 says a file move writes a log line and no `scope_changes` row (analyze fixes of 2026-11-28). If the spec changed after that date, stop and ask the user.
- [x] T002 [P] Create `internal/collector/markdown/doc.go` with the package comment (a markdown and text file collector; rules in research R5–R16) so `go-arch-lint check` sees the package inside the `collector` component.
- [x] T003 [P] Create the fixtures in `internal/collector/markdown/testdata/`: `basic/` (`a.md`, `b.txt`, `c.pdf`, `img.png`, `code.go`, `drafts/d.md`, `x.tmp.md`, `dot-git/config.md` that the test helper renames to `.git`), `large/big.md` (more than 8,000 characters, text before the first heading, three `##` sections, one `##` line inside a fenced code block, one `###` heading), `large/noheadings.md` (more than 8,000 characters, no `##`), `large/hugesection.md` (one `##` section above 8,000 characters), `frontmatter/` (`full.md` with `title`, `tags` as a list, `owner`, `status`, `next_action_date`; `tags-string.md` with `tags: a, b`; `none.md`; `broken.md` with invalid YAML on line 3; `unclosed.md`; `only-fm.md` with frontmatter and no body; `secret.md` with a token in a frontmatter value), `bad/` (`bin.md` with NUL bytes, `latin1.md` not valid UTF-8, `empty.md`, `spaces.txt`), `format/` (`bom.md`, `crlf.md`, `mixed.md`), `secrets/` (a token in the body, and a file whose name holds a token-like string). Add a helper `copyFixture(t, name) string` in `internal/collector/markdown/fixture_test.go` that copies a fixture folder to `t.TempDir()` and renames `dot-git` to `.git`.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: schema version 9, the config keys, the store document API and the pack rule. Every
user story needs them.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T004 Write red tests in `internal/store/markdown_schema_test.go` for migration 0009 (pattern of `scope_schema_test.go`): `SchemaVersion` is 9; `items` has `stale_at TEXT NULL` and `folder_id INTEGER NULL REFERENCES scope_folders(id) ON DELETE SET NULL`; `source_files` has `file_hash TEXT NULL`; table `scope_folders` has the columns of data-model.md with `source_id INTEGER NOT NULL UNIQUE REFERENCES sources(id) ON DELETE CASCADE` and `scope ... CHECK (scope IN ('personal', 'team'))`; `scope_changes.source_kind` accepts `'repo'` and `'folder'` and rejects `'file'`; indexes `idx_scope_changes_time`, `idx_items_stale` and `idx_source_files_hash` exist; settings `search.stale_pct = '30'`, `markdown.max_segment_chars = '8000'`, `markdown.max_file_bytes = '1048576'` exist; a version 8 database with items, cards and `scope_changes` rows migrates without data loss, every old row keeps its values, and no item becomes stale.
- [x] T005 Add `internal/store/migrations/0009_markdown.sql` (header "Forward-only"; the `scope_changes` table rebuild of data-model.md copies all rows) and set `SchemaVersion = 9` in `internal/store/store.go` until T004 passes. Update the tests that assert version 8 (`collector_test.go`, `contradiction_test.go`, `quality_schema_test.go`, `scope_schema_test.go`), add 0009 to `TestMigrationMatchesDesignSchema` in `internal/store/schema_test.go`, and write the same schema to `docs/design/schema.sql` (version 9; `sources.kind` comment lists `markdown`; `items.kind` comment lists `file`).
- [x] T006 [P] Write red tests in `internal/config/markdown_test.go` and extend `internal/config/template_test.go` for contracts/config-markdown.md: `[markdown] max_segment_chars` (default 8000, "Allowed: 1000..12000") and `max_file_bytes` (default 1048576, "Allowed: 1024..16777216"), an out-of-range value gives an error with the key position and the default is used; `[[markdown.sources]]` with `path` (required; absolute after `~`, `%VAR%` and `$VAR` expansion; not inside the data folder), `name` ("use a-z, 0-9, - and _"; default the last folder name), `namespace` ("must be personal or work"; default `personal`), `exclude` (a list of strings); a duplicate path (cleaned, case ignored on Windows) or a duplicate name disables the second entry with an error that names both indexes; each error has `<file>:<line>:<column>` like other config errors; a broken entry does not stop the other entries.
- [x] T007 Implement the keys in `internal/config/config.go` (`rawMarkdown`, `Config.MarkdownSources []MarkdownSource{Name, Path, Namespace, Exclude}`, `Config.MarkdownMaxSegmentChars`, `Config.MarkdownMaxFileBytes`, `Config.MarkdownProblems`) and add the commented block of contracts/config-markdown.md to `internal/config/template.toml` until T006, `TestTemplateKeysMatchStructs` and `TestTemplateEqualsDefaults` pass. Glob syntax is not checked here; the collector checks it (T016).
- [x] T008 [P] Write red tests in `internal/store/docs_test.go` with an API stub in `internal/store/docs.go` (`DocUpdate{SourceID, ExternalID, Path, Title, MetaJSON, OccurredAt, File SourceFile, RepoRoot, Origin, Parts []DocPart{Text, Heading, Part, Parts}}`, `DocUpdateResult{ItemID, ExternalID, Created, Kept, Added, Deleted, CardsDeleted}`, `ApplyDocUpdate(ctx, DocUpdate) (DocUpdateResult, error)`). Add `Item.StaleAt *time.Time`, `SourceFile.FileHash string` and the item kind `file` in `internal/store/items.go` and `internal/store/sources.go`. Cases: an update with an empty `ExternalID` gets `md:` + a new uid from the store uid generator (`s.newUID`, `internal/store/identity.go`) and returns it in `DocUpdateResult.ExternalID`; the first update makes an item `kind = 'file'`, a source file with `file_hash`, and one `pending` segment per part with `kind = 'doc'`, `content_hash = sha256(text)` and `stats_json` `{"heading","part","parts"}`; a second update with the same parts keeps every segment (same ids, same status) and adds nothing; an update that changes one of three parts keeps two segments, deletes one, deletes the cards with the batch of the deleted segment (and their FTS rows), and inserts one `pending` segment with `seq` = highest used `seq` + 1; an update clears `stale_at`; `RepoRoot` sets `items.repo_id` through `upsertScopeRepoTx`; a failure in any step rolls back all of it; an empty part list deletes all segments and their cards; a part of only spaces is rejected with `ErrInvalidSegment`.
- [x] T009 Implement `ApplyDocUpdate` in `internal/store/docs.go` until T008 passes: one writer transaction (research R10); reuse `upsertItemTx`, `insertSegmentTx` and `upsertFileTx`; read `file_hash` in `ListSourceFiles` and write it in `upsertFileTx` (NULL for other source kinds, so Claude Code tests do not change).
- [x] T010 [P] Write a red test in `internal/queue/pack_test.go`: `Pack` returns only the first segment when it has `kind = 'doc'`, also when the next pending segments of the same item are small; `dialog` and `run` packing does not change (existing cases still pass).
- [x] T011 Implement the doc rule in `internal/queue/pack.go` until T010 passes (research R11). `carder.PromptVersion` stays 1.

**Checkpoint**: the store can hold documents, the config can name sources, and the carder makes one
batch per doc segment.

---

## Phase 3: User Story 1 - Notes in a folder become searchable cards (Priority: P1) 🎯 MVP

**Goal**: a configured folder or repository is walked, its `*.md` and `*.txt` files become segments,
and the agent finds their cards with the file path.

**Independent Test**: configure one folder with a few files, start the daemon, wait for the first
pass, and search for words from each file (quickstart scenarios 1 and 2).

### Tests for User Story 1

- [x] T012 [P] [US1] Write red tests in `internal/collector/markdown/split_test.go` with an API stub in `internal/collector/markdown/split.go` (`Split(body string, threshold int) []Part`, `Part{Heading, Text string; Index, Count int}`). Use `large/` and `format/` fixtures. Cases (research R6): a body of up to `threshold` runes is one part; `big.md` gives the text before the first heading plus three sections; a `##` line inside a fenced block (three backticks or `~~~`) is not a split point; `#` and `###` are not split points; `noheadings.md` splits at blank lines into parts of at most `threshold` runes; `hugesection.md` splits the section at blank lines; one paragraph above the threshold is cut at the last space; a BOM is removed; CRLF and mixed line ends become `\n`; blank parts are dropped; the result is the same on Windows and Linux.
- [x] T013 [P] [US1] Write red tests in `internal/collector/markdown/glob_test.go` with an API stub in `internal/collector/markdown/glob.go` (`CompileGlobs(patterns []string, foldCase bool) (Globs, []GlobProblem)`, `(Globs) Match(rel string, isDir bool) bool`). Cases from contracts/config-markdown.md "Glob syntax": `*` does not cross `/`; `**` matches zero or more segments (`drafts/**` matches `drafts/a.md` and `drafts/x/y.md`); a pattern ending in `/` or `/**` matches the folder; a pattern without `/` matches the file name at any depth (`*.tmp.md`); `?` and `[abc]` work; case is ignored when `foldCase` is true; a bad pattern (`[a`) gives a `GlobProblem` with its index and is dropped while the others work.
- [x] T014 [P] [US1] Write red tests in `internal/collector/markdown/walk_test.go` with an API stub in `internal/collector/markdown/walk.go` (`Walk(ctx, root string, rules Rules) ([]Candidate, error)`, `Rules{Exclude Globs; SkipRoots []string; OtherSources []string; Mask func(string) string}`, `Candidate{Rel, Masked string; Size int64; MTime time.Time; Conflict bool}`). Use `basic/`. Cases (research R5): only `.md` and `.txt` in any case (`A.MD`) are returned; every `.git` folder is skipped; a folder in `SkipRoots` (the bundle, the Obsidian export and the exchange folders) is skipped at any depth; a path inside an `OtherSources` root is skipped (FR-006); exclude globs apply to slash paths relative to the root; a symbolic link to a file or folder is skipped without an error (create it in the test; skip the case when the OS refuses); `Rel` uses `/` on Windows; the result is sorted by `Rel`; each `Candidate` has `Masked` (the `Rel` after `redact.Default()`, research R5, masked compare) and the compare with stored paths uses `Masked`; when two files mask to the same text, the second candidate has `Conflict = true`.
- [x] T015 [P] [US1] Write red tests in `internal/collector/markdown/collector_test.go` with an API stub in `internal/collector/markdown/collector.go` (`Options{SourceID, Root, Config, Store, Redactor, Repos RepoProbe, SkipRoots, OtherSources, Clock, Logger}`, `New(Options) (*Collector, error)`, `(c) Sync(ctx, mode SyncMode) (SyncResult, error)`, `SyncResult{ItemsSeen, ItemsNew, ItemsUpdated, SegmentsNew, SegmentsSkipped, ParseErrors int}`) and a stub `RepoProbe` interface in `internal/collector/markdown/probe.go` (`Root(path string) (root, origin string, ok bool)`). Use a real store from `storetest` and the `basic/` and `large/` fixtures. Cases: a first `SyncFull` makes one item per kept file with `url` = relative slash path and `title` = first `#` heading or the file name, and one `pending` `doc` segment per part whose text starts with `File: <path>` (and `Section: <heading>` for a section); `c.pdf`, `drafts/d.md` (with `exclude = ["drafts/**"]`), `x.tmp.md` and `.git/config.md` make no item; `items.external_id` starts with `md:`; `items.occurred_at` is the file mtime; the fake probe root sets `items.repo_id`; the threshold comes from `Config.MaxSegmentChars`.

### Implementation for User Story 1

- [x] T016 [P] [US1] Implement `internal/collector/markdown/split.go` and `internal/collector/markdown/glob.go` until T012 and T013 pass, with `internal/collector/markdown/config.go` (`ParseConfig(configJSON string) (Config, error)` for `{"root","exclude"}` and the two limits; defaults 8000 and 1048576).
- [x] T017 [US1] Implement `internal/collector/markdown/walk.go` until T014 passes (`filepath.WalkDir`; `os.Lstat` check for links and junctions on Windows; case-insensitive `SkipRoots` and `OtherSources` compare on Windows, as `sameRoot` in `internal/app/scope.go`).
- [x] T018 [US1] Implement `Collector.Sync` for new files in `internal/collector/markdown/collector.go` until T015 passes: walk; read each new file; mask the whole body once with the redactor; mask the relative path and the title; split; call `store.ApplyDocUpdate` with an empty `ExternalID` for a new file (the store makes the `md:` id, T008) and the stored id for a known file; fill `SyncResult`; never log file text.
- [x] T019 [US1] Write red tests in `internal/app/markdown_test.go` with an API stub in `internal/app/markdown.go` (`syncMarkdownSources(ctx, st, cfg) error`, `markdownFactory(...) scheduler.Factory`, `markdownJob.Run`): one `sources` row per config entry with `kind = 'markdown'`, `name = 'markdown:<name>'`, `config_json` `{"root","exclude"}`, `namespace` from the entry and `sync_interval_s = 120`; a second start with the same config changes nothing; the job runs `SyncFull` on a timer trigger; `SkipRoots` holds `cfg.BundlePath`, `export.obsidian_dir` and `sync.dir` when set; `OtherSources` holds the roots of the other entries; no config entry means no source row and no job (SC-009).
- [x] T020 [US1] Implement `internal/app/markdown.go` until T019 passes and register the `markdown` kind in `internal/app/collectors.go` (`registerCollectors`) and `internal/app/run.go`, with the repository probe of `internal/app/repoprobe.go` as `RepoProbe`.
- [x] T021 [P] [US1] Write red tests in `internal/search/markdown_fields_test.go` and `internal/mcpserver/markdown_test.go`: a search result of a markdown card has `Path` (the item `url`) and `Section` (the `heading` of the first segment of its batch); other cards have empty fields; MCP `search` items and `get_card` carry `path`, `section` and `source` (`markdown:<name>`) as in contracts/status-search-mcp.md; the CLI line ends with `— <name>:<path>#<section>`.
- [x] T022 [US1] Add `Path`, `Section`, `SourceName` to the candidates in `internal/store/candidates.go`, to `search.Result` in `internal/search/search.go`, to the card view in `internal/store/mcpread.go` and `internal/store/apiread.go`, to `internal/apiproto/types.go`, to the MCP tools in `internal/mcpserver/`, to `/cards/{id}` in `internal/api/handlers_read.go`, and to the CLI output in `internal/app/search.go` and the `card` command, until T021 passes. Keep the top-8 search in 100 ms or less on 10,000 cards (existing performance test).

**Checkpoint**: User Story 1 works on its own: a new folder becomes searchable cards with paths.

---

## Phase 4: User Story 2 - Changes arrive without waste (Priority: P1)

**Goal**: edits, `git pull`, moves and deletes are found by events and by the full check; unchanged
text spends no LLM call; moves keep cards; deleted files leave stale cards.

**Independent Test**: index a folder, then add, change, touch, move and delete files; count the LLM
calls and check the cards after each step (quickstart scenarios 3 and 4).

### Tests for User Story 2

- [x] T023 [P] [US2] Write red tests in `internal/store/docs_move_test.go` with an API stub in `internal/store/docs.go` (`MoveDoc(ctx, itemID, newSourceID int64, newPath, repoRoot, origin string) error`, `MarkDocsStale(ctx, sourceID int64, paths []string, at time.Time) (int, error)`, `FindDocByHash(ctx, fileHash string) (DocRef, bool, error)`, `DisableMarkdownSource(ctx, sourceID int64, at time.Time) error`): `MoveDoc` keeps the item id, the segments and the cards, changes `source_files.path` and `items.url`, and moves the item to another source when `newSourceID` differs; a move between sources sets `items.folder_id` to the `scope_folders` row of the new source; `repoRoot` sets `items.repo_id` and an empty `repoRoot` sets it to NULL; a move writes no `scope_changes` row; `MarkDocsStale` sets `source_files.state = 'gone'` and `items.stale_at`, and keeps every card; `FindDocByHash` finds a gone file or a stale item by `file_hash` and prefers the same file name, then the oldest; `MoveDoc` on a stale item clears `stale_at` (revive); `DisableMarkdownSource` sets `enabled = 0`, marks all its files gone and all its items stale.
- [x] T024 [P] [US2] Write red tests in `internal/collector/markdown/incremental_test.go` (real store, fake clock, a counting fake for `ApplyDocUpdate` calls through the store): a second `SyncFull` with no change reads no file (size and mtime equal) and calls no update; a new mtime with the same bytes updates only `size`/`mtime` (no parse, no new segment); a changed section of `big.md` keeps the other segments and adds one; a file moved to a subfolder, or to another source of the same test, calls `MoveDoc`, not `ApplyDocUpdate`; a deleted file gets `MarkDocsStale`; a deleted file that comes back with the same bytes is revived with the same item id; a rename plus a text change gives one stale item and one new item; two copies of one file keep two items, and deleting one makes only that item stale; `SyncDirty` with a list of paths reads only those paths plus the move check; a file from `secrets/` whose name holds a token-like string is not read again, not moved and not marked stale on a second `SyncFull` with no change (masked compare, research R5, masked compare); a move logs `markdown file moved` with the masked path and the two source names.
- [x] T025 [P] [US2] Write red tests in `internal/collector/markdown/watcher_test.go` with an API stub in `internal/collector/markdown/watcher.go` (`NewWatcher(root string, rules Rules, onDirty func(paths []string), opts ...WatcherOption) (*Watcher, error)`, `(w) Run(ctx) error`, `WithDebounce(d time.Duration)`): a file write calls `onDirty` once after the debounce, also after five writes in a row; a new subfolder is watched and a file created in it is reported; excluded paths and `.git` are not reported; `ErrEventOverflow` or a watcher error is returned through a callback so the caller can raise `watch_failed`; `Run` returns when `ctx` ends. Use real temp folders; give the test a 5 s timeout.
- [x] T026 [P] [US2] Write red tests in `internal/search/stale_test.go`: a stale card scores `search.stale_pct / 100` (default 0.30) of the same active card; a stale card is returned when it is the only match; `Query.ExcludeStale` drops stale cards before the limit; `Result.StaleSince` is set for stale cards only; MCP `search` with `include_stale: false` drops them and the default keeps them; CLI `search --no-stale` drops them and a stale line starts with `[stale <date>]` (contracts/status-search-mcp.md).
- [x] T027 [P] [US2] Write a red test in `internal/app/markdown_lifecycle_test.go`: a config entry removed between two daemon starts calls `DisableMarkdownSource` (its cards stay and are stale, FR-021); files changed while the daemon was stopped are found by the first `SyncFull` after the start with the same results as live events (FR-020); with the fake provider, a second pass over 1,000 unchanged files makes 0 LLM calls (SC-002) and a move of 100 files makes 0 LLM calls and keeps 100% of the cards (SC-003); with a fake clock, a file added to the folder (as after `git pull`) is found by the next full check, carded by the fake provider and returned by search within 5 simulated minutes (SC-001).

### Implementation for User Story 2

- [x] T028 [US2] Implement `MoveDoc`, `MarkDocsStale`, `FindDocByHash` and `DisableMarkdownSource` in `internal/store/docs.go` until T023 passes (one transaction each; research R12).
- [x] T029 [US2] Implement change detection in `internal/collector/markdown/collector.go` until T024 passes: compare the masked path (`Candidate.Masked`), `size` and `mtime` with `ListSourceFiles`; hash the raw bytes into `file_hash = "sha256:<hex>"`; equal hash → update only `size`/`mtime` through `UpsertSourceFile`; build the new, gone and changed sets; match moves and revives by hash before stale marks (research R9, R12); `SyncDirty` takes the dirty paths given by the job.
- [x] T030 [US2] Implement `internal/collector/markdown/watcher.go` until T025 passes (`fsnotify` on the root and each non-excluded subfolder; 2 s debounce per path; add new folders on `Create`; research R8).
- [x] T031 [US2] Implement the stale join and factor in `internal/store/candidates.go`, `internal/search/rank.go` and `internal/search/search.go` (`Query.ExcludeStale`, `Result.StaleSince`, setting `search.stale_pct`), the MCP `include_stale` input and `stale_since` output in `internal/mcpserver/`, the API and card view field in `internal/api/handlers_read.go` and `internal/apiproto/types.go`, and the CLI `--no-stale` flag and `[stale <date>]` prefix in `internal/app/search.go` and `internal/app/cli.go`, until T026 passes.
- [x] T032 [US2] Start one markdown watcher per enabled markdown source in `internal/app/markdown.go` (pattern of `startClaudeCodeWatchers`): the watcher calls `sched.TriggerWith(id, scheduler.TriggerWatcher)` with the dirty paths kept in the shared collector; a watcher error raises the source warning `watch_failed` and the 120 s full check keeps working; call `DisableMarkdownSource` for source rows without a config entry at start; stop the watchers before the store closes in `internal/app/run.go`. Make T027 pass.

**Checkpoint**: User Stories 1 and 2 work: the source stays current by itself and spends no LLM call
on unchanged text.

---

## Phase 5: User Story 3 - Frontmatter fields without an LLM (Priority: P2)

**Goal**: YAML frontmatter is parsed without an LLM, stored on the item, shown with the card, and kept
out of the LLM text.

**Independent Test**: index files with valid, missing and broken frontmatter; check the card fields
and the warnings.

### Tests for User Story 3

- [x] T033 [P] [US3] Write red tests in `internal/collector/markdown/frontmatter_test.go` with an API stub in `internal/collector/markdown/frontmatter.go` (`SplitFrontmatter(raw string) (fm map[string]any, body string, problem *Problem)`, `Problem{Line, Column int; Message string}`). Use `frontmatter/`. Cases (research R7): `full.md` gives all five keys with YAML types kept (list for `tags`, text for the date) and a body without the block; a closing `...` works; `none.md` gives a nil map and the full body; `broken.md` gives a problem on line 3 with a column (column 1 when the parser gives none) and the full body after the block; `unclosed.md` gives a problem and treats the whole file as body; a block above 64 KB is a problem; a BOM before `---` is allowed; `only-fm.md` gives a map and an empty body.
- [x] T034 [P] [US3] Write red tests in `internal/collector/markdown/frontmatter_sync_test.go` (real store): the item `title` is the frontmatter `title`; `items.meta_json` holds `{"frontmatter": {...}}`; `json_extract(meta_json, '$.frontmatter.next_action_date')` returns the date text (for feature 033); the segment text has no frontmatter; `secret.md` stores the masked value only; `broken.md` stores the body, no `frontmatter` key, `{"frontmatter_error": "3:<col>"}`, adds 1 to `ParseErrors` and raises the warning `md_frontmatter` with `<path>:3:<col>`; `only-fm.md` makes an item with no segment; `empty.md` and `spaces.txt` make no item and no error (FR-034).
- [x] T035 [P] [US3] Write a red test in `internal/store/cardresult_tags_test.go`: `ApplyCardResult` for a batch of a `file` item whose `meta_json` has `frontmatter.tags` (a list or a comma string) adds each tag to the card `keywords` once; cards of other item kinds do not change; the card view and MCP `get_card` return `frontmatter` with masked values.

### Implementation for User Story 3

- [x] T036 [US3] Implement `internal/collector/markdown/frontmatter.go` until T033 passes (`yaml.v3` into a `yaml.Node`, then into `map[string]any`; positions from the node or the error).
- [x] T037 [US3] Use the frontmatter in `internal/collector/markdown/collector.go` until T034 passes: mask every key and string value (also inside lists and maps), set the title, write `meta_json`, raise or clear `md_frontmatter`.
- [x] T038 [US3] Add the tags rule to `internal/store/cardresult.go` and the `frontmatter` field to the card view (`internal/store/mcpread.go`, `internal/store/apiread.go`, `internal/apiproto/types.go`, `internal/mcpserver/`, `internal/app/cli.go` `card` command) until T035 passes.

**Checkpoint**: frontmatter fields are on the cards with 0 LLM calls (SC-008).

---

## Phase 6: User Story 4 - Team knowledge gets the right scope (Priority: P2)

**Goal**: markdown cards get `team` only through the allowlist of feature 030 (repository origin or
folder mapping); everything else is `personal`.

**Independent Test**: configure an allowlisted repository, an allowlisted folder and a personal folder
with shared words; team-level searches return 0 personal cards (quickstart scenario 5).

### Tests for User Story 4

- [x] T039 [P] [US4] Write red tests in `internal/store/scope_folder_test.go` with an API stub in `internal/store/scope.go` (`UpsertScopeFolder(ctx, sourceID int64, root string) (int64, error)`, `ListScopeFolders(ctx) ([]ScopeFolder, error)`, `ScopeInput.Folders []ScopeTarget`). Cases (research R14, data-model.md "Scope"): `ApplyDocUpdate` sets `items.folder_id` to the folder of its source; an item of a `markdown` source is `team` when its folder is `team` or its repository is `team`, else `personal`; segments and cards copy the item; entities and links follow the existing rules; Claude Code item rules do not change (all 030 scope tests still pass); a folder scope change writes one `scope_changes` row with `source_kind = 'folder'` and the folder root as `source_key`; a second `ApplyScope` with the same input changes nothing.
- [x] T040 [P] [US4] Write red tests in `internal/app/scope_folder_test.go`: `computeScope` gives a folder `team` with the reason `folder <name>` when the source root equals or is inside the mapped path of an allowlisted `folders` name (case ignored on Windows); `personal` with `no match` otherwise; `personal` for a missing or invalid bundle (fail closed); a scope change of a folder is logged as `source_kind=folder`; a moved file from a team source to a personal source becomes `personal` after the next recompute, and the move adds no `scope_changes` row (FR-027).
- [x] T041 [P] [US4] Write a control-set test in `internal/app/markdown_scope_controlset_test.go`: one allowlisted repository source (fixture origin), one allowlisted folder source, one personal folder source, all with shared words; after sync and recompute, `search --scope team` returns 0 personal cards and finds both team files (SC-006, intent SC-8); an allowlist change makes the cards of the folder `team` with 0 LLM calls and no file read (FR-028).

### Implementation for User Story 4

- [x] T042 [US4] Implement `UpsertScopeFolder`, `ListScopeFolders`, the folder targets in `ApplyScope`, and the markdown branch of `itemScopeExpr` in `internal/store/scope.go`; set `folder_id` in `ApplyDocUpdate` (`internal/store/docs.go`) until T039 passes.
- [x] T043 [US4] Add folder targets to `computeScope` and the scope runner in `internal/app/scope.go` and upsert one `scope_folders` row per markdown source in `internal/app/markdown.go`; wake the scope runner after a sync with a new repository fact, until T040 and T041 pass.

**Checkpoint**: team and personal markdown cards are split by the allowlist only.

---

## Phase 7: User Story 5 - Broken input does not stop the daemon (Priority: P3)

**Goal**: bad files are skipped with counters and warnings; `status` shows per-source state.

**Independent Test**: put binary, wrongly encoded, oversized and unreadable files next to normal files;
the daemon keeps running and `status` shows the counters (quickstart scenario 6).

### Tests for User Story 5

- [x] T044 [P] [US5] Write red tests in `internal/collector/markdown/badinput_test.go`: `bin.md` and `latin1.md` give no item, add 1 to `ParseErrors` each, and raise `md_not_text`; a file above `max_file_bytes` adds 1 to `SegmentsSkipped` and raises `md_too_large`; a read error (a test hook for the file opener) raises `md_read_failed`, keeps the old `size`/`mtime` and is read again on the next pass; a missing root raises `root_missing` and returns no error; a candidate with `Conflict = true` makes no item and raises `md_read_failed` with the reason "path conflict after masking"; the other files are indexed in every case; warnings and log lines hold only the masked relative path and the error class, never file text (FR-030…FR-033, NFR-06).
- [x] T045 [P] [US5] Write red tests in `internal/app/status_markdown_test.go` and `internal/api/status_markdown_test.go`: with markdown sources, `status` prints the "Markdown sources" block of contracts/status-search-mcp.md (name, masked root, scope, files, skipped, errors, stale, checked time, then the warnings); without markdown sources there is no block (SC-009); `/status` has `markdown` with the fields of the contract; a removed source is not listed.

### Implementation for User Story 5

- [x] T046 [US5] Implement the checks and warnings in `internal/collector/markdown/collector.go` until T044 passes (UTF-8 check and NUL check in the first 8 KB; size limit before the read; raise and clear the four `md_*` kinds and `root_missing` per pass; research R16).
- [x] T047 [US5] Add `DocCounters(ctx, sourceID)` in `internal/store/docs.go`, `Status.Markdown []MarkdownSourceStatus` in `internal/apiproto/types.go`, the block in `internal/app/status.go` and the field in `internal/app/api.go`, until T045 passes.

**Checkpoint**: all user stories work on their own.

---

## Phase 8: Polish & Cross-Cutting Concerns

**Purpose**: speed, secrets, docs and the full check.

- [x] T048 [P] Add a performance test in `internal/collector/markdown/perf_test.go`: a full check of 10,000 unchanged files in 2 s or less, with 0 file reads (research R17); the heap growth of one watcher on 2,000 folders stays below 10 MB (`runtime.ReadMemStats` before and after; skip with `-short`); and a stale case in the existing search performance test in `internal/search/` (top 8 in 100 ms or less on 10,000 cards with 10% stale cards; NFR-01). Use `perfslack` for the time limit.
- [x] T049 [P] Add a secrets control-set test in `internal/app/markdown_secrets_test.go`: tokens of every supported type in body text, frontmatter values and file names never reach `items`, `segments`, `cards`, `source_files`, `source_warnings`, the log, `status`, the fake LLM request or the Obsidian export unmasked (SC-005, constitution II).
- [x] T050 [P] Update `docs/design/architecture.md` (the markdown source, `docs.go`, the watcher, stale cards), `docs/prd.md` (FR-01 names schema version 9; a changelog line), and `docs/features.md` (a "Markdown source" row as Ready; FR-85 done).
- [x] T051 [P] Add a short user guide `docs/markdown-source.md`: the config keys with one example (contracts/config-markdown.md), the always-excluded folders, what stale means, the frontmatter fields, what `status` shows, and how scope works with feature 030. Link it from `docs/features.md`.
- [x] T052 Run the manual scenarios 1–7 of `specs/031-markdown-source/quickstart.md` on Windows and write the results to `specs/031-markdown-source/checklists/manual-check.md`.
- [x] T053 Run `mise run check`; fix every finding without disabling a rule. Run `mise exec -- go test -p 2 -cover ./internal/collector/... ./internal/search/... ./internal/queue/... ./internal/redact/...` and make sure that each package is at 80% of lines or more and not lower than on `main` (constitution VI). Then run `graphify update .`.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies. T001 needs the user's answer only if the spec changed.
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories.
- **US1 (Phase 3)**: depends on Foundational. MVP.
- **US2 (Phase 4)**: depends on US1 (the collector and the app wiring).
- **US3 (Phase 5)**: depends on US1; independent of US2.
- **US4 (Phase 6)**: depends on US1 and on feature 030 (merged); independent of US2 and US3.
- **US5 (Phase 7)**: depends on US1; the stale count in `status` uses US2 data but shows 0 without it.
- **Polish (Phase 8)**: depends on all user stories.

### Within Each Phase

- Red tests (with a stub) before the implementation of the same file.
- Store before collector; collector before app wiring; app wiring before status and CLI output.
- T005 before every other store task (schema version 9).
- T009 before T018 (the collector writes through `ApplyDocUpdate`).
- T011 before any end-to-end test that runs the carder (T027, T041).

### Parallel Opportunities

- Phase 1: T002 and T003.
- Phase 2: T006, T008 and T010 (different packages), after T005 for T008.
- US1: T012, T013, T014, T015 (tests); T016 with T019; T021 after T018.
- US2: T023, T024, T025, T026, T027 (tests).
- US3, US4 and US5 can run in parallel after US1 if more than one person works on them.

---

## Parallel Example: User Story 1

```text
Task: "T012 [US1] split tests in internal/collector/markdown/split_test.go"
Task: "T013 [US1] glob tests in internal/collector/markdown/glob_test.go"
Task: "T014 [US1] walk tests in internal/collector/markdown/walk_test.go"
Task: "T015 [US1] collector tests in internal/collector/markdown/collector_test.go"
```

---

## Implementation Strategy

### MVP First (User Story 1)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate quickstart scenarios 1 and 2.

### Incremental Delivery

1. Setup + Foundational → schema 9, config, store API.
2. US1 → folders become searchable (MVP).
3. US2 → incremental, moves, stale cards; SC-001…SC-004.
4. US3 → frontmatter; feature 033 can start after this.
5. US4 → team scope; SC-006.
6. US5 → bad input and status; SC-007.
7. Polish → speed, secrets, docs, full check.

---

## Notes

- [P] tasks = different files, no dependencies on incomplete tasks.
- Commit after each task (Conventional Commits, lower-case scopes).
- Run Go tests with `-p 2` (low memory); re-check a failing speed test with `-p 1` before you treat
  it as a regression (project memory).
- Stop at any checkpoint to validate the story on its own.
