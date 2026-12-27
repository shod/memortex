# Code Review: Phase 3

**Date**: 2026-11-14
**Feature**: specs/020-brain-sync
**Scope**: git diff 020-brain-sync...HEAD (tasks T018–T033, User Story 1: one-way exchange)
**Files reviewed**: 39
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Known and accepted before this review (not reported): the `.go-arch-lint.yml` export/brainsync
entries need human approval; `.rumdl.toml` excludes `internal/export/obsidian/testdata/**`; the
`.note` fixtures in `internal/brainsync/testdata`; flaky perf p95 tests under parallel
`go test ./...`; `exchange_state` / `exchange_warnings` recording is planned for US4 (T049);
tasks T018–T033 are not marked `[x]` yet.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 2 | 0 | 3 |
| Security | 0 | 2 | 2 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **2** | **3** | **7** |

## Must fix (CRITICAL)

1. A change only in the frontmatter (importance, pinned, keywords, namespace, type, full time) never reaches the importer — `internal/brainsync/scan.go:233`, `internal/store/syncimport.go:267`
2. One invalid card note (unknown type, zero time) fails `ApplyImport` and stops every import of every instance on every run — `internal/store/syncimport.go:303`, `internal/brainsync/exchange.go:95`

## Findings

### [CRITICAL] Change detection uses the body hash only, so frontmatter-only changes are lost

- **Category**: Correctness
- **File**: `internal/brainsync/scan.go:233` (also `internal/store/syncimport.go:267`, `internal/export/obsidian/render.go:417`)
- **Problem**: The card hash that Scan and `ApplyImport` compare is `body_sha256`. The renderer
  computes it over the Markdown body only (`render.go:417`). The body does not contain `importance`,
  `pinned`, `keywords_raw`, `namespace`, `type` (except via atoms), the time part of `occurred_at`,
  or the `entity_refs` kinds. When the origin changes only one of these fields, the note file changes
  (new size and mtime, so Scan reads it), but `note.BodySHA256 == old.Hash` at `scan.go:233` reports
  it as unchanged and the card is not added to the batch. `importCardTx` has the same check at
  `syncimport.go:267`. The foreign card keeps the old values forever. This breaks FR-011 ("update a
  changed card") and the FR-019 promise that pin and importance changes reach other instances through
  the import. The end-to-end test only changes the summary, which is in the body, so it does not catch
  this.
- **Recommendation**: Keep `body_sha256` only for the partial-file check. Use a separate content hash
  for change detection: the SHA-256 of the whole file bytes (frontmatter and body), or of the parsed
  machine fields plus the body hash. Store it in `sync_files.hash` and `cards.sync_hash`. Add a test
  that changes only `importance` (and one that changes only `pinned`) on A and expects `updated 1` on B.

### [CRITICAL] One invalid note stops the whole import, on every run

- **Category**: Correctness
- **File**: `internal/store/syncimport.go:303` (also `internal/brainsync/exchange.go:95`, `internal/brainsync/note.go:121`)
- **Problem**: `ParseCardNote` accepts any non-empty `type` and any RFC 3339 time (`note.go:121-135`).
  `importCardTx` then calls `validateCard`, which rejects an unknown card type or a zero
  `occurred_at` (`0001-01-01T00:00:00Z`) and returns an error (`syncimport.go:303-304`). The error
  rolls back the chunk, `ApplyImport` returns it, and `Run` stops at the first failing batch
  (`exchange.go:95-97`). Batches of the other instances are not applied. The bad file gets no
  `sync_files` row, so the next run reads it again and fails again. One note with a card type from a
  newer version, or one hand-edited note, blocks all imports permanently. FR-015 says a bad file must
  be skipped with a warning and must not stop the other files.
- **Recommendation**: Validate the card fields in `ParseCardNote` with the same rules as
  `validateCard` (known card type, non-zero time, namespace) and return `ErrBadFrontmatter`, so Scan
  gives a `bad_frontmatter` warning. As a second guard, make `ApplyImport` skip a card that fails
  validation (count it, report it as a warning) instead of failing the chunk, and let `Run` continue
  with the next instance batch when one batch fails. Add a test with an unknown `type` next to good
  notes.

### [WARNING] Notes and headers from other machines are read without a size limit

- **Category**: Security
- **File**: `internal/brainsync/scan.go:212` (also `internal/brainsync/scan.go:133`)
- **Problem**: `scanFile` reads the full note with `os.ReadFile`, and `readSyncHeader` reads
  `instance.json` the same way. The sync folder holds files from other machines through a cloud
  client. A very large file (a mistake, a corrupt sync, or a planted file) is loaded fully into memory,
  and `ParseFrontmatter` then copies each line to a string. This can use gigabytes of memory in the
  daemon on every run, because the file never gets a state row.
- **Recommendation**: Check `info.Size()` (already read at `scan.go:206`) against a limit (for
  example 1 MiB for a card note, 64 KiB for `instance.json`) before the read, and give a warning
  (for example `too_large`) without opening the file. Read through `io.LimitReader` as a guard
  against a file that grows between `Stat` and the read.

### [WARNING] Some imported text fields skip redaction

- **Category**: Security
- **File**: `internal/brainsync/note.go:150` (also `internal/brainsync/note.go:124`, `internal/brainsync/scan.go:144`)
- **Problem**: `ParseCardNote` redacts title, summary, keywords, questions, atom texts, project name and
  entity names (`note.go:165-171`). It does not redact the project slug (`note.go:150`), `type` and
  `namespace` (`note.go:124`), or the link relation. The foreign instance name from `instance.json`
  (`scan.go:144`) goes to `sync_instances.name` unredacted and will be shown as the origin name
  (FR-017). The project slug becomes `projects.slug` and also appears in search results. The export
  side redacts slug and namespace (`internal/export/obsidian/sync.go:556-558`), so the import is not
  symmetric. AGENTS.md says collected text goes through `internal/redact` before the database, and
  FR-013 says "all text".
- **Recommendation**: Redact the slug, namespace and instance header name before they reach the
  store, or validate them against a strict pattern (slug characters, known namespaces, known card
  types, known relations) and reject other values as `bad_frontmatter` / `bad_header`. Add these
  fields to the redaction test in `note_test.go`.

### [WARNING] US1 scenario 2 (repeated import changes nothing) has no end-to-end test

- **Category**: Test quality
- **File**: `internal/brainsync/twoinstances_test.go:140`
- **Problem**: T024 asks `TestOneWayExchange` to cover US1 scenarios 1, 2 and 4. The test labels the
  search check as "Scenario 2", but spec scenario 2 is "B imports again and nothing changed, then B
  makes no changes to its database". The test never runs B a second time without a change on A. The
  store test covers `Unchanged` for a repeated batch, but not the full path (Scan state by size and
  mtime, no batch, no `sync_instances` write).
- **Recommendation**: After the first import, run B again and assert `Created 0`, `Updated 0`, no
  warnings, and `Read 0` (or unchanged row counts / `updated_at` values). Rename the search block to
  match the spec wording.

### [INFO] A symlinked `cards` folder is followed outside the sync folder

- **Category**: Security
- **File**: `internal/brainsync/scan.go:122`
- **Problem**: Possible. `scanDir` skips symlinks inside the walk (`e.IsDir()` and `Type().IsRegular()`
  are false for links), but the `cards` folder itself is opened by path with `os.ReadDir`, which
  follows a symlink or a junction. A `cards` link in a foreign instance folder makes Scan read `.md`
  files outside the sync folder. Only valid card notes are imported, but the walk and the warnings
  can cover any folder.
- **Recommendation**: `Lstat` the `cards` path and skip it with a warning when it is not a plain
  directory.

### [INFO] A warning message can echo text from the foreign file

- **Category**: Security
- **File**: `internal/brainsync/scan.go:226`
- **Problem**: Possible. The `bad_frontmatter` warning uses `err.Error()`. For a duplicate key,
  `ParseFrontmatter` puts the key text in the message (`frontmatter.go:153`), and an unquote error
  can name a character of the value. The messages are not logged now, but US4 will store and show
  them. The doc comment of `Scan` says warning messages never contain note text.
- **Recommendation**: Map the parse errors to fixed messages (line number and reason only), or drop
  the key text from the duplicate-key error.

### [INFO] The runner creates the sync folder when it is missing

- **Category**: Spec compliance
- **File**: `internal/app/exchange.go:155` (also `internal/brainsync/export.go:53`)
- **Problem**: `runExchange` and `Export` call `os.MkdirAll` on `<sync.dir>/<instance folder>`. When
  `sync.dir` is missing (the cloud folder is renamed or not mounted on the same drive), the run
  creates a new empty local sync folder and exports into it, instead of skipping the run with a
  warning (FR-022). FR-022 is planned for T051/T052, but these two calls will hide the unavailable
  folder.
- **Recommendation**: In T052, check that `sync.dir` exists and is a directory before `MkdirAll`, and
  create only the own instance folder inside it.

### [INFO] A filtered card is not imported after the filter is widened

- **Category**: Correctness
- **File**: `internal/brainsync/exchange.go:94`
- **Problem**: The filter drops cards but keeps their `Files` rows, so a file outside the filter gets
  a state row and is not read again until it changes. The doc comment says this is intended and cites
  research R11, but R11 is about conflict copies. A user who removes a project filter expects the
  other cards on the next run.
- **Recommendation**: Confirm the behavior in research or the spec (US3), or drop the state rows of
  filtered files so a wider filter takes them on the next run.

### [INFO] Two files with the same uid: the last one in walk order wins

- **Category**: Correctness
- **File**: `internal/brainsync/scan.go:237`
- **Problem**: When a card moves to another project, the origin writes `cards/<new project>/<uid>.md`
  and removes the old file. Until the cloud client removes the old file on B, both files are in the
  batch, and the one later in folder order is applied last. An old copy can overwrite the new content,
  and nothing triggers a fix later because the new file keeps its state. Research R11 (later change
  time wins, `conflict_copy` warning) covers this and is planned for T038.
- **Recommendation**: Implement the R11 grouping by `(origin, uid)` in T038 and add the "project
  moved" case to its tests.

### [INFO] Two folders with the same instance id share one state map

- **Category**: Correctness
- **File**: `internal/brainsync/scan.go:104`
- **Problem**: Possible. After a rename of an instance, an old folder `old-name--<id>` can stay next
  to `new-name--<id>`. Both give batches for the same instance id with the same relative paths, so the
  `sync_files` rows switch between the two folders and stale notes from the old folder can win.
- **Recommendation**: Treat a second folder with the same id as a warning (or prefer the folder whose
  header name matches and whose header is newer).

### [INFO] The own-only snapshot still reads all card links

- **Category**: Performance
- **File**: `internal/store/export.go:213`
- **Problem**: With `OwnOnly`, `exportCardLinks` still joins and scans every row of `card_links`, also
  the links between foreign cards, and drops them in Go. With many imported cards this grows each
  15-minute run.
- **Recommendation**: Add the origin condition to the link query when `OwnOnly` is set (one of the two
  cards must be own).

## Positives

- `ParseFrontmatter` and `ParseCardNote` are strict and do not panic on bad input; errors name the
  key, not the value; the body hash check runs before the other checks, so a cut file is retried.
- The placeholder check runs before any open, and temporary and hidden names are skipped without a
  warning (R7).
- `ApplyImport` updates a card in place (same local id and uid), skips tombstoned uids, never touches
  segments or `llm_calls`, and rebuilds automatic links with the local rules (FR-010, FR-012).
- Fast repeated scan: size and mtime check from `sync_files` before any read (R10).
- The exchange runner logs only counts and an error class, never paths or text; a failed run does not
  stop the loop; the lock serializes runs per instance.
- `SaveManifest` no longer rewrites an unchanged manifest, so the cloud client does not upload it
  every run.
- Good unit coverage: golden sync notes, note parser cases, scan cases with an injected placeholder
  check, and a 50-card end-to-end exchange.

REVIEW_RESULT: critical=2 warning=3 info=7 report=specs/020-brain-sync/reviews/phase-3-workflow-kit-review.md

## Fix round 1 (phase-runner)

Commit `e6b0f10` on `phase/3-020-brain-sync` fixed both CRITICAL findings and all three WARNING
findings before the merge. The INFO findings stay open.

- CRITICAL 1: change detection now uses the SHA-256 of the whole note file. `body_sha256` stays the
  partial-write check.
- CRITICAL 2: `ParseCardNote` rejects an unknown card type and a zero time. `ApplyImport` skips an
  invalid card, counts it in `ImportReport.Invalid` and imports the rest.
- WARNING 1: notes over 4 MiB get a `too_large` warning; a header over 64 KiB is a `bad_header`.
- WARNING 2: project slug, namespace, link relation and the foreign instance name are redacted.
- WARNING 3: `TestOneWayExchange` runs B a second time and checks that nothing changes.

The full CHECKS ran again after the fixes and passed.
