# Research: Worktree Projects

**Feature**: `016-worktree-projects` | **Date**: 2026-11-10 | **Spec**: [spec.md](spec.md)

The Technical Context has no open questions. This file records the design decisions.
The base is feature 015: `internal/store/projectslug.go` (`ProjectFromCwd`), the collector lookup in
`internal/collector/claudecode/project.go` and the backfill in `internal/store/backfill_projects.go`.

## R1. One rule function with a rules value

**Decision**: Change the signature of `store.ProjectFromCwd` to
`ProjectFromCwd(cwd string, rules ProjectRules) (ProjectRef, bool)`.
`ProjectRules` holds `Home` and `WorktreeRoots`. `ProjectRef` holds `Slug`, `Name` and `Path`.
The function first tries the worktree layouts (R3), then the 015 last-folder rule.
All four callers change: the collector, the backfill and two app tests.

**Rationale**: FR-009 needs one rule for the collector and the backfill. One function with one
input value makes a different result impossible. The return value now needs the project path
(FR-008), so the signature changes anyway. A struct keeps the call sites short.

**Alternatives considered**:

- Keep `ProjectFromCwd(cwd, home)` and add a second function for worktrees. Rejected: each caller must
  then call both in the right order. A caller that forgets gives a different project (FR-009).
- Pass the `config.Config` into `store`. Rejected: `store` is a leaf layer; a plain value is simpler.

## R2. Where the configured roots come from

**Decision**: A new TOML table `[projects]` with the key `worktree_roots` (a list of strings).
`config.Config` gets `WorktreeRoots []string`. The default is an empty list.
`internal/app` builds one `store.ProjectRules` and gives it to the collector (`claudecode.Options`)
and to the backfill (`store.BackfillOptions`).

**Rationale**: The user named the key `projects.worktree_roots` in the feature input. A table keeps
room for later project settings (aliases are out of scope now). `app` already wires `Config` into
both writers.

**Alternatives considered**: A flat key `worktree_roots`. Rejected: the user named the table form.
An environment variable. Rejected: a list is awkward in one variable, and no other list setting uses it.

## R3. Matching algorithm

**Decision**: The function works on path segments.

1. Trim the cwd. Normalize `/` to `\` for a Windows path (the 015 `isWindowsPath` test). Remove a
   trailing separator.
2. Split the cwd into segments. Keep the original spelling; compare with `strings.EqualFold`.
3. Claude Code layout: find the first index `i` with `seg[i] = ".claude"` and `seg[i+1] = "worktrees"`,
   where `i ≥ 1` and a segment `seg[i+2]` (the name) exists. The repo is `seg[i-1]`.
4. herdr layout: find the first index `i` with `seg[i] = ".herdr"` and `seg[i+1] = "worktrees"`,
   where `seg[i+2]` (the repo) and `seg[i+3]` (the name) exist. The repo is `seg[i+2]`.
5. Configured layout: for each root, normalize it the same way and split it. The root matches when its
   segments are a case-insensitive prefix of the cwd segments and the cwd has at least two more
   segments (repo and name). The longest matching root wins (most segments). The repo is the next
   segment after the root.
6. The first layout that matches, in the order 3, 4, 5, gives the result. A match with an unusable
   repo gives no project (R5). It does not fall back to the 015 rule.
7. No layout matches: use the 015 last-folder rule unchanged (FR-011).

**Rationale**: Segment compare is exact and has no regular expression. "First index" takes the
outermost marker, which is the real repository when worktrees nest. The order puts the fixed
built-in layouts first; a configured root is a weaker signal.

**Alternatives considered**:

- Regular expressions on the full path. Rejected: harder to read; case and separator rules get mixed in.
- Read `.git` files or run `git worktree list`. Rejected: worktree folders are often already deleted
  (spec Assumptions); Constitution III wants deterministic, cheap code.

## R4. The repo segment at the drive or the home folder

**Decision**: The repo segment fails the 015 usability checks (FR-007) when it is empty, `.`, `..`,
a drive (`C:`), holds `[REDACTED:`, or when the path up to and including the repo equals the home
folder (case-insensitive). Examples: `C:\.claude\worktrees\x` (repo is the drive `C:`),
`C:\Users\alex\.claude\worktrees\x` (repo path is the home). Both give no project.

**Rationale**: The same checks as the 015 last folder keep one meaning of "usable name". A Claude Code
worktree under the home folder means the session ran in the home folder, which 015 already excludes.

## R5. Redaction of the cwd and the roots

**Decision**: The collector redacts the cwd before the rule, as in 015. The backfill reads the already
redacted `items.meta_json.cwd`. `app` redacts each configured root once with `redact.Default()` before
it builds `ProjectRules`. A `[REDACTED:...]` marker never holds a separator, so it is always inside one
segment. A masked name segment matches as any name (FR-006). A masked repo segment fails R4.

**Rationale**: The cwd and the roots go through the same redaction, so a root that redaction changes
still matches its redacted cwd. Constitution II: the stored slug, name and path come from redacted
text only.

## R6. The project path

**Decision**: For a worktree match, `ProjectRef.Path` is the normalized cwd up to and including the repo
segment, for example `C:\Projects\stargazer`. For the 015 rule, `Path` is the trimmed cwd, as the
collector and the backfill store it today. `EnsureProject` stays the same: the first path of a slug
stays (spec Edge Cases).

**Rationale**: FR-008. The 015 behavior for other folders does not change (FR-011).

## R7. Configuration validation

**Decision**: In `config.validate`:

- An empty or blank entry is dropped (FR-010).
- An entry that is not absolute is an error: `projects.worktree_roots: "<value>" is not an absolute path`.
- An entry that is only a drive root or a filesystem root (`C:\`, `C:`, `/`, `\\server\share`) is an
  error: `projects.worktree_roots: "<value>" is a drive root`.
- "Absolute" uses a local check that works on Linux CI for Windows paths: a drive letter plus a
  separator, a UNC prefix, or a leading `/`. `filepath.IsAbs` is not used, because it rejects
  `C:\Work\orca` on Linux.
- The error position points to the `worktree_roots` line (the existing `keyPosition` finds it).

**Rationale**: FR-010 wants a clear error at start. The config error format and `keyPosition` already
exist (feature 001).

## R8. Effect on the backfill counts

**Decision**: No change in the backfill algorithm (015 R8). Only the rule function and its input change.
On the 015 manual-check copy the expected result is 12 projects and 2 skipped items (spec SC-002).
The item with `[REDACTED:high_entropy]` as the last folder is a Claude Code worktree under `stargazer`,
so it now links to `stargazer`.

**Rationale**: The 015 backfill never changes a linked session (015 FR-009). The live database has no
projects yet, so no clean-up is needed.

## R9. Dependencies

**Decision**: No new module. Only the standard library (`strings`) and existing packages.
No new package and no change to `.go-arch-lint.yml`: `app` already depends on `redact`, `store` and
`config`; `collector` already depends on `store`.
