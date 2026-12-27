# Code Review: Phase 2

**Date**: 2026-11-12
**Feature**: specs/010-obsidian-export
**Scope**: git diff 010-obsidian-export...HEAD (T002–T009)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Orchestrator decisions in T009 (reviewed)

1. **Correction of the "backslash" and "new line" expected strings** in
   `internal/export/obsidian/yaml_test.go:21` and `:24` — **correct, approved**.
   - The T008 value for "backslash" was the YAML text `k: "a\b"`. In a YAML double-quoted scalar, `\b`
     is the backspace escape, so the value would read back as `a<BS>`, not `a\b`. The new value
     `k: "a\\b"` is the JSON form that R5 requires and reads back as `a\b`.
   - The T008 value for "new line" had a raw line feed inside the quotes. YAML folds that line break
     into a space, so the value would read back as `a b`. The new value `k: "a\nb"` is the JSON form
     and reads back as `a<LF>b`.
   - Both corrections make the tests stricter and match research R5 and task T008 ("strings are
     JSON-quoted ... backslash ... new line"). No test was weakened.
2. **New `Word` constructor** (`internal/export/obsidian/yaml.go:77-91`) — **acceptable, approved**.
   - `contracts/note-format.md` shows `shodbrain: card` (and `entity`, `project`) unquoted, while R5
     says "scalars are written as JSON strings". `Word` resolves this conflict on the side of the
     contract, which is the more specific source. The read-back value is the same string either way.
   - The guard `^[a-z]+$` with a fallback to `Str` keeps card text safe, and both paths have a test
     (`yaml_test.go:43-44`).
   - It is a small addition of API that the tasks did not list. It is justified because T011 needs
     the unquoted form. See the INFO finding on YAML reserved words below.
   - Recommendation: add one sentence to research R5 (or the contract) that marker words are plain,
     so the two documents do not conflict.

## Findings

### [WARNING] Project note names can clash; no uniqueness for projects

- **Category**: Spec compliance
- **File**: `internal/export/obsidian/names.go:115`
- **Problem**: FR-009 requires unique note names, and R7 says "names are unique case-insensitively".
  `projects.name` is not unique in the schema (only `slug` is, `migrations/0001_init.sql:48-49`).
  Two projects named `Scribe` and `scribe` (or `a/b` and `a b`) give the same `ProjectNoteName`, so one
  project note overwrites the other and links point to the wrong note. `Uniquer` covers only entities.
- **Recommendation**: Before Phase 4 (T014–T016), decide how a project name clash resolves (for example
  `<name> (project <id>)` through a `Uniquer`-like claim) and add a test. Note the decision in R7.

### [WARNING] A name that starts with a dot gives a hidden note

- **Category**: Correctness
- **File**: `internal/export/obsidian/names.go:55`
- **Problem**: `sanitize` removes trailing dots, but keeps a leading dot. A card title like
  `.env setup` gives `.env setup (c5).md`, and a slug like `.dotfiles` gives a folder `.dotfiles`.
  Obsidian does not index files and folders whose names start with a dot, so these notes are
  invisible and every `[[...]]` link to them looks unresolved (FR-008, FR-009 "valid as Obsidian
  link targets"). R7 does not cover this case.
- **Recommendation**: Also trim leading dots (or replace a leading dot with `_`) in `baseName`, add
  table cases for card, entity and folder names, and add the rule to research R7.

### [INFO] `Word` accepts YAML reserved words

- **Category**: Correctness
- **File**: `internal/export/obsidian/yaml.go:77`
- **Problem**: `^[a-z]+$` matches `true`, `false`, `null` (and YAML 1.1 `yes`, `no`, `on`, `off`).
  `Word("k", "null")` writes `k: null`, which reads back as null, not as the string. Today only the
  constants `card`, `entity`, `project` use `Word`, so this is a possible problem only.
- **Recommendation**: Fall back to `Str` for these words, or make `Word` accept only a fixed set of
  marker words.

### [INFO] Entity kind goes into the name without the name rules

- **Category**: Correctness
- **File**: `internal/export/obsidian/names.go:106`
- **Problem**: `EntityNoteName` and `Uniquer.Claim` insert `kind` raw. `entities.kind` is free `TEXT`
  with no CHECK constraint, so a kind with `/`, `:` or `]` would give an invalid file name or link.
  Possible problem only; the carder writes known kinds today.
- **Recommendation**: Pass `kind` through `sanitize`, or document that kinds are a closed set.

### [INFO] Windows reserved names with an extension are not prefixed

- **Category**: Correctness
- **File**: `internal/export/obsidian/names.go:85`
- **Problem**: The check matches only the full base name. Windows also reserves forms like `CON.txt`
  and `nul.x`, and `FolderName` returns the slug without a suffix. A slug `con.d` gives a folder
  that older Windows versions reject. Possible problem; R7 lists base names only.
- **Recommendation**: Check the part before the first dot against `reservedNames` as well.

### [INFO] `insideDir` has no test for Windows case or sibling prefixes

- **Category**: Test quality
- **File**: `internal/config/config_test.go:741`
- **Problem**: The only "inside data_dir" case is a Linux path. The case-insensitive drive-letter
  branch, mixed separators, a trailing separator, and a sibling such as `/data/brain2` (must be valid)
  of `insideDir` (`internal/config/config.go:471`) have no test.
- **Recommendation**: Add a small table test for `insideDir` with these cases.

### [INFO] `cmpInt64` and the manual string compare duplicate the standard library

- **Category**: Maintainability
- **File**: `internal/store/export.go:216`
- **Problem**: The module uses Go 1.27. `cmp.Compare` already does what `cmpInt64` and the relation
  branch of the sort function do.
- **Recommendation**: Use `cmp.Compare` (and `cmp.Or`) in the sort function and remove `cmpInt64`.

### [INFO] Phase 2 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/010-obsidian-export/tasks.md:63`
- **Problem**: T002–T009 are still `- [ ]`, while T001 is `- [x]`. Possible only: phase-runner may
  mark them after the review.
- **Recommendation**: Mark T002–T009 as done when the phase is merged.

## Positives

- `ExportSnapshot` reads everything in one read transaction with one query per table (R10), returns
  non-nil empty slices, and sorts entity IDs and links deterministically.
- The config validation reuses `classifyRoot` and `keyPosition`, so Windows paths work on Linux CI and
  errors carry the key position with the exact contract messages.
- The name rules follow R7 closely; the table tests cover every forbidden character, reserved names,
  Cyrillic, the redaction marker and the 80-rune word cut.
- The frontmatter writer uses `encoding/json` with `SetEscapeHTML(false)` and no new module
  (Constitution VIII), and the tests check exact output.
- The T009 test corrections make the tests stricter and match R5.

REVIEW_RESULT: critical=0 warning=2 info=6 report=specs/010-obsidian-export/reviews/phase-2-workflow-kit-review.md
