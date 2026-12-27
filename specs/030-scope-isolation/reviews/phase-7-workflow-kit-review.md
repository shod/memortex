# Code Review: Phase 7 (Polish)

**Date**: 2026-11-28
**Feature**: specs/030-scope-isolation
**Scope**: git diff 030-scope-isolation...HEAD (commits ecbc87e, f09d4f5, 1318045)
**Files reviewed**: 4 (`docs/design/architecture.md`, `docs/features.md`, `docs/team-scope.md`, `internal/app/scope_redact_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Out of scope: the uncommitted changes in `docs/prd.md` and `docs/intent.md` and the untracked docs files.
The missing `docs/prd.md` part of T038 is a user decision and is not a finding. T036 needs no change
(`TestPerfSearchScopeP95` exists in `internal/search/perf_test.go:226`). T040 (manual) did not run.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 2 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The documented `search` example puts `--scope` after the query, and the CLI then ignores the flag

- **Category**: Correctness
- **File**: `docs/team-scope.md:95` (also `docs/features.md:147`)
- **Problem**: The CLI parses command flags with the standard `flag` package (`internal/app/cli.go:281`).
  The parser stops at the first argument that is not a flag. `buildSearchQuery` then joins all the rest
  into the query text (`internal/app/search.go:84`). So `memortex search "deploy" --scope team` searches
  the text `deploy --scope team` with the default scope `all`. The user asks for team cards only and gets
  personal cards too, with no error. The tests use the working order (`--scope team` before the query,
  `internal/app/search_scope_test.go:88-90,109`). The usage row `search <query> [--scope ...]` in
  `features.md` shows the same wrong order. Note: `specs/030-scope-isolation/quickstart.md:37,38,45,52`
  (not in this diff) has the same order, so the manual check T040 can give a false result.
- **Recommendation**: Put the flag before the query in the docs: `memortex search --scope team "deploy"`
  and `search [--scope personal|team|all] <query>`. Fix the quickstart steps the same way before T040.
  Optionally open a backlog issue to accept flags after the query in the CLI.

### [WARNING] The example problem line in the user guide is not a real message

- **Category**: Spec compliance
- **File**: `docs/team-scope.md:82`
- **Problem**: The guide shows `pattern "github.com/*" is wider than host/owner/*`. The real text of a
  pattern with fewer than 3 segments is `pattern "github.com/*" is too wide: it needs at least 3 segments
  (host/owner/repository)` (`internal/bundle/pattern.go:19`). The status prints it as
  `! bundle error: <file>:<line>:<column>: <message>` (`internal/app/status.go:562`). The `! bundle error:`
  prefix and the position format in the guide are correct; only the message is invented.
- **Recommendation**: Copy the real message text from `pattern.go:19` into the example.

### [WARNING] "The repository that holds the bundle is always `team`" contradicts the fail-closed rule

- **Category**: Spec compliance
- **File**: `docs/team-scope.md:64` (also `docs/features.md:247`, `docs/design/architecture.md:288-289`)
- **Problem**: The bundle repository is `team` only while the snapshot is `ok` (research R6).
  `repoTarget` returns `personal` with the reason `allowlist invalid` for an invalid bundle before the
  bundle-repository check (`internal/app/scope.go:353-357`), and `bundleRoot` is set only for
  `StateOK` (`internal/app/scope.go:324-329`). The word "always" in the guide is false, and the guide
  itself says later that an invalid bundle makes every item `personal` (`docs/team-scope.md:87-88`).
  `features.md:247` has no condition. The sentence in `architecture.md:288-289` ("... or when the
  repository holds the bundle itself") can be read as "also without a valid bundle".
- **Recommendation**: Write "The repository that holds the bundle is `team` while the bundle is valid."
  in all three places.

### [INFO] The skip-parse description in the architecture doc is not exact

- **Category**: Maintainability
- **File**: `docs/design/architecture.md:302-303`
- **Problem**: The doc says that the runner "skips the parse and checks them again after the run". The
  code fingerprints the files (size, modification time, SHA-256) before the parse and again right after
  the parse. It caches the snapshot only when both fingerprints are equal and the state is `ok`
  (`internal/app/scope.go:209-227`). An invalid bundle is never cached and is parsed every cycle.
  "Again after the run" describes a different step.
- **Recommendation**: Write: "If the size, the modification time and the hash of both files did not
  change since the last valid parse, it skips the parse. An invalid bundle is parsed every cycle."

### [INFO] The guide does not say that `bundle.folders` values must be absolute paths

- **Category**: Spec compliance
- **File**: `docs/team-scope.md:31`
- **Problem**: The config loader rejects a relative value with
  `bundle.folders.<name> must be an absolute path` (`internal/config/config.go:431`). The guide says only
  "a local path". The example value is absolute, so the example works.
- **Recommendation**: Write "maps each folder name in `sources.yaml` to an absolute local path".

### [INFO] "New sessions in an allowlisted repository become team" omits the touched-files rule

- **Category**: Spec compliance
- **File**: `docs/team-scope.md:110`
- **Problem**: A session is `team` only when its working-folder repository is `team`, every touched
  repository is `team` and no touched file is outside a repository (`data-model.md:90`,
  `items.touched_outside`). A user who reads one file outside the repository sees a `personal` session
  and has no explanation. The general rule "strictest scope of its sources" is at line 13, but it names
  only derived items.
- **Recommendation**: Add one sentence: "A session that also touches a file in a personal repository or
  outside any repository stays `personal`."

### [INFO] The origin part of the redaction test passes through normalization, not through the redactor

- **Category**: Test quality
- **File**: `internal/app/scope_redact_test.go:106-117`
- **Problem**: The test cannot pass vacuously: step 1 asserts that the row holds `origin=github.com/acme/kb`
  and `new_scope=team`, and step 2 asserts a `[REDACTED:` marker in the scope tables, the log and the
  status text, so the token-bearing problem really reaches every checked output. But the token in
  `https://<token>@github.com/acme/kb.git` is removed by `gitrepo.NormalizeOrigin`
  (`internal/gitrepo/normalize.go:33`) before `redact.Secrets()` runs on the origin
  (`internal/app/scope.go:364`). The redactor call on the origin is not exercised. Also, the
  `status --json` check has no positive marker check, and `GET /status` is not in this test (it is
  covered with a seeded state by `TestStatusScopeTokenMaskedJSON`, `internal/app/status_scope_test.go:322`).
  The end-to-end property (no raw token in tables, log or status) is proven.
- **Recommendation**: Optional: rename the comment to say that normalization removes the user part, or
  add a positive `[REDACTED:` check for the JSON body. No change is required for T037.

### [INFO] Possible: the Phase 7 task boxes are not checked in tasks.md

- **Category**: Maintainability
- **File**: `specs/030-scope-isolation/tasks.md:144-149`
- **Problem**: Possible: T036-T039 are done on this branch, but their boxes are `[ ]`. phase-runner may
  check them at merge time.
- **Recommendation**: Check the boxes of the done tasks when the phase closes. Leave T040 open until the
  manual check runs.

## Verified as accurate

- Config keys `[bundle] path` and `[bundle.folders]`, the relative path rule (`internal/config/template.toml:54-61`,
  `config.go:633`), and the restart rule (the runner gets the values once in `internal/app/run.go:494-495`).
- Timings: first recompute 10 s after start, then every 2 min and on `Wake` (`internal/app/scope.go:24-29,114-135`);
  the collector wakes the runner (`run.go:497-499`). "In about 2 minutes" and "5 minutes or less" agree with
  research R12 and FR-019.
- Fail closed: invalid or missing bundle, missing root and no origin give `personal`; no last valid list
  (`scope.go:352-375`, `internal/bundle/bundle.go:101-117`). Unknown key, bad `version`, missing file make the
  bundle invalid; a rejected pattern is a warning and the state stays `ok` (`bundle.go:150-189`, `pattern.go:16-32`).
- Matching is case-insensitive and both example origins normalize to `github.com/acme/kb` (`normalize.go`, `pattern.go:46-57`).
- Status texts for none, ok, ok with warnings and invalid match `status.go:524-546` and the T031 tests.
- `--scope` default `all` and the values (`internal/app/cli.go:112`).
- R8: old sessions stay `personal`; the guide gives the right reason.
- Migration 0008: `scope` on five tables and the four new tables (`internal/store/migrations/0008_scope.sql`).
- `gitrepo` and `bundle` are imported only by `internal/app` (`scope.go`, `repoprobe.go`); the collector uses
  the `RepoProbe` interface (`internal/collector/claudecode/scope.go:16`).

## Positives

- The redaction test drives the real `scopeRunner` and the real bundle parser end to end, and it has positive
  checks, so it fails if the problem or the row is missing.
- The token is built at run time, so the secrets scanner sees no literal.
- The docs do not describe unbuilt work as ready: MCP scope and client profiles are marked Planned (feature 034).
- The architecture section links the spec, plan, research, data model and contracts instead of copying them.

REVIEW_RESULT: critical=0 warning=3 info=5 report=specs/030-scope-isolation/reviews/phase-7-workflow-kit-review.md

## Resolution

- **W1 (fixed):** `team-scope.md`, `features.md` and `quickstart.md` (4 commands) now put `--scope` before the query. `team-scope.md` warns that a flag after the query becomes query text. The CLI uses the standard `flag` parser, which stops at the first argument that is not a flag.
- **W2 (fixed):** the example problem line in `team-scope.md` now uses the real message of `internal/bundle/pattern.go`.
- **W3 (fixed):** `team-scope.md`, `features.md` and `architecture.md` now say that the bundle repository is `team` only while the bundle is valid.
- **I1 (fixed):** `architecture.md` now describes the skip-parse rule as the code does it.
- **I2, I3 (left for later):** the guide does not say that `bundle.folders` values are absolute paths, or that a session that touches a personal repository stays `personal`.
- **I4 (left for later):** the origin redactor call is not exercised, because `NormalizeOrigin` removes the user info first. The test still proves that no token gets out.
- **I5 (no change):** phase-runner marks the tasks at the end of the phase.
