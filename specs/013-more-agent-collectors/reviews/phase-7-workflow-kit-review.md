# Code Review: Phase 7

**Date**: 2026-12-02
**Feature**: specs/013-more-agent-collectors
**Scope**: git diff 013-more-agent-collectors...HEAD (branch phase/7-013-more-agent-collectors, tasks T030–T034)
**Files reviewed**: 5 (`internal/collector/codex/items.go`, `legacy_test.go`, `secrets_test.go`,
`safety_test.go`, `format_test.go`), plus the callers in `parse.go`, `fixtures_test.go`,
`collector_test.go`, `internal/app/collectors.go` and `internal/collector/claudecode/build.go`
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 5 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Legacy exec and patch events are not skipped in item-stream mode: possible double count (FR-015a)

- **Category**: Correctness
- **File**: `internal/collector/codex/parse.go:185`, `internal/collector/codex/items.go:154`
- **Problem**: Before T033, `exec_command_end` and `patch_apply_end` reached `mapEvents` and gave no
  events. T033 maps them in every mode. In item-stream mode only `user_message` and
  `agent_message` are skipped (`parse.go:181`). The code follows contract row 19 and research R3
  exactly, so this is not a contract violation. But in a file that has `item_completed` lines,
  every command and file change is already present as a `CommandExecution` or `FileChange` item.
  A legacy exec or patch event in such a file can only add a second copy: a second `[Bash: ...]`
  marker, a second `TOOL ERROR` tail, a second commit count for `git commit`, and inflated run
  digest counters. That breaks FR-015a ("use it only once in the segment text and in the
  statistics"). The real Codex Desktop sample (research R2) has no legacy exec or patch events, so
  the risk is for a CLI version or a persistence mode that writes both streams. No test covers a
  file with an `item_completed` line and a later `exec_command_end` or `patch_apply_end`, so
  neither the current behavior nor a guard is proven.
- **Recommendation**: The cheapest guard is the one the message types already use: in
  `parseEventMsg`, return `LineIgnored` for `exec_command_end` and `patch_apply_end` too when
  `p.itemStream` is true (one case label). It needs a one-line change in contract row 19 and
  research R3, and a test that mirrors `TestLegacyMessagesAfterItemStreamCountOnce` and
  `TestLegacyMessagesInLaterPassCountOnce` with an `exec_command_end` and a `patch_apply_end`.
  Dedupe by `call_id` is not cheap: `call_id` is not decoded today, and research R3 says the ids
  differ between the streams. `plan_update` has the same open question (phase 6 review). Decide
  before the T041 real CLI sample closes the legacy mapping.

### [INFO] Legacy end events may lack the command and the changes in real files

- **Category**: Spec compliance
- **File**: `internal/collector/codex/items.go:154`
- **Problem**: Possible problem. The mapping reads `command` from `exec_command_end` and `changes`
  from `patch_apply_end`. In some older Codex CLI versions these fields exist only on the matching
  `*_begin` events. Then a legacy command gives an empty `[Bash: ]` marker and a patch gives no
  `[Edit ...]` marker at all. Research R3 marks the legacy mapping as synthetic and T041 asks for a
  real CLI file, so this is a known open point, not a defect of T033.
- **Recommendation**: When the T041 sample arrives, check where `command` and `changes` live. If
  they are on the begin events, keep them per `call_id` in the parser state (bounded map) and use
  them at the end event.

### [INFO] Secrets test does not seed the new legacy fields

- **Category**: Test quality
- **File**: `internal/collector/codex/secrets_test.go:195`
- **Problem**: `secretRollout` puts secrets only into item-stream lines. The fields that T033 adds
  (`stdout`, `stderr`, `aggregated_output` of `exec_command_end`, `stderr` of a failed
  `patch_apply_end`) and the `stderr` of a failed `FileChange` item get no seeded secret. The
  risk is low: these texts go into the same `tool_result` block and the same redaction step in the
  engine, so a leak path would need a new code path. File bodies (`content`, `diff`) are never
  decoded (`itemLine` has no field for them), and `TestLegacyPatchHasNoFileBody` proves it.
- **Recommendation**: Optional: add one legacy session (failed `exec_command_end` with a secret in
  `stderr`, failed `patch_apply_end` with a secret in `stderr`) to the secrets loop.

### [INFO] Title check is weak for the long secret types

- **Category**: Test quality
- **File**: `internal/collector/codex/secrets_test.go:211`, `internal/collector/codex/secrets_test.go:265`
- **Problem**: The title is the first user text cut to 120 runes (`claudecode/build.go:314`). The
  prefix is 29 characters, so for `jwt` and `private_key` the seeded value does not fit. If title
  redaction broke, the title would hold only part of the value, and
  `strings.Contains(it.Title, leak)` with the full value would not see it. The shorter types still
  catch a broken title redaction, so the test as a whole still fails.
- **Recommendation**: Optional: also check that the title holds no 12-character slice of a leak, or
  put the secret first in the first user text.

### [INFO] Secret values are not stable between runs

- **Category**: Test quality
- **File**: `internal/collector/codex/secrets_test.go:33`, `internal/collector/codex/secrets_test.go:246`
- **Problem**: The comment says the values "stay stable", but `secretSeed` is a global counter and
  the loop iterates over a map. The order of calls, and so every value and the cwd type per session,
  change from run to run. A rare failure (for example a `high_entropy` value under the entropy
  threshold) would be hard to reproduce.
- **Recommendation**: Iterate over sorted type names, or derive the seed from the type name.

### [INFO] "No format warning" in the unknown-items test is vacuous

- **Category**: Test quality
- **File**: `internal/collector/codex/format_test.go:163`
- **Problem**: The fixture has 10 lines, under the engine minimum of 20 lines for the drift check,
  so no warning can come from this run. The real check that the unknown `event_msg` type does not
  count is `res.Unrecognized != 1` at line 147, which is correct and strong.
- **Recommendation**: Optional: remove the warning assertion or reword its comment, so it does not
  look like a proof of the 20% rule.

### [INFO] Control session in the exclusion test can pass with no segments

- **Category**: Test quality
- **File**: `internal/collector/codex/safety_test.go:160`
- **Problem**: The control loop only checks that no control segment is `excluded`. When the
  control session has no segments (for example after a broken parse), the loop runs zero times and
  the test passes. The exclusion test then does not prove that the filter is selective.
- **Recommendation**: Require at least one control segment and require that none is `skipped`.

## Positives

- Legacy text shape: `TestLegacyStreamTextEqualsItemStream` compares the full segment texts of a
  legacy session and its item-stream twin with `slices.Equal`, and also checks fixed markers. A
  broken legacy mapping fails it. `legacyEvents` reuses `eventBuilder`, `commandText`,
  `fileChange` and `isInjected`, so the shapes cannot drift apart.
- File bodies: `itemLine` decodes only `changes[path].type`, so `content` and `diff` never reach an
  event; covered by `TestLegacyPatchHasNoFileBody` and the `fileBodyMarker` check of the secrets
  test.
- Size: legacy output is bounded by the reader limit (`maxLineBytes`, 32 MB per line); the engine
  keeps only the last 20 lines of a failed result and drops successful output.
- FR-015a for messages: `TestLegacyMessagesAfterItemStreamCountOnce` and
  `TestLegacyMessagesInLaterPassCountOnce` (later pass with the stored `item_stream` flag, real
  store, appended file) prove each message counts once.
- Secrets (FR-019, SC-005): 10 types built from parts at run time; checked in segment text, title,
  `meta_json`, projects, warnings and a captured log; the broken line with a secret is included;
  `Redactions` equals the marker count per segment, with a guard that some redaction happened.
- Safety (FR-010, SC-007, FR-017a, FR-018): the deleted-file test keeps item id, segment id and
  status and the card; exclusion covers `exclude_cwd` (with a sub-folder), the LLM work folder
  (wired in `internal/app/collectors.go:220`) and `exclude_projects_glob`; the non-interactive test
  compares segment kinds, statuses, title, project and client meta.
- Drift (FR-020, FR-021, SC-008): exact parse-error and unrecognized counts, `Partial` false, kept
  read position, exactly one warning with the exact numbers-only message and no collected text.
- FR-026: the diff touches no file in `internal/collector/claudecode`; Claude Code output is
  unchanged.
- Test hygiene: `os.MkdirTemp("", "kb")` for homes, `Getenv` map (no real home), no ports, no
  external programs, UTC fixture time and injected clocks.

## Fixed after this review

Test-only commit by the phase runner, after this report:

- INFO (no secrets in the legacy output fields): fixed. Every secret type is now also seeded in a
  failed legacy `exec_command_end` (command, stdout, stderr, aggregated output) and a failed
  `patch_apply_end` (stderr and the change content). No leak was found.
- INFO (secret values not stable): fixed. The seed is reset per test and the types run in sorted
  order.
- INFO (the control session can pass with zero segments): fixed. It must have at least one
  segment, and none of its segments is skipped or excluded.

Not changed, left for a user decision:

- WARNING (`exec_command_end` and `patch_apply_end` are not skipped in item-stream mode): the
  code follows contract row 19 and research R3. Skipping them would lose commands if a Codex
  version writes `item_completed` lines only for messages. The real samples of T041 must show
  whether both kinds appear for the same call. Then the contract and the code change together.

The counts in the line below are the counts of this review, before these fixes.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/013-more-agent-collectors/reviews/phase-7-workflow-kit-review.md
