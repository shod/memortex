# Code Review: Phase 7 (Polish)

**Date**: 2026-11-14
**Feature**: specs/020-brain-sync
**Scope**: `git diff 020-brain-sync...phase/7-020-brain-sync` (T059-T064, 6 commits)
**Files reviewed**: 13
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Targeted tests run (one package at a time), all pass:
`TestSecretsNeverReachSyncFolderOrDatabase`, `TestBadFilesDoNotStopTheRun` (brainsync),
`TestMigrationMatchesDesignSchema` (store), `TestExchangeLogsNoCardTextOrFileContent` (app).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 1 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 3 |
| Maintainability | 0 | 1 | 4 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **5** | **9** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Re-run reports `unchanged 0`: the scan count never reaches the report

- **Category**: Spec compliance
- **File**: `internal/brainsync/exchange.go:112-125` (also `internal/brainsync/scan.go:110`)
- **Problem**: `ScanResult.Unchanged` counts the files that the scan did not open (same size and
  change time). `Run` copies `res.Warnings` and `res.Filtered`, but never `res.Unchanged`.
  `rep.Import.Unchanged` holds only `ApplyImport`'s count, and unchanged files never reach
  `ApplyImport`. So a second run prints `unchanged 0`. The spec (spec.md:147, :253) and the contract
  example (`contracts/exchange-cli.md:21`, `unchanged 940`) expect the count of known, unchanged notes.
  The quickstart run log (quickstart.md:76-77) found this, but it explains it as intended behavior.
- **Recommendation**: In `Run`, add `rep.Import.Unchanged += res.Unchanged` after the scan. Add an
  assertion to an existing two-run test (for example the second run of `TestBadFilesDoNotStopTheRun`:
  `rep.Import.Unchanged == wantGood`). Keep quickstart step 2.8 as it is, and fix the run log
  sentence after the code fix.

### [WARNING] Bad files are not counted as `skipped`

- **Category**: Spec compliance
- **File**: `internal/app/exchange.go:182`
- **Problem**: `Skipped = Blocked + Refused + Filtered`. A file with a warning (partial, bad
  frontmatter, unknown format, placeholder) adds 0. The spec says a bad file "is skipped, a warning is
  shown" (spec.md:174) and the status shows `skipped` (spec.md:147-150). The contract example shows
  `skipped 4` together with warnings. The run log (quickstart.md:84) confirms `skipped` stays 0.
- **Recommendation**: Decide one rule and write it down. Option A (matches the spec): count the
  scan's file warnings in `Skipped` (for example a `ScanResult.Skipped` count that `scanFile`
  increments on each file warning, added in `Run`). Option B: change spec/contract text to say
  `skipped` counts only refused, blocked and filtered cards. Do not change quickstart step 4.2 until
  this choice is made.

### [WARNING] JSON parse errors still copy one byte of file text into the warning

- **Category**: Security
- **File**: `internal/brainsync/frontmatter.go:241`
- **Problem**: `unquote` wraps the `encoding/json` error with `%w`. A `json.SyntaxError` text
  contains the bad character, for example `invalid character 'q' in string escape code` or
  `invalid character 'x' after top-level value`. `scanFile` (scan.go:589) stores `err.Error()` as
  the `bad_frontmatter` warning message. That message goes to `exchange_warnings`, `status` and the
  `POST /exchange` reply. It is one character, so the real risk is low. But it is the same leak class
  as the duplicate-key fix, and it breaks the rule "errors never contain file text". The T061 test
  cannot catch it, because its markers are long strings.
  Other paths are clean: `readSyncHeader` and `readTombstone` return fixed texts; `badKey` gets only
  literal key names; `ErrUnknownFormat` adds only the integer format; store errors reach logs and
  `exchange_state.error` only as `errorClass`; the API logs only the error type.
- **Recommendation**: Return a fixed error without the cause:
  `return "", errors.New("bad quoted string")`. Add a unit case in the frontmatter tests:
  a value like `"ab\qMARK"` gives an error whose text does not contain `q` or `MARK`.

### [WARNING] Log safety test accepts a lost warning path

- **Category**: Test quality
- **File**: `internal/app/logsafety_test.go:390` and `:399-400`
- **Problem**: Run 1 plants 4 bad notes and 1 bad folder header, so it expects 5 warnings, but the
  test asserts `WarningsTotal < 4` fails only below 4. If the bad header warning (the one path that
  appends `err.Error()` to a message, scan.go:192) stops appearing, the test stays green and that
  path is no longer checked for leaks. Run 2 (missing sync folder) has no assertion at all: if the
  run does not skip, nothing fails.
- **Recommendation**: Assert the exact set: `WarningsTotal == 5` and the kinds
  `partial`, `bad_frontmatter` x3, `bad_header` (check `w.Kind` per `w.RelPath`). After run 2, assert
  `got.State.Status == "skipped"` and one `folder_unavailable` warning.

### [WARNING] Quickstart steps disagree with the real CLI in two places that are doc-only

- **Category**: Maintainability
- **File**: `specs/020-brain-sync/quickstart.md:32` and `:47-48`
- **Problem**: (1) Step 2.7 puts `--config` after the query words. The run log says the flag is then
  ignored and the real store is read, so the step can test the wrong database and still "pass".
  (2) Step 4.1 cuts the note to its first half, which cuts the frontmatter and gives
  `bad_frontmatter`, not `partial`. Step 4.2 also quotes the old warning text idea. These two are
  plain doc errors and do not depend on a code decision.
- **Recommendation**: Fix now: step 2.7 becomes
  `bin\memortex search --config C:\tmp\b\config.toml "<a word from an A card>"`. Step 4.1 becomes
  "Put a copy of a note with the last lines of the body removed into the A folder under a new name."
  Step 4.2 expects "exit 0, one warning `partial`" (the `skipped 1` part waits for the second
  WARNING). Also change step 2.5 to "`export written N` (cards and project notes)". Open a backlog
  issue for the `search` flag order: a `--config` after the query should give an error, not a silent
  fallback to the real store.

### [INFO] Schema comments list the wrong warning kinds and error content

- **Category**: Maintainability
- **File**: `docs/design/schema.sql:395` and `:387` (same text in `internal/store/migrations/0005_brain_sync.sql`)
- **Problem**: The `kind` comment omits `bad_tombstone`, `unreadable` and `too_large`, which the code
  writes (scan.go:50-54, store/exchange.go:26-30). The `error` comment says "safe, redacted", but the
  code stores only the error class (app/exchange.go:186). schema.sql matches migration 0005 exactly
  otherwise (columns, index, 6 tables).
- **Recommendation**: Update both comments in schema.sql: add the 3 kinds and write
  `-- error class only, never error text`. The migration comment can stay (migrations are
  forward-only), or change it in the same commit; the schema test compares names only.

### [INFO] Architecture text: small gaps against the code

- **Category**: Maintainability
- **File**: `docs/design/architecture.md:176`, `:187`, `:135`, `:53`
- **Problem**: (1) Export also writes project notes (run log: 9 = 6 cards + 3 project notes); line 176
  says "own cards only". (2) "Bad files" (line 187) omits bad tombstones, unreadable and too large
  files. (3) Line 135 gives the busy reply as plain `409`; the code is `409 busy`. (4) The config key
  has three spellings: `[sync] dir` (line 53), `sync.dir` (line 135), `sync.import_projects`.
- **Recommendation**: Line 176: "writes own cards and their project notes". Line 187: add "a bad
  tombstone, an unreadable file and a too large file". Line 135: "`409 busy` when a run is busy".
  Use one spelling, for example `sync.dir`, everywhere in the new text.
  The arch rule text (line 201-202) matches `.go-arch-lint.yml:81-82`, and "only `app` uses it" is
  true today (importers: app/api.go, exchange.go, exchange_cli.go, instance.go, status.go).

### [INFO] Run log explains `unchanged 0` wrongly

- **Category**: Spec compliance
- **File**: `specs/020-brain-sync/quickstart.md:76-77`
- **Problem**: "because an already known note is not counted as changed" is not the reason and
  reads as a contradiction. The real reason is the missing propagation in `Run` (first WARNING).
- **Recommendation**: Write: "`unchanged 0`: `Run` does not add the scan count of unchanged files
  (see review finding); tracked in <issue>."

### [INFO] Secrets test does not cover some redacted import fields

- **Category**: Test quality
- **File**: `internal/brainsync/secrets_test.go:145-149`, `:222`
- **Problem**: The foreign note has secrets in title, summary, keywords, questions and atoms. It has
  none in `project_name`, `entity_refs` names or link relations, which `ParseCardNote` also redacts
  (note.go:168-182). The database check reads only card columns, not `projects.name` or entity names.
- **Recommendation**: Add `project_name` and one `entity_refs` item with a secret bundle, and check
  `ListProjects`/entity names of B for raw values. Optional; the task text is met.

### [INFO] Schema test compares object names only

- **Category**: Test quality
- **File**: `internal/store/schema_test.go:43-64`
- **Problem**: `schemaObjects` lists table and index names. A missing column (for example
  `cards.sync_hash`) or a different `user_version` in schema.sql would not fail the test. Today the
  two files match (checked by hand).
- **Recommendation**: Also compare `pragma_table_info` rows per table and `PRAGMA user_version`.
  Optional backlog item.

### [INFO] Bad-files test does not check counts of the second run

- **Category**: Test quality
- **File**: `internal/brainsync/badfiles_test.go:73-78`
- **Problem**: The second run checks `Created == 0` and the warnings, but not `Unchanged`, so the
  missing count (first WARNING) stays hidden.
- **Recommendation**: Add `rep.Import.Unchanged == wantGood` for the second run after the code fix.

### [INFO] Fixture README text is accurate

- **Category**: Maintainability
- **File**: `internal/brainsync/testdata/README.md:13-14`
- **Problem**: None; the new lines match the fixture files (`bad_uid.note` has `uid: "not-a-ulid"`,
  `format_2.note` has `format: 2`). Listed only to record that it was checked.
- **Recommendation**: None.

### [INFO] Phase 7 tasks are not checked in tasks.md

- **Category**: Maintainability
- **File**: `specs/020-brain-sync/tasks.md:173-178`
- **Problem**: T059-T064 are still `- [ ]` on the phase branch.
- **Recommendation**: Mark them `[x]` when the phase merges (phase-runner step).

### [INFO] `format` integer goes into the warning text

- **Category**: Correctness
- **File**: `internal/brainsync/note.go:102`
- **Problem**: Possible, low: `unknown note format: format 2` copies an integer from the file. An
  integer cannot hold card text, so this is acceptable.
- **Recommendation**: None needed. If the rule must be absolute, use a fixed text
  "format is not 1".

## Positives

- The duplicate-key fix is right and has a regression marker (`mark_dupkey_name`) in T061.
- T059 builds secrets at run time, self-checks that each sample is masked, checks paths and file
  text, and requires every `[REDACTED:<type>]` marker in the export.
- T060 checks the exact warning kind per file and the exact total, and runs twice.
- T061 drives the real runner with three run outcomes and checks logs, state error and warnings.
- schema.sql matches migration 0005 line for line; the API codes in architecture.md match
  `apiproto/errors.go`.

## Quickstart mismatches: fix now or later

| Mismatch | Kind | Decision |
|---|---|---|
| `search` needs `--config` before the query | doc error | Fix quickstart now; backlog issue for the CLI |
| Front matter cut gives `bad_frontmatter` | doc error | Fix quickstart now (cut the body) |
| Warning text is not `partial file, will retry` | doc wording | Fix now (expect kind `partial`, not text) |
| `unchanged 0` on re-run | code bug | Fix code, keep the quickstart step |
| `skipped` stays 0 for bad files | code vs spec | Decide rule first, then fix code or spec |

REVIEW_RESULT: critical=0 warning=5 info=9 report=specs/020-brain-sync/reviews/phase-7-workflow-kit-review.md

## Fix round 1

Commit `104a52f` fixed all WARNING findings before the merge. No CRITICAL finding was open.

- WARNING 1: `Run` adds the unchanged files of the scan to `Import.Unchanged`; a repeated run reports the number of known notes.
- WARNING 2: new `SkippedBad` counts file-level warnings (bad files, bad tombstones, losing conflict copies); `Skipped` includes it, as spec.md says. Folder-level warnings are not counted.
- WARNING 3: `unquote` returns a fixed error with no file text; new test `TestParseFrontmatterBadQuotedStringErrorHoldsNoFileText`.
- WARNING 4: the log safety test asserts exact warning and skipped counts, the bad header warning, and the skipped run with one `folder_unavailable` warning.
- WARNING 5: quickstart steps 2.7, 4.1 and 4.2 are corrected; the run log has a note about it.

`mise run check` after the fix round: all gates pass.
