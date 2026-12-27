# Code Review: Phase 7

**Date**: 2026-11-12
**Feature**: specs/010-obsidian-export
**Scope**: git diff 010-obsidian-export...HEAD (T024–T026, Polish: secret test, perf test, architecture doc).
T027 (manual check) is not done yet and is out of scope; T028 changed no file.
**Files reviewed**: 3 (`internal/export/obsidian/secrets_test.go`, `internal/export/obsidian/perf_test.go`,
`docs/design/architecture.md`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Documentation | 0 | 0 | 1 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## How I checked

All runs used a copy of `HEAD` made with `git archive` in the scratchpad. The project tree and git state
did not change.

- `go test -run TestExportSecretsEveryTypeEveryField -v`: pass.
- A probe test with the same samples printed the export report and every path. The entity note fails:
  `Failed:1 Failures:[{Kind:entity ID:1 Class:syscall.Errno}]`, and the `entities/` folder stays empty
  (see the WARNING).
- Mutations of `redactSnapshot` (each one alone): no redaction of `e.DisplayName`, `e.Kind`, `p.Slug`,
  `p.Namespace`, `c.Title`, `l.Relation`, `s.Location`, and `buildNameTable(raw)` instead of
  `buildNameTable(snap)`. Every mutation makes the test fail. Together with the 3 mutations of the
  orchestrator (Summary, project Name, atom Text), the test catches a leak in each field that I tried.
- `go test -run TestPerfExportSC006 -v` (no `-short`, no `CI`): first export 36.97 s, written 10 320,
  failed 0; run with no changes 2.01 s, unchanged 10 320. Total 41 s. With `-short`: skipped.

## Findings

### [WARNING] The secret test runs with a failed entity note and does not check `Failed`

- **Category**: Test quality
- **File**: `internal/export/obsidian/secrets_test.go:146-151`, `secrets_test.go:161-163`
- **Problem**: The entity gets `Kind: bundle("entkind", samples)`. The entity note name is
  `"<display> (<kind>)"`, and `EntityNoteName` (`names.go:106-108`) does not sanitize or cut `kind`. After
  redaction the kind holds `[REDACTED:...]` markers with `:` and the `/` of the `postgres://` sample, and
  it is longer than 255 characters. So the write of `entities/<name>.md` fails with a `syscall.Errno`.
  `Export` returns no error for a failed note, and the test does not read `rep.Failed`. Result: the test
  passes, but the entity note body (frontmatter `kind`, `name`, `tags`, heading, `Kind:` line) is never
  written and never checked. The doc comment says the test "reads every file", and the task asks for
  entity names in the checked set. Today the entity fields are still caught through the card note and
  the manifest (my mutations of `DisplayName` and `Kind` fail), but a leak that reaches only
  `RenderEntity` would pass.
  Production is not affected: the store allows only 5 fixed kinds (`store/graph.go:24`, `:96`).
- **Recommendation**: Use a valid kind (for example `tech`) for the entity, and keep the secret bundles in
  `Name` and `DisplayName`. Keep the result of `Export` and assert `rep.Failed == 0`. Optionally assert that
  `entities/` holds one note.

### [INFO] The path assertion cannot fire: every note name is cut before the first secret value

- **Category**: Test quality
- **File**: `internal/export/obsidian/secrets_test.go:177-181`, `secrets_test.go:56`, `secrets_test.go:72-78`
- **Problem**: Every bundle starts with the private key sample (`-----BEGIN PRIVATE KEY-----` plus a
  48-character body). `baseName` cuts names to 80 runes at a word end (`names.go:15`, `:62-73`), so each
  card, project and folder name ends before the first raw value. A raw secret in a path can never match.
  A name leak is caught today only because the name also reaches the manifest and the note bodies (the
  `buildNameTable(raw)` mutation failed on `.memortex-export.json`, not on a path).
- **Recommendation**: Optional: add one short field per secret type to the name sources (for example a
  card per sample with the title `"t " + s.text`), so the path check itself can detect a leak.

### [INFO] The perf test adds about 40 s to every local `mise run check`

- **Category**: Performance
- **File**: `internal/export/obsidian/perf_test.go:34-42`, `perf_test.go:118-142`
- **Problem**: The gate is the same as in `internal/api/perf_test.go:56-64` and `internal/panel`
  (`testing.Short()` plus a CI skip unless `MEMORTEX_PERF=1`), so the convention is correct. But `hk.pkl`
  runs `go test ./...` without `-short` in `check` and `pre-push`, so the 41 s test runs on each local
  check and push. It is the slowest test of the repository that I know of.
- **Recommendation**: Optional: make this test opt-in locally too (run it only with `MEMORTEX_PERF=1`, like
  `internal/collector/claudecode/bench_test.go:74`), and add a `mise` task for it. This needs a human
  decision, because it changes the convention.

### [INFO] Small gaps in the doc pointers for the export command

- **Category**: Documentation
- **File**: `docs/design/architecture.md:48`, `architecture.md:52`, `architecture.md:201-213`
- **Problem**: (1) The component row names `internal/app/export.go`, but the command code is in
  `internal/app/export_cli.go`. (2) The CLI row links only to the 002 CLI contract, which does not describe
  `export`; its contract is `specs/010-obsidian-export/contracts/export-cli.md`. (3) The "State" list
  ("Ten features are ready") does not list 010, while line 217 already says the export calls `internal/redact`.
  This is probably on purpose until T027 passes.
- **Recommendation**: Name both files in the row, add a link to `export-cli.md`, and add 010 to the
  "State" list when the feature is merged.

Known items, not counted again: the open INFO items of the phase 1–6 reviews.

## Checked and correct

- **T024 secret types**: the 11 samples cover every rule of `redact.Default()`: the 8 fixed rules
  (`fixed.go:11-20`), `db_url` with the `password` marker (`dburl.go:14-15`), `env_secret` in the
  `--api-token` form and in two line-anchored `NAME=value` forms (`export DB_PASSWORD=`, `MY_API_TOKEN=`),
  and `high_entropy`. A self-check (`secrets_test.go:104-111`) proves each sample is masked with its
  marker, so a sample that stops being a secret fails the test instead of passing silently.
- **T024 fields**: every text field that `redactSnapshot` handles gets a bundle: card `Title`, `Summary`,
  `Keywords`, `Questions`, `AtomsJSON` (atom `type` and `text`, one with new lines), `AtomsText`, `Type`,
  `Namespace`; all 5 `SourceRef` fields; link `Relation`; entity `Kind`, `Name`, `DisplayName`; project
  `Slug`, `Name`, `Namespace`. `Card.Model` is not redacted, but no renderer writes it.
- **T024 token literals**: every token is built at run time (`secretTok` plus split prefixes such as
  `"sk-" + "ant-"`, `"gh" + "p_"`, `"AK" + "IA"`, split PEM headers). No full token literal is in the file.
- **T024 checks**: the walk reads every folder and file name and every file body, including the manifest,
  and checks both the raw values (with the JWT parts and the Telegram tail) and the presence of every
  marker.
- **T025 sizes and limits**: 10 000 cards, 300 entities, 20 projects, 20 000 distinct undirected links;
  limits 2 min and 5 s, as in SC-006. The first run must write exactly 10 320 notes with 0 failed, and the
  second run must be all unchanged, so a run that skips work cannot pass. Every entity and every project
  has at least one card.
- **T025 determinism**: fixed seed with `math/rand.NewSource`; the link loop draws until 20 000 distinct
  pairs exist and never iterates a map. `BenchmarkExportUnchanged` uses the same gate and fails if a run
  writes, updates, removes or fails a note.
- **T026 accuracy**: the component row matches the code: the snapshot comes from `store.ReadOnly`
  (`export.go:268`, `export_cli.go:100`), text goes through `internal/redact` before names and bodies
  (`sync.go:545-546`), the manifest lists only files the export made, only changed notes are written, the
  export never writes the database, and it runs from the daemon (`[export] obsidian_dir`) or the `export`
  command. The redact sentence ("masks every text field before file names and note text") matches
  `redactSnapshot` and `buildNotes`. The doc claims nothing that the code does not do.

## Positives

- The sample self-check ties the test to `internal/redact`: a change of a rule shows up at once.
- The multi-line bundle tests line-anchored rules in `Summary`, `AtomsText` and inside atom JSON, which is
  the case that `redactAtomsJSON` exists for.
- The perf test checks the counts, not only the time, so a fast but wrong export fails.

## Fixes after the review

A follow-up commit (`fix(export): check every note in the secrets test and link the export contract`)
fixes the WARNING and 2 of the 3 doc gaps in INFO 3.

- WARNING: the entity kind is `tech` now; the secrets stay in the entity name and display name. The
  test checks `rep.Failed == 0` and that one entity note exists. A mutation that removes the
  redaction of the entity display name still makes the test fail.
- INFO 3: the component row names `internal/app/export_cli.go` and links the command contract. The
  "State" list stays without 010 until the manual check T027 is done.
- Open: INFO 1 (the file-name check) and INFO 2 (the perf test runs in local `mise run check`) need
  no code change now; INFO 2 needs a human decision.
