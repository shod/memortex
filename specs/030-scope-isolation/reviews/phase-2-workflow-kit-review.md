# Code Review: Phase 2

**Date**: 2026-11-27
**Feature**: specs/030-scope-isolation
**Scope**: git diff 030-scope-isolation...HEAD (commits 014f703..2544b4b; tasks T005-T014)
**Files reviewed**: 28 (all changed files; `internal/bundle/yaml.go` deleted as T010 asks)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context used: tasks.md Phase 2, data-model.md, contracts/bundle-files.md, `.specify/memory/constitution.md`,
AGENTS.md, CLAUDE.md, phase 1 review. Project checks (format, lint, arch, full tests) already passed.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 1 | 0 | 4 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 2 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **0** | **8** |

## Must fix (CRITICAL)

1. An empty `[bundle.folders]` value panics the config loader — `internal/config/config.go:428`

## Findings

### [CRITICAL] An empty `[bundle.folders]` value panics the config loader

- **Category**: Correctness
- **File**: `internal/config/config.go:428` (panic at `internal/config/config.go:571`)
- **Problem**: `validate` calls `classifyRoot(raw.Bundle.Folders[name])` with no empty check.
  `classifyRoot("")` passes the first two `case` tests and then reads `s[0]` at line 571, which panics
  with `index out of range [0] with length 0` (confirmed with the same expression in a scratch program).
  A user config such as `[bundle.folders]` + `team-notes = ''` crashes `Resolve`, so the daemon and the
  CLI stop with a stack trace instead of a `config error: <file>:<line>:<column>` message
  (contracts/bundle-files.md "Errors use the existing format"; constitution IX "never crash the
  daemon"). Every other `classifyRoot` caller (lines 456, 528, 633) checks for an empty string first.
  `bundle.Load` even expects empty values (`local == ""` in `internal/bundle/bundle.go:179`), so the
  input is plausible.
- **Recommendation**: Treat an empty (or blank) value as an error with the key position
  ("must be an absolute path"), or guard `classifyRoot` itself with `if s == "" { return false, false }`.
  Add a `TestBundleFoldersRelative` case with `notes = ''`.

### [INFO] Possible mismatch with git: the last `url` of `[remote "origin"]` wins

- **Category**: Correctness
- **File**: `internal/gitrepo/ini.go:41`
- **Problem**: When `[remote "origin"]` has two `url` lines, git uses the first one for fetch
  (`git remote get-url origin` prints the first). `parseOriginURL` keeps the last one (the doc comment
  says so on line 13). The allowlist can then judge a repository by a different URL than the one git
  shows the user. Rare config, but the scope decision is security-relevant.
- **Recommendation**: Keep the first `url` value, or confirm the choice in research R3 and add a
  fixture line with two `url` values.

### [INFO] Possible: some valid git configs give an error

- **Category**: Correctness
- **File**: `internal/gitrepo/ini.go:35` and `internal/gitrepo/ini.go:53`
- **Problem**: Git accepts a UTF-8 BOM at the start of `.git/config` (an editor on Windows can add it)
  and a variable on the same line as the section header (`[core] bare = false`). Here the BOM makes the
  first line "entry outside a section" and the second form gives "text after section header". The
  result fails closed (error, repository stays personal), but a team repository can then never become
  team, against constitution X (Windows-first) and IX (tolerant input).
- **Recommendation**: Strip a leading `\xEF\xBB\xBF` before the split; optionally parse the rest of a
  header line as a key line. Add a fixture with a BOM.

### [INFO] Possible: `ApplyScope` keeps a stale scope for a repository that is not in the input

- **Category**: Correctness
- **File**: `internal/store/scope.go:249`
- **Problem**: `applyRepoTargets` updates only the repositories listed in `ScopeInput.Repos` and skips
  unknown ids silently (`sql.ErrNoRows` → `continue`, line 253). A `scope_repos` row that the caller
  forgets keeps its old `team` scope, also when the bundle state is `invalid`, so the fail-closed rule
  (FR-017) depends fully on the phase 3 caller (T023) passing every row.
- **Recommendation**: Either force `personal` for rows without a target when `BundleState != "ok"`, or
  document on `ScopeInput.Repos` that it must hold one target per `scope_repos` row and test that in
  T023.

### [INFO] `tableKeyPosition` misses a header with a trailing comment

- **Category**: Correctness
- **File**: `internal/config/config.go:611`
- **Problem**: `strings.Trim(trimmed, "[] \t")` keeps a trailing comment, so `[bundle.folders] # team`
  never matches the table and a relative-path error has no position (`0, 0`). The error is still
  correct, only less helpful.
- **Recommendation**: Cut the header at the first `]` before the compare.

### [INFO] Possible: secret text can survive `NormalizeOrigin` in rare URL forms

- **Category**: Security
- **File**: `internal/gitrepo/normalize.go:69` and `internal/gitrepo/normalize.go:52`
- **Problem**: `stripUser` ends the authority at the first `/`. A password with an unencoded `/`
  (`https://u:pa/ss@host/o/r`) leaves `u:pa` as the host and keeps the secret in the result. A query or
  fragment (`https://host/o/r.git?access_token=...`) also stays in the path, because `.git` is not the
  suffix. The result is stored in `scope_repos.origin` and `scope_changes.source_key`. data-model.md
  says the caller redacts the origin, so this is defense in depth only.
- **Recommendation**: Drop `?` and `#` parts before the path checks, and reject a host that contains
  `:` followed by non-digits in the URL form. Add the two cases to `TestNormalizeOrigin`.

### [INFO] `Cache` keys on the exact path, not on the folder

- **Category**: Performance
- **File**: `internal/gitrepo/cache.go:32`
- **Problem**: T008 describes `Cache` as "map folder → root". The key is the given path, and only the
  start path is stored, not the folders walked on the way up. If the collector passes touched file
  paths, every file in the same folder walks the disk again.
- **Recommendation**: Store each visited folder on the walk, or document that callers must pass
  folders (`filepath.Dir(file)`).

### [INFO] No index on `items.repo_id` and `item_repos.repo_id`

- **Category**: Performance
- **File**: `internal/store/migrations/0008_scope.sql:19` and `internal/store/migrations/0008_scope.sql:26`
- **Problem**: `items.repo_id` (`ON DELETE SET NULL`) and `item_repos.repo_id` (`ON DELETE CASCADE`,
  second column of the primary key) have no index. A delete in `scope_repos` scans both tables. The
  recompute itself does not need them (it scans all items anyway), and this feature does not delete
  repositories yet.
- **Recommendation**: Add the indexes when a repository delete or a per-repository query arrives
  (new migration, forward-only).

### [INFO] The redact contract is documented only on `UpsertScopeRepo`

- **Category**: Maintainability
- **File**: `internal/store/scope.go:44`
- **Problem**: `UpsertScopeRepo` says "the caller redacts them". `ScopeInput` (`BundlePath`, `Message`,
  `Problems`, `ScopeTarget.Origin`) goes to the database too, and data-model.md requires redact for all
  of them, but the type has no such note. The phase 3 caller can miss it (AGENTS.md redact rule,
  constitution II).
- **Recommendation**: Add one line to the `ScopeInput` and `ScopeTarget` doc comments: "All text
  fields must pass internal/redact before ApplyScope."

## Positives

- The recompute is one writer transaction, and every `UPDATE` uses the same `CASE` text in `SET` and
  `WHERE`, so unchanged rows are not written and the second run returns an all-zero result (FR-021),
  as the test proves.
- The item rule checks the source kind (`claude_code`), `touched_outside`, the main repository and every
  `item_repos` row, and treats a NULL `repo_id` as personal (fail closed). Notes, outcomes, profile and
  imported cards have a dedicated test (FR-016).
- Migration 0008 is forward-only, matches `docs/design/schema.sql` (checked by
  `TestMigrationMatchesDesignSchema`), and has an upgrade test from version 7 with data.
- `internal/gitrepo` uses the standard library only, no `exec`, no network (phase 1 follow-up
  confirmed). It handles `.git` files, relative and absolute `gitdir:`, `commondir`, CRLF, and strips
  the user part before anything else; the token test checks that the token is gone.
- `bundle.Load` fails closed on any whole-file problem, keeps line and column from the YAML nodes for
  rejected patterns and folders, reads files through `os.OpenRoot`, and the temporary `yaml.go` blank
  import was removed as planned.
- Test-first order holds for every pair (T005→T006 … T013→T014), and the tests use real values, not
  only "no error".

REVIEW_RESULT: critical=1 warning=0 info=8 report=specs/030-scope-isolation/reviews/phase-2-workflow-kit-review.md

## Resolution

- CRITICAL `internal/config/config.go:428` (empty `[bundle.folders]` value panics): fixed in the phase. An empty or blank value now gives `config error: ... bundle.folders.<name> must be an absolute path` at the key line; `classifyRoot` no longer reads `s[0]` of an empty string. Test: `TestBundleFoldersEmpty`.
- INFO findings: left for later phases or the backlog.
