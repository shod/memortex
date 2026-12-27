# Code Review: Phase 1

**Date**: 2026-11-28
**Feature**: specs/031-markdown-source
**Scope**: git diff 031-markdown-source...HEAD (commits 41172bd T002, 31c6af1 T003; T001 is a check with no file change)
**Files reviewed**: 31
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 3 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `big.md` "Section One" is above the default 8,000-rune threshold

- **Category**: Test quality
- **File**: `internal/collector/markdown/testdata/large/big.md:24`
- **Problem**: The section "## Section One" goes from line 24 to line 194 and has 11,773 characters. It holds the fenced `##` line (line 88) and the `### Subsection` (line 152). With the default threshold of 8,000 runes (research R6, `markdown.max_segment_chars`), `Split` must cut this section again at blank lines. The result is 5 or more parts. T012 expects "the text before the first heading plus three sections", that is 4 parts. The T012 test then passes only with a threshold above 11,773, close to the 12,000 maximum. The fixture also mixes two cases (section split and paragraph split) in one expectation, so a failure is hard to read.
- **Recommendation**: Make each `##` section of `big.md` shorter than 8,000 runes (for example, remove filler lines from the paragraphs at lines 26-85 and 91-150). Keep the file total above 8,000 characters. Then the T012 case works at the default threshold.

### [WARNING] `noheadings.md` and `hugesection.md` have no paragraph borders to split at

- **Category**: Test quality
- **File**: `internal/collector/markdown/testdata/large/noheadings.md:3`, `internal/collector/markdown/testdata/large/hugesection.md:3`
- **Problem**: Each file has only one blank line (line 2). Lines 3-162 are one paragraph of 11,679 characters. T012 says "`noheadings.md` splits at blank lines into parts of at most `threshold` runes" and "`hugesection.md` splits the section at blank lines". With these files, the blank-line split (R6 step 5) never makes a border inside the long text. Only the last-resort cut at the last space runs. So the tests cannot show that the paragraph split works, and a splitter without the paragraph rule also passes.
- **Recommendation**: Add blank lines every 15-20 lines in both files, so that paragraphs are about 1,000-1,500 characters. Keep a separate case for "one paragraph above the threshold is cut at the last space": a third fixture, or an inline string in `split_test.go`.

### [INFO] No fixture for the `#` and `~~~` cases of T012

- **Category**: Test quality
- **File**: `internal/collector/markdown/testdata/large/big.md:87`
- **Problem**: T012 tests that `#` lines are not split points and that a `~~~` line also opens a fence. `big.md` has no `#` heading and only a backtick fence (line 87). Possible gap: the T012 author must build these inputs inline or the cases stay untested.
- **Recommendation**: Add one `# Title` line and one `~~~` fenced block with a `##` line inside to `big.md`, or note in T012 that these cases use inline strings.

### [INFO] Large fixtures are ASCII only, so runes and bytes are equal

- **Category**: Test quality
- **File**: `internal/collector/markdown/testdata/large/big.md:1`
- **Problem**: The threshold counts runes (R6 step 3). All three `large/` files have only ASCII characters, so a splitter that counts bytes gives the same result. Possible gap in the rune-limit test.
- **Recommendation**: Add one large fixture (or one section of `big.md`) with multi-byte text, for example Cyrillic, where the byte count is above the threshold and the rune count is below it.

### [INFO] No upper-case extension file for the T014 case `A.MD`

- **Category**: Test quality
- **File**: `internal/collector/markdown/testdata/basic/a.md:1`
- **Problem**: T014 tests that `.md` and `.txt` match in any case (`A.MD`). `basic/` has no such file. A file `A.MD` next to `a.md` collides on Windows and macOS (case-insensitive file systems), so it cannot go into the same folder.
- **Recommendation**: In `walk_test.go`, create a file with a different name and an upper-case extension (for example `NOTE.MD`) in the copied temp folder. Or add it to `basic/` with a name that does not collide.

### [INFO] Phase 1 tasks are still open in tasks.md

- **Category**: Spec compliance
- **File**: `specs/031-markdown-source/tasks.md:37`
- **Problem**: T001, T002 and T003 (lines 37-39) still show `- [ ]`. The diff has no change to `tasks.md`. Possible: phase-runner marks the tasks after the review.
- **Recommendation**: Mark T001-T003 as `[X]` when the phase is merged, if phase-runner does not do it.

### [INFO] The rumdl exclusion cites an approval that the repository does not record

- **Category**: Maintainability
- **File**: `.rumdl.toml:9`
- **Problem**: AGENTS.md says a check exception needs a human decision. The new exclusion (line 15) is narrow (one folder) and has a reason, and the comment says "approved 2026-11-28". The review cannot find that decision in the spec, plan or tasks. Possible: the approval happened in chat.
- **Recommendation**: Confirm the approval with the user, or add one line about the exclusion to `plan.md` (Constitution check or Complexity tracking).

## Notes

- T001 check: `spec.md` FR-003 (line 219) names the card exchange folder (feature 020), and FR-027 (line 279) says a move writes a log line and adds no scope change record. The spec has one commit (5b5a247, 2026-11-28), so it did not change after that date. T001 passes.
- The review did not run `mise run check`. The skill allows only read-only git commands.
- Secret fixtures: `AKIAIOSFODNN7EXAMPLE` matches the `aws_key` rule in `internal/redact/fixed.go:19` in the body, the frontmatter value and the file name (the `-` after the key is a valid border). The fixtures therefore test masking as intended. It is the public AWS documentation example key, so it is not a real secret.
- Commit types: the fixture commit uses `feat(t003)`. `test:` describes test-only content more exactly. This is not a rule violation, because commitlint accepts both.

## Positives

- `testdata/.gitattributes` with `* -text` keeps CRLF, mixed line ends, the BOM and NUL bytes exactly. `git ls-files --eol` shows `i/crlf` and `i/mixed` in the index, as needed for the R6 normalization tests.
- `copyFixture` solves the "git cannot store `.git`" problem in a clean way (`dot-git` rename). It uses `t.TempDir()`, so the tests never touch the repository folder. It uses safe file modes (0o750, 0o600) and has its own test.
- All fixtures from the T003 list exist with the requested properties: `broken.md` has invalid YAML on line 3, `only-fm.md` has no body, `bin.md` has NUL bytes, `latin1.md` has a lone 0xEF byte, and `spaces.txt` has only white space.
- `doc.go` is short, references the research IDs (R5-R16) instead of copying text, and puts the package inside the existing `collector` component (`internal/collector/**` in `.go-arch-lint.yml`).
- The rumdl exclusion is narrow, follows the pattern of the existing entries, and gives a reason.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/031-markdown-source/reviews/phase-1-workflow-kit-review.md
