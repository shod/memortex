# Code Review: Phase 8

**Date**: 2026-11-30
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (T046-T049; 4 commits, 19 files)
**Files reviewed**: 19
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 1 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 2 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **4** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Decisions (judged)

1. T046, no index migration: accepted. The p95 of 43-63 ms is well under the 100 ms budget, and
   the task says to add the index only when the benchmark fails. See INFO 4 for a gap in the
   benchmark itself.
2. T047, mcpserver trusts a masked origin from the resolver: accepted. `.go-arch-lint.yml` forbids
   the import, and the contract of `WithSourceResolver` says the values are already masked. But no
   test proves that the production resolver masks a secret in a path (WARNING 2).
3. T049 resolver fix: no new leak found.
   - `ExplainAnswer` (`internal/mcpserver/explain.go:49`) has no root field. The masked absolute
     path goes only to `st.ExplainScopeSource` as a lookup key. It never reaches the reply, a log
     or an error text.
   - The folder branch gives an empty origin. `liveMatch` then calls the matcher with `""`, and
     `Snapshot.Match` returns no match for an empty origin (`internal/bundle/pattern.go:47`).
     So a folder that the daemon has not stored can never become `team` by a live rule.
   - Under the ceiling `team`, a personal folder, an unknown folder and a missing folder all give
     the same `hidden` reply (`explain.go:211`). The test checks that the reply has no path,
     slash form or base name (`mcp_explain_scope_test.go:41`).
   - The only new visible fact is `indexed: true` for a stored personal folder. A client sees it
     only with a ceiling that includes `personal`, so this is allowed.
   - The change fails closed: a file or subfolder path inside a stored folder gives `personal`.
     This is safe, but it does not match the docs (WARNING 1).
4. T049 tray, team-only with state `none` gives `IconWarning` and `allowlist missing`: accepted.
   It matches FR-032 and the updated `contracts/config-cli-api.md`. The normal mode with `none`
   stays idle, and a test covers this.
5. A broken `sources.yaml` moves all items to personal: accepted, and the test checks it. But the
   doc comment of the test says the opposite (INFO 3).
6. hk typos on Windows: change `hk.pkl` in a narrow way (INFO 6).
7. Docs in `docs/`: accepted. There is no `website/` folder in this branch.

## Findings

### [WARNING] Docs say that `explain_scope` accepts a file path, but folder sources match only the exact root

- **Category**: Spec compliance
- **File**: `docs/mcp-setup.md:220`, `internal/app/mcp.go:153`
- **Problem**: The docs say `path` is "a local folder or file". For a repository, any path inside
  the repository works, because `gitrepo.FindRoot` walks up. For a markdown folder outside git,
  the resolver uses the cleaned path as is, and `ExplainScopeSource` looks for an exact
  `scope_folders.root_path`. So `explain_scope` for `<team folder>\notes\a.md` or a subfolder
  gives `personal` and, under the ceiling `team`, the `hidden` reply. An agent will think that a
  team note is personal. This fails closed, so it is not a leak. But the user guide describes a
  behavior that the code does not have, and no test covers a path inside a folder.
- **Recommendation**: Choose one option.
  - Option A (better for users): in the store, find the longest stored folder root that is a
    prefix of the path, with a separator check. Keep the redact step on the candidate.
  - Option B: change `docs/mcp-setup.md:220` and `docs/team-scope.md:203` to say that a markdown
    folder needs its exact root path.

  With either option, add a test for a file path inside the team folder.

### [WARNING] No test proves that the production resolver masks a secret in a path

- **Category**: Security
- **File**: `internal/app/mcp.go:158`, `internal/app/mcp_scope_wiring_test.go:57`
- **Problem**: T047 tests the server with a fake resolver (`maskedOriginResolver`), because
  mcpserver may not import `internal/redact`. The decision depends on `mcpSourceResolver` masking
  the root and the origin. `TestMCPSourceResolver` checks only `ok`, `origin == ""` and
  `root != ""` for the new folder branch. If someone removes the `redact.Secrets()` call, no test
  fails. Today the root is not in the reply, so the risk is low. But it is a key for the store
  lookup and a future log line or error text can show it.
- **Recommendation**: In `internal/app`, add a test with a short temp dir
  (`os.MkdirTemp("", "kb")`) and a token segment that is built at run time. Check that
  `mcpSourceResolver` gives a root with `[REDACTED:` and without the raw token. Also check a
  repository whose `origin` holds a URL credential. Optional: call `explain_scope` with that path
  through `newMCPServer` and check the reply and the log.

### [WARNING] The end-to-end test over "every data tool" is empty for six of the ten tools

- **Category**: Test quality
- **File**: `internal/app/mcp_scope_tools_e2e_test.go:130`
- **Problem**: `get_project_summary`, `get_decisions` and `find_similar_features` get the project
  `no-such-project`. `about_me` and `list_due` have no positive check. An empty answer always has
  no personal marker, so these calls pass even if the scope filter is not wired for these tools.
  The doc comment says that every data tool is checked. The scope `all` call at line 169 also
  checks only that no personal card is in the reply, not that a team card is in it.
- **Recommendation**: Use the real project slug of the fixture for these three tools. Add a team
  and a personal item for each tool (a decision card, a due item in a team note and in a personal
  note). Check that the team marker is in the reply and the personal marker is not. For the scope
  `all` call under `docs-writer`, also check that `zqrepo1` or `zqfolder1` is present.

### [WARNING] The masking test waits a fixed 300 ms for background reports

- **Category**: Test quality
- **File**: `internal/mcpserver/scope_redact_test.go:168`
- **Problem**: The failure reports and usage posts go out in the background. With a fixed sleep,
  a slow machine can read the record before a report arrives. Then the leak check passes on an
  empty record (false pass). The project already has a known timing flake class
  (`TestAPIEventsSyncAndWarnings`).
- **Recommendation**: Poll until the fake daemon holds the expected count of failure reports and
  usage posts (with a deadline), then check. Or flush the server before the check. Also check that
  the record is not empty, so that the check proves something.

### [INFO] Folder lookup is case-sensitive on Windows

- **Category**: Correctness
- **File**: `internal/app/mcp.go:153`
- **Problem**: The config loader treats markdown paths as case-insensitive on Windows (it
  lower-cases them for the duplicate check, `internal/config/markdown.go:266`). But the stored
  root keeps the config case, and the lookup is an exact `=`. `c:\notes` and `C:\Notes` give a
  different result. This fails closed (personal), so it is not a leak.
- **Recommendation**: On Windows, compare the root with `COLLATE NOCASE` or a lower-cased key.
  Alternatively, document that the path must use the same case as `config.toml`.

### [INFO] The unknown-tool list in the docs is not in code order

- **Category**: Spec compliance
- **File**: `docs/mcp-setup.md:135`
- **Problem**: The server sorts the names: `about_me, explain_scope, find_similar_features, ...`
  (`internal/mcpserver/middleware_test.go:111`). The docs put `explain_scope` after
  `get_decisions`.
- **Recommendation**: Copy the list from the test.

### [INFO] The team-scope tray text says "when a bundle exists"

- **Category**: Spec compliance
- **File**: `docs/team-scope.md:189`
- **Problem**: In team-only mode without a bundle, the tooltip also has a scope line
  (`Team-only. ... allowlist missing`). The bullet at line 197 says this, but the first sentence
  says the opposite.
- **Recommendation**: Write "when a bundle exists or the instance is team-only".

### [INFO] The doc comment of the broken-allowlist test contradicts its check

- **Category**: Test quality
- **File**: `internal/app/status_scope_test.go:593`
- **Problem**: The comment says "the item counts do not change". The test (line 634) correctly
  checks that all items move to personal and that none is deleted.
- **Recommendation**: Write "no item is deleted; every item counts as personal (fail closed)".

### [INFO] The scope benchmark does not check the result, and one doc comment floats

- **Category**: Test quality
- **File**: `internal/mcpserver/bench_test.go:545`, `internal/mcpserver/bench_test.go:444`
- **Problem**: `timeScopedSearch` checks only `err` and `IsError`. A query that returns no card,
  or a filter that drops every card, is fast and passes. The SC-007 measurement is valid only if
  the search returns team cards. Also, the comment `// @created-by T046 // @spec SC-007` at
  line 444 stands alone before the `const` block, so it is not attached to any declaration.
- **Recommendation**: In the warm-up pass, check that the replies hold cards and that every card
  has `scope: team`. Move the tags into the `const` block comment, or remove them.

### [INFO] hk typos on Windows: a narrow fix

- **Category**: Maintainability
- **File**: `hk.pkl:23`
- **Problem**: `batch = true` splits the files by the hk job count. With few jobs, one batch is
  still over the ~8 KB `sh -c` limit, so `mise run check` fails on Windows, while CI passes.
  `HK_JOBS=32` hides the problem only on one machine.
- **Recommendation**: Yes, change `hk.pkl`, but only the `typos` step. Make the step not pass a
  file list through `sh`: set `check = new Command { argv = List("typos") }` (typos reads
  `_typos.toml` and walks the repository itself; it is fast). Keep `shell`, `batch` and the
  other steps as they are. Run it once on Windows and once in CI to compare the file counts.
  If the team wants to keep the hook on staged files only, the second option is to set
  `HK_JOBS` in the `env` of the `check` task in `mise.toml`, with a comment. That option is
  weaker, because it depends on the file count.

### [INFO] The doctor example shows an old schema version

- **Category**: Maintainability
- **File**: `docs/setup.md:274`
- **Problem**: The example `database schema 7 (expected 7)` is from before features 030 and 031
  (FR-01 now names a later schema). The phase changed the next line (`14 tools`), so a reader can
  think that the block is current. This was not introduced in this phase.
- **Recommendation**: Update the number, or write `schema N (expected N)`.

## Positives

- The resolver fix fails closed in every branch: an `Abs` error, an unknown folder and an empty
  origin all give `personal`.
- `explainSource` no longer marks a folder as `repo`, and a stored fact still wins over the live
  rule.
- The new explain tests use the real `mcp` command path (config, profile flag, scope runner) and
  check both a positive team reply and the hidden reply, so an empty answer cannot pass by
  accident.
- T047 builds the secrets at run time, so the source holds no literal token. It checks the reply,
  the failure reports, the usage posts, the log and stderr under both ceilings.
- The benchmark uses `MEMORTEX_PERF_SLACK` and `skipPerfP95InCI`, does not raise a limit, and
  covers the ceiling profile path as well as the explicit argument.
- `TestViewTooltipScopeLocalZone` sets the time zone explicitly and restores it.
- The docs and the PRD FR-50 match the code: fourteen tools, eleven read-only tools, the profile
  error messages, the `scope_warning` rule for `invalid` only, and the status line format
  (`internal/app/status.go:594`).

REVIEW_RESULT: critical=0 warning=4 info=7 report=specs/034-scope-mcp-profiles/reviews/phase-8-workflow-kit-review.md
