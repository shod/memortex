# Tiny Fix: Count unread content in the MCP usage report

**Date**: 2027-01-02
**Type**: fix
**Branch**: feat/mcp-usage-report
**Scope**: small

## What

Fix the two warnings of the
[review of the usage report](../270102-mcp-usage-report/reviews/phase-1-workflow-kit-review.md).
The report must count a line whose content list it cannot decode. A test must cover a file that the
report cannot read. Refines requirement 7 of the
[first spec](../270102-mcp-usage-report/spec.md); covers AC-FR-01.

## Root Cause

- `blocks` in `scripts/mcp-usage-report/scan.go` returns `nil` both for a content without blocks and
  for a list that does not decode. `assistant` and `user` cannot see the difference, so the line is
  lost and "skipped lines" stays 0. To reproduce it, write an `assistant` line with a memortex call
  and a second block whose `text` is an object.
- `scan` finds and reads the files in one function. The walk gives only files that exist, so a test
  for Windows and Linux cannot give a worker a file that fails to open.

## Context

| File | Role |
|------|------|
| `scripts/mcp-usage-report/scan.go` | Change — `blocks`, its callers, a split of `scan` |
| `scripts/mcp-usage-report/main_test.go` | Change — two tests |
| `scripts/mcp-usage-report/main.go` | Context — `write` prints both counts |

## Requirements

1. A line of type `assistant` or `user` whose `message.content` is a list that does not decode is
   skipped as a whole and adds 1 to the skipped lines. It adds no call, no answer and no active
   period. The next lines of the file are read as usual.
2. A content that is a string, is `null` or is missing is a normal case. It is not counted.
3. The content of a `tool_result` that does not decode stays an unreadable answer, as now. It does
   not add a skipped line.
4. A file that cannot be opened adds 1 to the skipped files. The other files are read, and the
   output shows both the good session and the count.
5. The output for the files that the report reads now does not change.

## Plan

1. Move the part of `scan` that starts the workers and collects their results into a function that
   gets the root and the paths. `scan` calls it. The behavior does not change.
2. Test this function with one good file and one path that does not exist, and check the text that
   `write` prints. Add the test for the bad content list.
3. Let `blocks` tell its callers that a list did not decode. Count the line in `assistant` and `user`.

## Out of Scope

- The three INFO findings of the review.
- A partial read of a line with one bad block.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
