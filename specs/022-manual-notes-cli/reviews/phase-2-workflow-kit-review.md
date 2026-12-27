# Code Review: Phase 2

**Date**: 2026-11-14
**Feature**: specs/022-manual-notes-cli
**Scope**: git diff 022-manual-notes-cli...HEAD (tasks T002-T007)
**Files reviewed**: 9
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Severity scale of the skill: CRITICAL / WARNING / INFO. Each finding also shows a
HIGH / MEDIUM / LOW grade for the caller.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 1 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING / HIGH] Duplicate key differs for an empty type and the type `note`

- **Category**: Spec compliance
- **File**: `internal/outcome/note.go:115` (called from `internal/outcome/note.go:141`)
- **Problem**: `NoteHash` hashes the raw `in.Type`. `BuildNote` passes the input before it
  normalizes the type, so a note with `Type: ""` and the same note with `Type: "note"` get two
  different keys. Both are stored as card type `note`, so the same record is stored twice. FR-007
  and research R4 say that equal type, project and masked text is one record. A real path exists:
  the CLI can omit the type while the MCP tool or the API client sends `"note"` (or the other way).
  The fixture `note.json` has no type, so the tests hash `""`. `TestNoteHash` does not cover this
  case.
- **Recommendation**: Normalize the type (`noteType(in.Type)`) before the hash, in `NoteHash` or
  in `NoteRecorder.Record` next to the project normalization. Add a test: `Type: ""` and
  `Type: "note"` give the same key.

### [WARNING / MEDIUM] Duplicate key uses the untrimmed text

- **Category**: Correctness
- **File**: `internal/outcome/note.go:115` (text is trimmed only at `internal/outcome/note.go:125`)
- **Problem**: Validation (`note.go` `ValidateNote`) and the stored summary use the trimmed text,
  but the hash uses `in.Text` as given. `"We keep FTS5 only"` and `"We keep FTS5 only\n"` give two
  cards with the same title and summary. FR-007 compares the masked text that is stored.
- **Recommendation**: Hash the trimmed masked text, the same value that goes to `Summary`. Add a
  test with leading and trailing white space.

### [WARNING / MEDIUM] A note without tags never gets links

- **Category**: Spec compliance
- **File**: `internal/store/note.go:115-118`
- **Problem**: `linkGraphTx` runs the auto-link query only when the card has at least one entity,
  and `autoLinkSQL` joins on shared entities. A note gets entities only from its tags. So a note or
  decision without tags never links to cards of the same project near in time. FR-008 and the
  data-model row `card_links` ask for this link. `recordOutcomeTx` solves the same problem with
  `projectEntitiesInTextTx` (`internal/store/outcome.go`), but `RecordNote` does not use it.
  `TestRecordNoteLinks` (`internal/store/note_test.go:167`) covers only the tagged case.
- **Recommendation**: When the note has a project, add the entities of
  `projectEntitiesInTextTx(ctx, tx, projectID, title+" "+summary)` to the card input, like the
  outcome path. Add a store test for an untagged note with a project.

### [INFO / LOW] `BuildNote` stores a lower-cased project but hashes the raw project

- **Category**: Correctness
- **File**: `internal/outcome/note.go:141` and `internal/outcome/note.go:142`
- **Problem**: Possible inconsistency. `Project` in the record is trimmed and lower-cased, but `Key`
  uses `in.Project` as given (`TestBuildNoteDecision` hashes `"Acme-Store"`). `NoteRecorder.Record`
  normalizes the project first (`internal/outcome/noterecorder.go:38`), so the production path is
  correct today. A direct caller of `BuildNote` gets a key that does not match the stored project.
- **Recommendation**: Normalize type, project and text once in `BuildNote` and hash the normalized
  values (this also fixes the two warnings above in one place).

### [INFO / LOW] Keywords and tag entities are lower-cased

- **Category**: Spec compliance
- **File**: `internal/outcome/note.go:136`
- **Problem**: Possible drift from the spec. data-model.md says keywords = masked tags; it does not
  say lower-case. Lower-casing also changes the redaction marker text if a tag held a secret.
- **Recommendation**: Keep it if it is wanted, and note it in data-model.md; else keep the masked
  tag as given.

### [INFO / LOW] Duplicate path reuses an outcome helper with outcome error texts

- **Category**: Maintainability
- **File**: `internal/store/note.go:91`
- **Problem**: `existingOutcomeTx` returns `OutcomeIDs` and errors such as
  `read existing outcome cards` and `outcome %q has no cards`. For a note these texts are wrong and
  can mislead during debugging.
- **Recommendation**: Rename the helper to a neutral name (for example `existingItemCardsTx`) and
  use neutral error texts.

### [INFO / LOW] `ValidateNote` rejects a white-space-only project when called directly

- **Category**: Maintainability
- **File**: `internal/outcome/note.go:71`
- **Problem**: The check is `in.Project != ""` on the raw value, then `checkProject` trims and
  returns `is required`. `NoteRecorder.Record` trims first, so the production path is correct. A
  direct call with `Project: "  "` gives a confusing `project: is required` for an optional field.
- **Recommendation**: Test `strings.TrimSpace(in.Project) != ""`.

## Positives

- `RecordNote` runs in one transaction; the duplicate path returns before commit, so a duplicate
  with a new project slug stores nothing (deferred rollback).
- `ensureSourceTx` removes the duplicated source upsert from `recordOutcomeTx` and keeps the kind
  check; `TestRecordNoteSourceKindConflict` covers it.
- Masking happens before the hash and before the store; no record text reaches error messages.
- Validation reports every bad field with field names and limits that match data-model.md.
- Test-first order (T002 then T003, T004 then T005) is visible in the commits; fixtures live in
  `internal/outcome/testdata/notes/`.
- `NoteAnswer.Project` has no `omitempty`, so `""` is sent for a record without a project, as the
  contract says.

REVIEW_RESULT: critical=0 warning=3 info=4 report=specs/022-manual-notes-cli/reviews/phase-2-workflow-kit-review.md

## Follow-up (phase-runner)

- HIGH `NoteHash` raw type and MEDIUM untrimmed text: fixed in `fix(t005): hash the stored form of a note`.
  `NoteHash` now hashes the stored form (empty type → `note`, trimmed lower-case project, trimmed
  text). New test: `TestNoteHashStoredForm`. The LOW project-case finding is fixed by the same change.
- MEDIUM: a note without tags gets no entities, so it does not link to cards of the same project.
  Open; check against FR-008 in Phase 3.
- Other LOW findings: accepted as is.
