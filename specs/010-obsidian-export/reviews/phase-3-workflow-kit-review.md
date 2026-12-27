# Code Review: Phase 3 (round 2)

**Date**: 2026-11-12
**Feature**: specs/010-obsidian-export
**Scope**: git diff 010-obsidian-export...HEAD (T010–T013 and fix commit 9bd72a2)
**Files reviewed**: 10
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Status of round 1 findings

| Round 1 finding | Status | Evidence |
|---|---|---|
| CRITICAL: atom text redacted as raw JSON | Fixed | `redactAtomsJSON` (`internal/export/obsidian/sync.go:168-186`) parses the atoms, redacts `Type` and `Text` of each atom, and marshals again. Bad JSON becomes `"["`, so the renderer sets `BadAtoms` and writes no atoms. |
| WARNING: `RecordID`, `RecordKind`, `Type`, `Namespace` not redacted | Fixed | `redactCard` (`sync.go:145-155`) and `redactSource` (`sync.go:191-198`) now redact all four fields. |
| WARNING: pending manifest drops old entries | Open | See the WARNING below. |
| WARNING: no Export test proves redaction | Mostly fixed | New tests cover atoms and the four fields. A smaller gap stays (INFO below). |
| INFO: raw Markdown/HTML in summary | Open | Carried as INFO. |
| INFO: errors carry the export folder path | Open | Carried as INFO. No change needed in this phase. |
| INFO: no cancelled-context test | Open | Carried as INFO. |

### Regression check of the new tests (mutation run)

I ran the two new tests against mutated copies of `sync.go` with `go test -overlay`.
The mutated files were in the scratchpad. No project file changed.

| Mutation of `sync.go` | Test result |
|---|---|
| `c.AtomsJSON = redactText(c.AtomsJSON)` (the round 1 bug) | Caught: `TestExportRedactsAtomsAndSourceFields` fails (2 leaks) |
| Remove `s.RecordID` redaction | Caught |
| Remove `s.RecordKind` redaction | Caught |
| Remove `c.Type` redaction | Caught |
| Remove `c.Namespace` redaction | Caught |
| Remove atom `Type` redaction | Caught |
| Remove atom `Text` redaction | Caught |
| Bad JSON fallback returns `"[]"` | Caught: `TestExportBadAtomsJSONNeverLeaks` fails |
| Bad JSON fallback returns `raw` | Not caught (harmless now, see INFO below) |

The unmutated package passes: `go test ./internal/export/obsidian/` is `ok`.

## Findings

### [WARNING] The pending manifest drops entries of paths that are not in this snapshot

- **Category**: Correctness
- **File**: `internal/export/obsidian/sync.go:64-76`
- **Problem**: `Export` builds a new manifest `m` from the current notes only and saves it before the writes. An old manifest entry whose path is not in this snapshot is lost. Examples are a removed card, a changed title or a moved project. The old file stays in the folder, but no manifest lists it. Research R4 says that only manifest files may be removed, so no later run can remove this file (FR-011, FR-012). Phase 5 adds removal, but the entry is lost already on any second run after a change.
- **Recommendation**: Start the pending manifest from a copy of `old`. Add or update the current paths as `pending`. Keep the old paths until the Phase 5 removal step handles them. Add a test: export, change a card title, export again, and check that the old path is still in the manifest. If the team decides to fix this in Phase 5 (T017/T018), write that decision in `tasks.md`.

### [INFO] The bad-JSON fallback of `redactAtomsJSON` has no direct test

- **Category**: Test quality
- **File**: `internal/export/obsidian/sync.go:173-175`
- **Problem**: If the fallback returns `raw` instead of `brokenAtomsJSON`, all tests still pass. This is safe today, because `RenderCard` parses the JSON again and writes no atoms when it fails (`render.go:112`). But the safety depends on the renderer, not on the redaction step. A future renderer change (for example, a raw-text fallback for bad atoms) would leak unredacted text, and no test would catch it.
- **Recommendation**: Add a small unit test: `redactAtomsJSON` on broken JSON that holds a secret returns a string without that secret.

### [INFO] One shared secret covers four fields in the redaction test

- **Category**: Test quality
- **File**: `internal/export/obsidian/sync_test.go:261-265`
- **Problem**: `RecordID`, `RecordKind`, `Type` and `Namespace` all hold the same `recordSecret`. The mutation run shows that each field is still checked. But a failure says only "secret value left in file", not which field leaked.
- **Recommendation**: Optional. Use a different secret per field, or name the field in the error message.

### [INFO] The Export redaction test does not cover all text fields

- **Category**: Test quality
- **File**: `internal/export/obsidian/sync_test.go:239-289`
- **Problem**: The test covers atoms, record id, record kind, type and namespace. It does not put a secret in title, summary, keywords, questions, project slug, source name, record title or location. `redactCard` and `redactSource` redact these fields, but no test proves it. Constitution II asks for tests on every secret path.
- **Recommendation**: Extend the test to a table with one secret per text field. Also check file names for the title and slug cases.

### [INFO] Summary and question text is written as raw Markdown

- **Category**: Spec compliance
- **File**: `internal/export/obsidian/render.go:103-109`
- **Problem**: Possible contract gap. `contracts/note-format.md` says "The body never holds raw HTML from the card". The summary goes into the note without escaping. A summary with `<div>` or `<details>` renders as HTML in Obsidian. A summary line such as `## Questions` or `---` also changes the note structure. The golden files have no case with `<`, `>` or Markdown headings in the text.
- **Recommendation**: Decide the rule in the contract. If HTML must stay as text, escape `<` and `>` in summary and question lines, and add a golden case.

### [INFO] Errors can carry the export folder path

- **Category**: Security
- **File**: `internal/export/obsidian/sync.go:52-53`, `internal/export/obsidian/manifest.go:86-88`
- **Problem**: Possible. The package never logs, and note write errors are only counted. But the wrapped `*os.PathError` from `MkdirAll` and `SaveManifest` holds the export folder path. If the Phase 6 caller logs the error, the folder path goes to the log. The path is configuration, not card text, so the risk is low.
- **Recommendation**: In the caller (`runExport`), log only a short reason, per the FR-016 warning. No change is needed in this phase.

Note: the cancelled-context and `pending` state test gap from round 1 (`sync.go:79-83`) is still open. It is the same INFO and is not counted again.

## Checked and correct

- **Atom redaction**: each atom `Text` and `Type` passes `redact.Default()` as plain text, so the line-anchored `env_secret` rules (`internal/redact/envsecret.go:28`, `:35`) now match a secret on a later line of an atom and a `KEY=value` atom.
- **Re-marshal**: `json.Marshal` escapes `<`, `>` and `&`, but `parseAtoms` decodes them again, so the note text is not changed.
- **Empty and null atoms**: empty input stays empty; `null` gives `null`, which `parseAtoms` reads as no atoms.
- **Golden files vs contract**: `card_full.md`, `card_no_project.md`, `card_empty.md`, `card_bad_atoms.md` match the card-note part of `contracts/note-format.md`.
- **FR-015**: `writeAtomic` writes a temp file in the same folder, syncs, closes and renames. Every error path removes the temp file. `TestExportRenameFailureLeavesNoHalfNote` proves it.
- **File names**: built from the redacted title and slug.
- **Logging**: the package has no log calls.
- **Manifest load**: a missing file, bad JSON or another version gives an empty manifest (FR-019), with tests.
- **Quality gates**: Go tests pass. `mise run check` failed only on Markdown lint of the round 1 report file (MD022, MD032). With this report in place, `mise run check` passes.

## Positives

- The fix parses before it redacts, and the code comment explains why raw-JSON redaction fails.
- The bad-JSON path fails closed: the raw text never reaches the note, and `Report.BadAtoms` counts the card.
- The new tests build secrets at run time, so secret scanners do not flag the test file.
- The tests check both note content and file names, and require a `[REDACTED:` marker, so an empty output cannot pass.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/010-obsidian-export/reviews/phase-3-workflow-kit-review.md
