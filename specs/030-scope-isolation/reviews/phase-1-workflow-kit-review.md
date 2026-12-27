# Code Review: Phase 1

**Date**: 2026-11-27
**Feature**: specs/030-scope-isolation
**Scope**: git diff 030-scope-isolation...HEAD (commits bf63687, 94689a9, 77cd2d0, 8bbdf6f; tasks T001-T004)
**Files reviewed**: 39 (go.sum excluded as a lock file; checked only for the expected `go.yaml.in/yaml/v3 v3.0.6` lines)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context used: spec.md, plan.md (Complexity Tracking: `gitrepo`, `bundle` and `go.yaml.in/yaml/v3`
approved by the owner on 2026-11-27), tasks.md Phase 1-2, contracts/bundle-files.md,
`.specify/memory/constitution.md`, AGENTS.md, CLAUDE.md.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Temporary blank import has no removal step in T010

- **Category**: Maintainability
- **File**: `internal/bundle/yaml.go:6`
- **Problem**: The file holds only `import _ "go.yaml.in/yaml/v3"` to keep the module a direct
  requirement until T010. The comment says so, but T010 in `specs/030-scope-isolation/tasks.md:54`
  does not say to delete this file. If T010 imports the parser in `bundle.go`, this file stays as
  dead code with a redundant blank import.
- **Recommendation**: Delete `internal/bundle/yaml.go` in T010 when `bundle.go` imports the parser,
  or add that step to the T010 text so the task coder does not miss it.

### [INFO] Fixture helper differs from the literal T003 text (documented)

- **Category**: Spec compliance
- **File**: `internal/gitrepo/fixture_test.go:16`
- **Problem**: T003 (`tasks.md:37`) says the token fixture holds `ghp_` + 36 letters and that the
  helper rewrites `gitdir:` paths to absolute paths. The implementation stores a `{{TOKEN}}`
  placeholder (replaced at copy time, so the secret scanner does not flag the file) and rewrites only
  the worktree `gitdir:` (`{{MAIN}}`); the submodule `gitdir:` stays relative on purpose
  (`fixture_test.go:21-23`). Both choices are sound and are explained in the code, and T008 must
  support relative and absolute `gitdir:` anyway. The task text and the code now disagree.
- **Recommendation**: No code change. Optionally update the T003 wording in tasks.md so a later
  reader does not see a mismatch.

### [INFO] Possible gap: no fixture with a Windows backslash `gitdir:`

- **Category**: Test quality
- **File**: `internal/gitrepo/fixture_test.go:95`
- **Problem**: The worktree `gitdir:` is written with `filepath.ToSlash`, so the fixtures cover only
  forward slashes (the form git itself writes). T007 (`tasks.md:51`) asks for "Windows paths with
  backslashes and a drive letter in `gitdir:`" (constitution X). No Phase 1 fixture provides that
  case.
- **Recommendation**: In T007, build the backslash and drive-letter `gitdir:` case inside the test
  (for example, write a `.git` file with `filepath.FromSlash` / a literal `C:\...` path into a copy of
  the `worktree` fixture).

### [INFO] Possible gap: no fixture for a bad `bundle.yaml` (`version` or `id`)

- **Category**: Test quality
- **File**: `internal/bundle/testdata/bad-version/bundle.yaml:1`
- **Problem**: Every fixture has the same valid `bundle.yaml` (`version: 1`, `id: test-team`). The
  `bad-version` fixture breaks only `sources.yaml`. The contract (`contracts/bundle-files.md`) and
  T010 require `bundle.yaml` `version: 1` and an `id` that matches `[a-z0-9][a-z0-9-]{0,62}`, and an
  unknown key in `bundle.yaml` is an error. No fixture and no listed T009 case covers a bad
  `bundle.yaml`. This matches the T004 text, so it is not a Phase 1 defect.
- **Recommendation**: In T009, add cases (fixtures or temp files) for `bundle.yaml` with
  `version: 2`, a missing or invalid `id`, and an unknown key.

### [INFO] "Standard library only" for `gitrepo` is not enforced by arch lint

- **Category**: Maintainability
- **File**: `.go-arch-lint.yml:102`
- **Problem**: The comment says `gitrepo` is "standard library only by design", but the rule sets
  `anyVendorDeps: true`, and the global `allow.depOnAnyVendor: true` (line 7) allows vendor imports
  anyway. The leaf rule (no project dependencies) is enforced, because there is no `mayDependOn`.
  The stdlib-only rule depends on review only. This matches sibling leaf components (`store`,
  `redact`, `platform`), so it is consistent with the project.
- **Recommendation**: No change needed now. Check in the T008 review that `internal/gitrepo`
  imports only the standard library (no `exec`, no network, per T008).

## Positives

- The new components follow the approved plan exactly: both are leaves with no `mayDependOn`, each
  line has a reason and the approval date, and `app` already has `anyProjectDeps: true`, so T001 needs
  no `app` change.
- The T002 commit body records the reason for the dependency (FR-007, feature 032, license, pure Go,
  research R4) as T002 asks. `go.yaml.in/yaml/v3` is in the direct `require` block.
- `copyFixture` is careful: it renames the deepest `dot-git` entries first, uses restrictive
  permissions (`0o750`, `0o600`), and writes a file only when a placeholder changed.
- The token placeholder keeps a secret-like string out of the repository, and the fake token is built
  at run time in one place (`fakeToken`), so redaction tests in later tasks can reuse it.
- The fixtures exercise real edge cases: `multi-remote` puts `fork` before `origin`, origins use mixed
  case (`Acme/KB`), `worktree` has `commondir = ../..`, `submodule` has its own origin, and `bad-yaml`
  breaks exactly on line 3 as T004 asks.
- `wide-pattern` gives exactly the three rejected patterns that T009 expects (fewer than 3 segments,
  and `*` outside the last segment twice), and `.gitattributes` (`eol=lf`) keeps the fixture text
  stable on Windows.
- The helper has its own tests for the rename, the token rewrite, the absolute worktree `gitdir:` and
  the relative submodule `gitdir:`.

REVIEW_RESULT: critical=0 warning=0 info=5 report=specs/030-scope-isolation/reviews/phase-1-workflow-kit-review.md
