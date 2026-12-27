# Code Review: Phase 3

**Date**: 2026-11-11
**Feature**: specs/018-mcp-agent-tools
**Scope**: git diff 018-mcp-agent-tools...HEAD (tasks T011–T021)
**Files reviewed**: 15
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 3 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Cards without a project form a group with an empty name

- **Category**: Spec compliance
- **File**: `internal/mcpserver/agenttools.go:164`
- **Problem**: The candidate SQL keeps cards with `project_id IS NULL` when it excludes a project
  (`internal/store/candidates.go`, `c.project_id IS NULL OR ...`). `search.Result.Project` is then `""`.
  `findSimilarTool` groups by `r.Project`, so it makes a group with `project: ""`.
  `formatSimilarText` then prints a line that is only `:` (`internal/mcpserver/format.go:200`).
  FR-030/FR-033 ask for similar work in OTHER projects, grouped by project. A card with no project
  is not "another project", and the empty header is not in the contract text format.
- **Recommendation**: Skip results with an empty project in `findSimilarTool` (or filter
  `project_id IS NOT NULL` for this tool). Add a test with a card that has no project.

### [WARNING] The card type filter of find_similar_features is not proven by a test

- **Category**: Test quality
- **File**: `internal/mcpserver/similar_test.go:65`
- **Problem**: `TestFindSimilarOtherProjects` checks that every card has an allowed type. But the T002
  fixture has no `note` card about "login" in `scribe` or `tripbot`. So the check passes even if
  `Types: similarTypes` is removed. FR-031 (types `task`, `error_fix`, `decision`, `run`, `outcome`)
  has no test that can fail.
- **Recommendation**: Add a card of type `note` (or `session`) about "login" in another project, and
  assert that it is not in the answer.

### [WARNING] The default limit of 7 is not proven by a test

- **Category**: Test quality
- **File**: `internal/mcpserver/similar_test.go:118`
- **Problem**: Only 3 cards about "login" exist outside `stargazer`. The check `n < 1 || n > 7`
  passes even with no default limit. Acceptance scenario 4 says "at most 7 cards in total". The cut
  across several groups (total, not per group) is also not tested with more than 7 matches.
- **Recommendation**: Seed more than 7 matching cards in two or more other projects. Assert exactly
  7 cards in total by default, and the group order by best score after the cut.

### [INFO] The working-folder option overrides an explicit WithCurrentProject

- **Category**: Correctness
- **File**: `internal/app/mcp.go:83`
- **Problem**: `newMCPServer` appends `WithCurrentProject(slug)` after the caller options. Options run
  in order, so a caller option `WithCurrentProject` is overwritten by the cwd value. No caller passes
  it today, so this is a possible problem only.
- **Recommendation**: Add the cwd option before the caller options, so an explicit option wins.

### [INFO] An empty project argument gives the unknown-project error

- **Category**: Spec compliance
- **File**: `internal/mcpserver/agenttools.go:44`
- **Problem**: `project: ""` or only spaces gives `unknown project ""; known projects: ...`. The contract
  says `project` is required. A clear input error (like `invalid project: ...`) is possibly better.
  The contract does not define this case.
- **Recommendation**: Decide the text for an empty `project` and add it to the contract and a test.

### [INFO] Text parts not in the contract

- **Category**: Spec compliance
- **File**: `internal/mcpserver/format.go:160`
- **Problem**: A project with 0 cards prints `No cards yet`. The `Agreements:` header
  (`format.go:168`) and the `Technologies:` line are left out when the lists are empty. The contract
  does not show these cases. This is added behavior without a contract line.
- **Recommendation**: Add these cases to `contracts/mcp-tools.md` so the text stays stable.

### [INFO] tasks.md T015 text does not match research R11

- **Category**: Spec compliance
- **File**: `specs/018-mcp-agent-tools/tasks.md:68`
- **Problem**: T015 says `C:\Projects\stargazer\lib` gives `stargazer`. The code and the test
  (`internal/app/mcp_test.go:101`) give `lib`, on purpose: R11 uses the same project rule as the
  collector. The task text is out of date.
- **Recommendation**: Update the T015 text to say `lib` and name R11.

## Positives

- Agreements use one SQL query (`pinned = 1 OR card_type = 'decision'`, ordered `pinned DESC`), so a
  pinned decision card never appears twice (`internal/store/agentread.go:89`).
- All summary queries filter by `project_id` and `namespace`; the 30-day window uses the fixed-width
  `formatTime` text, so the string compare is correct; `LIMIT` is applied in SQL.
- The tool checks the project namespace before the summary and falls back to the unknown-project
  error (`internal/mcpserver/agenttools.go:46`).
- `find_similar_features` cuts to `limit` in score order before grouping, so groups are ordered by
  their best card and the total is never above `limit` (R13).
- `currentProjectSlug` masks the cwd with `redact` before `store.ProjectFromCwd`, and the test proves
  that a secret never reaches the slug (`internal/app/mcp_test.go:91`).
- `search_context` uses the same handler as `search`; the test compares text and structured content
  for five argument sets.
- `closestSlugs` has a table test and a tool test for the 5-slug cap and the tie order.

## Fix round

- The three WARNING findings are fixed in commit `4d28fc5`:
  - `find_similar_features` drops cards with no project before the limit cut.
  - New tests: `TestFindSimilarDropsNoProjectCards`, `TestFindSimilarTypeFilter`,
    `TestFindSimilarDefaultLimit`.
- The T015 task text now says `C:\Projects\stargazer\lib` gives `lib` (research R11).

REVIEW_RESULT: critical=0 warning=3 info=4 report=specs/018-mcp-agent-tools/reviews/phase-3-workflow-kit-review.md
