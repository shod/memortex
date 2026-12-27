# Code Review: Phase 3

**Date**: 2026-11-14
**Feature**: specs/022-manual-notes-cli
**Scope**: git diff 022-manual-notes-cli...HEAD (T008-T017, plus `fix(t003)` in `internal/store/note.go` and the `record_note` rule in `internal/mcpserver/middleware.go`)
**Files reviewed**: 25
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 4 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Flags after the note text become part of the text

- **Category**: Correctness
- **File**: `internal/app/note_cli.go:67`
- **Problem**: The command parser uses the standard `flag` package (`internal/app/cli.go:230`), which stops at the first positional argument. `noteCommand` then joins all remaining arguments into the text. So `memortex note "We keep FTS5 only" --decision --reason "out of scope"` exits 0 and stores a **note** whose text is `We keep FTS5 only --decision --reason out of scope`. The user gets no usage error, the type is wrong, the reason is lost, and the record does not appear in `get_decisions`. This is a natural way to type the command, and a stored record cannot be edited or deleted in this feature (spec Assumptions).
- **Recommendation**: In `noteCommand`, refuse (exit 2) a text argument that matches a known `note` flag (`--decision`, `--reason`, `--project`, `--tag`, `--json`, also the `-x` form), or parse the flags interspersed with the text. Add a test in `internal/app/note_cli_test.go` for flags after the text.

### [INFO] The API answer re-derives type and project from the request

- **Category**: Maintainability
- **File**: `internal/app/outcomeapi.go:152`
- **Problem**: `noteRecorder.RecordNote` computes the answer type (empty means `note`) and the project (trim and lower-case) again from the request (lines 152-159). The same normalization already lives in `outcome.NoteRecorder.Record`, `noteType`, `NoteHash` and `BuildNote`. If one place changes, the answer can name a different type or project than the stored card.
- **Recommendation**: Let `outcome.NoteRecorder.Record` return the stored type and project (for example in its result), and build `apiproto.NoteAnswer` from that.

### [INFO] The CLI JSON answer duplicates the MCP structured content shape

- **Category**: Maintainability
- **File**: `internal/app/note_cli.go:104`
- **Problem**: The `--json` output is a hand-built map with the keys `card_id`, `type`, `project`, `duplicate`. The MCP tool uses the unexported struct `noteStructured` (`internal/mcpserver/note.go:23`). The contract says the CLI prints the MCP structured answer, and FR-021 asks for one shared answer data. Two definitions can drift.
- **Recommendation**: Export one struct (or a function that returns it) from `internal/mcpserver` and use it in both the tool and the CLI.

### [INFO] The note duplicate lookup reuses the outcome helper

- **Category**: Maintainability
- **File**: `internal/store/note.go:91`
- **Problem**: The duplicate path calls `existingOutcomeTx` and reads `old.OutcomeCardID`. It works because both look up the card of an item by key, but the names say "outcome" in a note path. A later change to the outcome lookup (for example to also read decision cards) can change note behavior by accident. Possible issue only.
- **Recommendation**: Add a small `existingCardTx` helper (or rename the shared one) that both paths call.

### [INFO] Note event warnings are logged with the "outcome:" prefix

- **Category**: Maintainability
- **File**: `internal/app/outcomeapi.go:116`
- **Problem**: `noteRecorder` reuses `outcomeRecorder.publishCreated`. Its warnings (`outcome: cannot read card for event`, line 98, and `outcome: cannot read projects for events`) also appear for note cards, which makes the daemon log misleading when a note event fails.
- **Recommendation**: Move `publishCreated` to a neutral helper with a prefix parameter, or use a neutral prefix such as `card event:`.

## Positives

- The write path follows the `record_outcome` channel: CLI and MCP only call the daemon API, the daemon is the only writer (FR-004), and nothing is stored when the daemon does not run (FR-010).
- `NoteAnswerText` and `NoteErrorText` are shared by the MCP tool and the CLI, so both give the same texts of the contract.
- The API handler matches the contract statuses (201/200/400/413/503/500), works while paused, and never logs or returns the record text; tests cover each status.
- The secret end-to-end test checks the store, the log, stdout and stderr for every secret kind, including each line of a private key (SC-004).
- The `fix(t003)` change adds project entities from the masked title and summary, so a note without tags can link to cards of the same project (FR-008), with a store test.
- The middleware change keeps "daemon does not run" failures of `record_note` local, the same as `record_outcome`, so no failed report goes to a stopped daemon.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/022-manual-notes-cli/reviews/phase-3-workflow-kit-review.md

## Follow-up (phase-runner)

- WARNING flags after the text: fixed in `fix(t016): refuse a note flag after the text`. A known
  flag after the text now gives exit 2 and stores nothing. New cases in
  `TestNoteCommandUsageErrors`; `contracts/cli.md` names the rule.
- INFO findings: accepted as is (small duplication and naming; no behavior impact).
