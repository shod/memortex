# Research: Markdown Source

Feature: [spec.md](spec.md). Each entry: decision, rationale, alternatives considered.

## R1. One collector package, no new architecture component

- **Decision**: A new package `internal/collector/markdown`. It belongs to the existing `collector`
  component (`internal/collector/**`, `mayDependOn: [store, redact]`). Git facts come through a small
  `RepoProbe` interface, as in `internal/collector/claudecode`; `internal/app` wires the real probe
  (`internal/app/repoprobe.go`).
- **Rationale**: The layer rules already allow it. The collector stays free of `gitrepo` and of
  `bundle`, so it is table-tested without a repository on disk.
- **Alternatives**: A new component `markdown` — rejected: it adds a human approval step for no gain.
  A direct import of `gitrepo` — rejected: `collector` may not depend on it.

## R2. No new third-party module

- **Decision**: File events use `github.com/fsnotify/fsnotify` (already in `go.mod`, used by the
  Claude Code watcher). Frontmatter uses `go.yaml.in/yaml/v3` (added by feature 030). Glob matching
  uses `path.Match` on slash paths, plus a small `**` rule (R5).
- **Rationale**: Constitution VIII. Both modules are approved and pure Go.
- **Alternatives**: `github.com/bmatcuk/doublestar` for globs — rejected: a new module for about 40
  lines of code. `github.com/adrg/frontmatter` — rejected: the split of the `---` block is 20 lines.

## R3. Source model: one `sources` row per configured folder

- **Decision**: The local config gets `[[markdown.sources]]` tables (contract
  [config-markdown.md](contracts/config-markdown.md)). At start, the daemon upserts one `sources` row
  per entry: `kind = 'markdown'`, `name = 'markdown:<name>'`, `config_json` with the root and the
  globs, `sync_interval_s = 120`. A row whose entry is gone from the config is disabled, and its items
  become stale (spec FR-021). The scheduler gets a factory for the `markdown` kind.
- **Rationale**: The scheduler, `sync_runs`, `source_warnings` and `status` already work per source
  row. One row per folder gives per-source counters (FR-035) for free.
- **Alternatives**: One `markdown` source for all folders — rejected: counters, warnings and scope
  would be mixed. Sources only in the database (no config) — rejected: the config is the setup surface
  (feature 024), and errors need file, line and column (FR-007).

## R4. Item, file and segment mapping

- **Decision**: One markdown file = one `items` row (`kind = 'file'`, a new item kind in the Go list).
  `external_id` is a stable id made at the first index (`md:` + a ULID); it never changes, so a move
  keeps the item. The relative path (slash form, redacted) is in `items.url` and in
  `source_files.path`; the source root is in the source config. `items.title` is the frontmatter title,
  else the first `#` heading, else the file name. `items.occurred_at` is the file modification time.
  Each segment has `kind = 'doc'`, `stats_json` `{"heading": "...", "part": n, "path": "..."}`.
- **Rationale**: The store already keys items by `(source_id, external_id)` and files by
  `(source_id, path)`. A path-based id would make every move a new item and a new LLM call.
- **Alternatives**: `external_id` = relative path — rejected (moves). `external_id` = content hash —
  rejected: an edit would change the id.

## R5. File selection rules

- **Decision**: Walk the source root with `filepath.WalkDir`. Before any compare, mask the relative
  slash path with `redact.Secrets()` (the "masked compare"; no `high_entropy`, because a long normal
  file name is not a secret; user decision 2026-12-17, issue #73). The store keeps only masked
  paths, so the walk compares masked with masked. The raw path stays in memory only, for the read.
  A path that masking changes gets the suffix `#` + the first 8 hex characters of the SHA-256 of the
  raw relative path, so two raw paths that mask to the same text stay different. Folder paths get no
  suffix, so a folder path stays a prefix of its files. Only a remaining equal path (a hash
  collision) is a conflict: the second file is skipped with the warning `md_read_failed` (reason
  "path conflict after masking"). Then apply the rules in this order:
  1. Skip a symbolic link or a junction (`d.Type()&fs.ModeSymlink`, and `os.Lstat` on Windows).
  2. Skip the folder `.git` at any depth.
  3. Skip the bundle folder, the Obsidian export folder (`export.obsidian_dir`) and the card exchange
     folder (`sync.dir`), when one of them is inside the source root.
  4. Skip a path inside a more specific configured source (FR-006): that source indexes it.
  5. Skip a path that matches an exclude glob. A glob is matched against the slash path relative to
     the root; `**` matches zero or more segments; a glob that ends with `/` or `/**` excludes the
     folder; matching ignores case on Windows.
  6. Keep a regular file with the extension `.md` or `.txt` in any case.
- **Rationale**: Spec FR-002…FR-006 and FR-029. The card exchange folder holds markdown copies of
  cards (feature 020), so indexing it makes duplicates, in the same way as the Obsidian export (spec
  FR-003). Without the masked compare, a file whose name holds a secret-like string would never match its stored
  row, and each pass would see it as gone and new.
- **Alternatives**: `.gitignore` support — rejected for now: not asked; the user can add globs.
  A suffix only for a conflict group — rejected: the incremental pass sees only
  the changed file, so it cannot know the other members of the group.

## R6. Segmentation

- **Decision**: Pure function `Split(text, threshold) []Part` in `internal/collector/markdown`:
  1. Remove the frontmatter block (R7) first.
  2. Normalize line ends to `\n`; remove a UTF-8 BOM.
  3. If the body has `threshold` runes or fewer, return one part. A "rune" is one Unicode code
     point, the "character" of the spec.
  4. Otherwise split at level-2 headings: lines that start with two `#` signs and a space, outside
     fenced code blocks (lines that start
     with three backticks or `~~~` toggle the fence). The text before the first heading is part 0
     when it is not blank.
  5. A part above the threshold is split at blank lines (paragraph borders) into chunks of at most
     `threshold` runes; a single paragraph above the threshold is cut at the last space before the
     limit (hard cut as the last resort).
  Each segment text starts with a short context line: `File: <relative path>` and, for a section,
  `Section: <heading>`. The default threshold is 8,000 runes (`markdown.max_segment_chars`).
- **Rationale**: Deterministic preprocessing (constitution III). The context line helps the LLM title
  the card. 8,000 runes stay below `llm.max_card_chars` (12,000), so one segment fits one call.
- **Alternatives**: Split at every heading level — rejected: too many small cards. Split by tokens —
  rejected: no tokenizer in pure Go without a new module.

## R7. Frontmatter

- **Decision**: A file whose first line is `---` (after a BOM) has frontmatter up to the next line
  that is `---` or `...`. The block is decoded with `yaml.v3` into a `yaml.Node`, then into
  `map[string]any`. Values keep their YAML types (string, number, bool, date as text, list). Each
  string value and each key is masked with `internal/redact` before it is stored. The map is stored
  in `items.meta_json` under the key `frontmatter`. `title` overrides the item title; `tags` (a list
  or a comma string) is added to the card keywords at card write time, without an LLM. A block that
  does not close, or that is invalid YAML, gives a warning with file, line and column; the body is
  still indexed and the item gets no frontmatter. A block above 64 KB is treated as invalid.
- **Rationale**: Spec FR-022…FR-025. `items.meta_json` already exists and is read with SQLite JSON
  functions, so feature 033 can query `json_extract(meta_json, '$.frontmatter.next_action_date')`
  without a schema change.
- **Alternatives**: A `card_fields` table — rejected: frontmatter belongs to the file, and every card
  of the file shares it; a table adds joins and a migration for no current reader. Frontmatter in the
  segment text — rejected: it spends tokens and leaks structure into the summary.

## R8. Incremental reading: watcher plus full check

- **Decision**: Two triggers per source:
  - A `fsnotify` watcher on the root and every non-excluded subfolder (fsnotify is not recursive;
    new folders are added on a `Create` event). Events are debounced for 2 s per path; then the
    watcher asks the scheduler for a `watcher` run of the source with the dirty paths.
  - The scheduler interval of 120 s runs a full check: walk, compare `size` and `mtime` with
    `source_files`, and read only files that differ or are new. A file that is gone from the walk is
    a delete candidate.
  A watcher error (a network drive, a full queue, `ErrEventOverflow`) raises the source warning
  `watch_failed`; the full check keeps working.
- **Rationale**: SC-001 (5 minutes): 120 s full check + 60 s carder idle wait + card time. Events
  give seconds in the normal case. The same pattern as the Claude Code watcher.
- **Alternatives**: Only polling — rejected: slower and more disk reads. Only events — rejected:
  events are lost on network drives and on large `git checkout` operations.

## R9. Change detection by content hash

- **Decision**: For a candidate file the collector reads the bytes and computes
  `file_hash = sha256(raw)`. Migration 0009 adds `source_files.file_hash TEXT NULL` to hold
  `sha256:<hex>` of the whole file. Equal hash → only `size`/`mtime` are updated; no parse, no LLM
  call. A different hash →
  parse, split, mask, and compute `content_hash = sha256(masked segment text)` per segment (as the
  store does for all segments). The store diff (R10) keeps every segment whose `content_hash` is
  still present.
- **Rationale**: FR-46 and spec FR-014. The file hash avoids a parse; the segment hash avoids an LLM
  call for unchanged sections of a changed file.
- **Alternatives**: Reuse the free `last_line_uuid` column — rejected: a column with two meanings
  breaks "one word, one meaning", and the migration exists anyway (R13). Hash the segment before
  masking — rejected: the stored hash must match the stored text.

## R10. Store: one transaction per document update

- **Decision**: A new store file `internal/store/docs.go` with:
  - `ApplyDocUpdate(ctx, DocUpdate) (DocUpdateResult, error)`: one transaction. Upsert the item by
    `(source_id, external_id)`, upsert the source file, clear `stale_at`, store the repository fact
    (`repo_id`) and the folder fact (`folder_id`). Diff segments: keep segments whose `content_hash`
    is in the new set (only their `stats_json` can change); delete the other segments and the cards
    of their batches; insert the new segments as `pending`, with `seq` after the highest used `seq`.
  - `MoveDoc(ctx, itemID, newSourceID, newPath, repoRoot, origin)`: changes `source_files` and
    `items.url`, and for a move between sources also `items.source_id` and `items.folder_id` (the
    folder of the new source); it sets `items.repo_id` from the repository of the new path (NULL
    outside a repository). One transaction. The segments and cards stay; only the `File: <path>`
    header line of each segment text and its `content_hash` change to the new path, so a later
    edit keeps the unchanged sections (decided in the phase 3 review, 2026-11-28). The next scope
    recompute gives the cards the scope of the new place (spec FR-027).
  - `MarkDocsStale(ctx, sourceID, paths, at)`: sets `source_files.state = 'gone'` and
    `items.stale_at` for the items of those files. Cards stay.
  - `FindDocByHash(ctx, fileHash, name) (DocRef, bool)`: the item of a stale or gone file with this
    file hash, for move and revive detection (spec FR-015, FR-018). It prefers a file whose base
    name equals `name`, then the oldest one (R12).
  - `DocCounters(ctx, sourceID)`: indexed files, stale items, last full check (for `status`).
- **Rationale**: The existing `ApplyFileUpdate` is built for append-only sessions (`ReplaceFromSeq`
  deletes only open and pending segments). A document can lose a carded section, and that card must
  go. One transaction keeps segments and cards consistent (constitution IV).
- **Alternatives**: Reuse `ApplyFileUpdate` with `ReplaceFromSeq = 1` — rejected: it keeps carded
  segments and their cards of removed sections. Delete all segments and insert again — rejected: it
  spends LLM calls on unchanged sections (FR-46 reuse looks for twins of the same item, but the twins
  would be gone).

## R11. One doc segment per batch

- **Decision**: The queue pack function (`queue.Pack` in `internal/queue/pack.go`, called by the
  carder) puts a `doc` segment alone in a batch. Batch mode stays `dialog`; the current prompt already covers notes ("a session, an email, an
  issue, a note"), so `PromptVersion` stays 1.
- **Rationale**: R10 deletes the cards of a removed segment by its batch. With one segment per batch,
  a removed section never deletes the cards of a kept section.
- **Alternatives**: Track cards per segment — rejected: a schema change in the card pipeline for
  every source. A doc prompt mode — rejected for now: no evidence that the current prompt is weak for
  notes; feature 032 brings prompt profiles by path.

## R12. Moves, deletes and revives

- **Decision**: After a full check or a watcher batch, the collector has three sets: new paths, gone
  paths, changed paths. For each new path whose file hash equals the stored hash of a gone path (in
  any markdown source) or of a stale item, it calls `MoveDoc`; no read beyond the hash. The remaining
  gone paths get `MarkDocsStale`. A path that disappears and reappears with another text is a stale
  item plus a new item (spec edge case). Two files with the same text each keep their own item; a move
  match takes the gone path with the same relative file name first, then the oldest one.
- **Rationale**: Spec FR-015, FR-016, FR-018. Matching inside one pass handles `git mv` and folder
  moves; matching stale items handles a delete and a later restore.
- **Alternatives**: Match by file name only — rejected: renames are common.

## R13. Stale cards in search

- **Decision**: Migration `0009_markdown.sql` adds `items.stale_at TEXT NULL`. The candidate query
  joins `items` (it already reads project data through the card) and returns `StaleAt`. Ranking
  multiplies the score of a stale card by `search.stale_pct / 100` (new setting, default `30`, the
  same value as `search.feedback_wrong_pct`). `search.Query` gets `ExcludeStale bool`; MCP `search`
  gets `include_stale` (default `true`); CLI `search` gets `--no-stale`. Search results, the card view
  and MCP answers show `stale_since`.
- **Rationale**: Spec FR-017. The demotion keeps a deleted note findable when it is the only match,
  and puts live notes first.
- **Alternatives**: `cards.stale_at` — rejected: the state belongs to the file; a join of the top 50
  candidates costs less than 1 ms. Hide stale cards by default — rejected in the spec (Assumptions).

## R14. Scope of markdown items

- **Decision**: Two facts per item, set by `ApplyDocUpdate`:
  - `items.repo_id`: the repository of the file (`RepoProbe.Root(path)`; a submodule has its own
    root), or NULL outside a repository.
  - `items.folder_id`: the row of a new table `scope_folders` for the source root (one row per
    markdown source).
  The scope runner (feature 030) gets folder targets: a `scope_folders` row is `team` when its root is
  equal to or inside the local path of an allowlisted `folders` name (reason `folder <name>`), else
  `personal`. `itemScopeExpr` gets a second branch for `kind = 'markdown'` sources: `team` when the
  folder is `team`, or when the repository of the file is `team`; otherwise `personal`. Segments,
  cards, entities and links follow through the existing steps of `ApplyScope`. Each scope change of a
  folder is a `scope_changes` row with `source_kind = 'folder'` (the CHECK is widened by a table
  rebuild in migration 0009). A file move between sources is not a source change: it writes no
  `scope_changes` row, only the log line `markdown file moved` with the masked path, the old source
  and the new source (spec FR-027).
- **Rationale**: Spec FR-026…FR-028; feature 030 FR-013 (only the allowlist sets `team`). A folder
  mapping is an explicit allowlist entry, so it wins over the repository of the folder. A file in a
  personal folder that is not in a team repository stays `personal` (fail closed).
- **Alternatives**: Scope per file at index time — rejected: an allowlist change would need a re-read
  (feature 030 FR-020). Scope on the `sources` row — rejected: repositories inside one folder source
  can differ.

## R15. Masking

- **Decision**: The collector masks once per file with `redact.Default()`: the body text (before the
  split), every frontmatter key and string value, the relative path and the file name. Warnings and
  log lines carry only the masked relative path, the error class, line and column; never file text.
- **Rationale**: Constitution II; spec FR-029; SC-005 control set with secrets in text, frontmatter
  and file names.
- **Alternatives**: Mask each segment after the split — rejected: a secret across a split border could
  be missed.

## R16. Bad input and limits

- **Decision**: A file above `markdown.max_file_bytes` (default 1 MiB) is skipped with the warning
  kind `md_too_large` and the run counter `segments_skipped`. Invalid UTF-8 anywhere in the file, or a NUL byte in the first
  8 KB, is `md_not_text` and counts in `parse_errors`. A read error (permissions, a lock on Windows) is
  `md_read_failed`; the file keeps its old `size`/`mtime`, so the next pass tries again. Broken
  frontmatter is `md_frontmatter` with file, line and column. Source warnings keep only the latest
  message per kind (the `source_warnings` table holds one row per kind) and the full list goes to the
  log. A missing root is the existing kind `root_missing`.
- **Rationale**: Spec FR-030…FR-034, NFR-06, constitution IX.
- **Alternatives**: A per-file warning table — rejected: `status` needs counters, not a list; the log
  has the details.

## R17. Performance budget

- **Decision**: A full check of 1,000 unchanged files does `WalkDir` plus one `stat` per file and
  zero reads (size and mtime equal). A changed `mtime` with the same size costs one read and one
  hash. Target: a full check of 10,000 files in 2 s or less on an SSD, with 0 LLM calls; the heap
  growth of one watcher stays below 6 KB per watched folder (a per-folder slope measured between
  500 and 1,000 folders; this is equivalent to below 12 MB for 2,000 folders).
- **Rationale**: Intent SC-7 (idle daemon below 100 MB and 1% CPU).
- **Alternatives**: Hash every file on every check — rejected: needless disk reads.
