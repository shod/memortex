# Code Review: Phase 6

**Date**: 2026-11-28
**Feature**: specs/031-markdown-source
**Scope**: git diff 031-markdown-source...HEAD (branch `phase/6-031-markdown-source`, tasks T039–T043)
**Files reviewed**: 9
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md (US4, FR-026…FR-028, SC-006), tasks.md (Phase 6), research.md (R14),
data-model.md ("Scope", "Scope folder", "Markdown file" transitions), the feature 030 scope code that
this phase extends (`internal/app/scope.go`, `internal/store/scope.go`, `internal/bundle`), the
redactor (`internal/redact/entropy.go`, `internal/redact/rules.go`), the config path rules, CLAUDE.md,
AGENTS.md and the Phase 3 and Phase 5 reviews. The full test suite was not run (another run was in
progress). The CRITICAL finding was proven with throwaway tests that were added to the package only
through `go test -overlay` (no file was written to the repository).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 0 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 1 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **3** | **5** |

## Must fix (CRITICAL)

### [CRITICAL] A team folder or a team repository with a long folder name is silently personal

- **Category**: Spec compliance (FR-026, SC-006; open Phase 3 review WARNING "Repository root and
  origin are masked with the high-entropy rule")
- **File**: `internal/app/markdown.go:119`, `internal/collector/markdown/changes.go:529`,
  `internal/app/scope.go:393`, `internal/app/scope.go:427`
- **Problem**: Folder roots and repository roots are stored after `redact.Default()`, which includes
  the `high_entropy` rule. The rule masks every run of token characters (`A-Z a-z 0-9 _ + ~ . -`)
  that is at least 32 bytes long, has a letter and a digit, and has a Shannon entropy above 4.0. A
  path segment is such a run. The scope runner then compares the masked text with real paths:
  - Folders: `folderScopeTarget` compares the stored (masked) root with the raw mapped path from
    `[bundle.folders]`. A masked segment never equals a real one, so the result is `personal`, reason
    `no match`.
  - Repositories: `repoTarget` calls `os.Stat` on the stored (masked) root. It does not exist, so the
    result is `personal`, reason `root missing`. The Claude Code collector stores the same root with
    `redact.Secrets()` (no `high_entropy`), so one repository gets two `scope_repos` rows: the Claude
    Code row is team, the markdown row is personal.
- **Failure scenario**: Proven with overlay tests on the production start path (`env.start` →
  `prepareMarkdownSources` → `upsertMarkdownFolders`) and the real scope runner:
  - A markdown source and the allowlisted mapping both point at
    `<short temp>\platform-architecture-decisions-2024`. Result: the `scope_folders` row holds
    `<short temp>\[REDACTED:high_entropy]`, scope `personal`, reason `no match`. Expected: `team`,
    reason `folder team-notes`.
  - A source inside a fixture repository named `platform-architecture-decisions-2024` with the
    allowlisted origin. Result: `scope_repos` holds the masked root, `personal`, `root missing`; the
    item is `personal`.
  Plain descriptive names hit the rule. Measured with `redact.Default()`:
  `engineering-handbook-2024-platform-team`, `customer-portal-redesign-2025-phase2-docs`,
  `Team_Knowledge_Base_v2_Archive_2023`, and tool-generated worktree folders with a random suffix are
  masked. These are not masked: names with spaces (OneDrive `OneDrive - Contoso Ltd`, SharePoint
  `Engineering Team - Documents`), macOS `CloudStorage/OneDrive-...` without a digit, iCloud and
  Obsidian folders, GUIDs with or without dashes (hex entropy is at most 4.0 and UUIDs are exempt),
  and names shorter than 32 characters. A segment anywhere in the path counts: a long parent folder
  makes every source below it personal. The user sees only `no match` or `root missing` and has no
  hint that the name is the cause. The only workaround is to rename the folder.
- **Rating**: The failure is fail closed. No personal folder can become team through the masking:
  the mapped path is raw and holds no `[REDACTED:` text, so a component-wise prefix match on the
  masked root can only match text before the first mask, and that text equals the original path.
  The same holds for repositories (a masked root never exists on disk). So there is no leak. But the
  core function of US4 (FR-026: a folder by its local mapping, a repository by its origin) does not
  work for a common class of real paths, without any warning, and the tests were changed so that they
  do not see it (see W3). This is a feature that does not do what the spec says.
- **Recommendation**:
  1. Store folder roots and repository roots and origins with the key redactor `redact.Secrets()`,
     as the Claude Code collector does (`redactKey`, `internal/collector/claudecode/scope.go:126`).
     Real secret tokens, keys, database URLs and env secrets are still masked before the database
     (constitution II). Use one shared helper for both collectors, so the `scope_repos` keys of the
     same repository are equal.
  2. Keep the comparison as it is: raw mapped path against the stored root. Do NOT mask the mapped
     path before the compare: two different paths that hold different secrets would then mask to the
     same text, and a personal folder could match a team mapping.
  3. Fail closed with a clear reason: when a stored root contains `[REDACTED:`, return `personal`
     with a reason such as `root masked`, so `status` shows the cause.
  4. Mask paths for display (log lines, `status`) with `redact.Default()` at output time, not at
     storage time.
  5. Remove the test workarounds (W3) and add tests with a long, digit-bearing folder name for both
     the folder and the repository case.
- **Resolution**: Fixed. Folder roots, repository roots and origins are stored with
  `redact.Secrets()`, the same redactor as the Claude Code collector. The raw mapped path is compared
  as it is. A stored root that still holds a redaction mark gives `personal` with the new reason
  `root masked`. Display paths stay masked with `redact.Default()`. The control-set test now uses a
  long, digit-bearing name for the team folder and the team repository; it failed with the old
  redactor and passes with the fix. This also resolves the Phase 3 review WARNING on repository root
  masking.

## Findings

### [WARNING] A move to a personal source does not wake the scope runner, so the card stays team

- **Category**: Correctness (FR-027, SC-006; fail-closed rule of feature 030)
- **File**: `internal/app/markdown.go:255`, `internal/store/docs.go:341`
- **Problem**: `wakingStore.MoveDoc` wakes the runner only when the new path has a repository root.
  That is the case that can make an item team. The case that must make an item personal (a move to a
  folder source with no repository) does not wake. `MoveDoc` changes `source_id` and `folder_id` but
  not `items.scope`, so the item, its segments and its cards keep `team` until the timer fires.
- **Failure scenario**: The user moves `plan.md` from the allowlisted folder source to a personal
  folder source (both outside a repository). The collector calls `MoveDoc` with an empty repository
  root, so no wake. For up to 2 minutes, `search --scope team`, MCP calls with the team scope and a
  team export return the card that now lives in a personal folder.
- **Recommendation**: Recompute the moved item in the `MoveDoc` transaction: run
  `UPDATE items SET scope = <itemScopeExpr> WHERE id = ?`, then copy the scope to its segments and
  cards. The folder and repository scopes are already stored, so this is exact and needs no bundle
  read. Entities and links can wait for the next recompute. At least, wake on every `MoveDoc` that
  changes the source. The same per-item update in `ApplyDocUpdate` gives a new file of a team folder
  its scope at once (today it waits for the timer, which is fail closed but slow).
- **Resolution**: Fixed. `MoveDoc` recomputes the moved item in its transaction with the shared
  `itemScopeExpr` SQL and copies the scope to its segments, cards, entities and links. A move still
  writes no `scope_changes` row. Test: `TestMoveDocSetsScopeAtOnce`. `ApplyDocUpdate` does not do the
  per-item update; a new file of a team folder still waits for the next recompute (fail closed).

### [WARNING] Every new file in a repository wakes a full recompute, so a first sync runs recomputes back to back

- **Category**: Performance (feature 030 R12)
- **File**: `internal/app/markdown.go:243`
- **Problem**: `wakingStore.ApplyDocUpdate` wakes for each created document that has a repository
  root, also when the repository row already exists. The comment says "a write that can add a
  repository fact", but most such writes add no new fact. The Claude Code collector wakes only on
  `NewRepoFacts` from the store (`internal/collector/claudecode/process.go:170`). A wake during a
  recompute stays pending, so the runner starts the next recompute at once.
- **Failure scenario**: The first sync of a cloned team handbook with 3,000 files. Each file is a
  created document with the same repository root, so the runner recomputes without a pause for the
  whole sync. Each recompute is one writer transaction with five full-table `UPDATE` scans (items,
  segments, cards, entities, links) and an `os.Stat` and `.git/config` read per repository. On a large
  database it competes with the collector and the carder for the single SQLite writer, and makes the
  first sync slower.
- **Recommendation**: Return a `NewRepoFact` flag from `ApplyDocUpdate` and `MoveDoc` (true when
  `upsertScopeRepoTx` created a row), and wake only on it, as Claude Code does. With the per-item
  update of W1, a new item in a known repository needs no wake at all. Alternatively, wake at most once
  per sync pass.
- **Resolution**: Fixed for `ApplyDocUpdate`. `DocUpdateResult.NewRepoFact` is true only when the
  write inserts a new repository row, and `wakingStore` wakes only on it. `MoveDoc` still wakes when
  the new path has a repository root (moves are rare, and `MoveDoc` now sets the item scope itself).
  Test: `TestWakingStoreWakesOnNewRepoFactOnly`.

### [WARNING] The tests bypass the production root path and hide the CRITICAL finding

- **Category**: Test quality (AGENTS.md "Write tests in the same change"; constitution VI)
- **File**: `internal/app/markdown_scope_controlset_test.go:136`,
  `internal/app/markdown_scope_controlset_test.go:47`, `internal/app/scope_folder_test.go:238`,
  `internal/app/scope_folder_test.go:288`
- **Problem**:
  - `env.start` already runs `prepareMarkdownSources`, which stores the masked root. The tests then
    call `UpsertScopeFolder` with the raw root, and the `ON CONFLICT … DO UPDATE` replaces the masked
    root. The comment "The daemon does this at start; the test does it here" is not correct: the
    daemon did it, and the test overwrites it. Without the extra call, the `t.TempDir()` paths (they
    hold the long test name and a number) are masked, and the tests fail. The control-set test
    (SC-006) therefore does not test the production path.
  - `mdControlGitRepo` moves the repository fixture to a short temp folder and documents the masking
    as expected behavior instead of a defect.
  - No test covers `upsertMarkdownFolders` (one row per entry, the stored root) or `wakingStore`
    (which writes wake, which do not).
  - `insidePath` has no cases for a trailing separator, forward slashes, UNC paths or a drive root.
    They work (checked: UNC parents, `C:\Team\`, `c:/team`, a `C:\` mapping), but no test keeps them.
  - `TestScopeFolderBackToPersonal` does not check the `scope_changes` row of the team → personal
    change (a removed allowlist entry).
- **Recommendation**: Remove the extra `UpsertScopeFolder` calls and `mdControlGitRepo` after the
  CRITICAL fix, so the tests use `t.TempDir()` paths through the production path. Add a test for
  `upsertMarkdownFolders` with a long, digit-bearing folder name; a wake test for a move to a personal
  source and for a new file in a known repository; table rows for the path forms above; and a
  `scope_changes` check in the back-to-personal test.
- **Resolution**: Partly fixed. The extra `UpsertScopeFolder` calls and `mdControlGitRepo` are
  removed, so the tests use the production start path. New tests cover `upsertMarkdownFolders`
  (`internal/app/markdown_roots_test.go`) and `wakingStore`. Still open: table rows for the path forms
  and a `scope_changes` check in `TestScopeFolderBackToPersonal`.

### [INFO] A changed source path keeps the old team scope until the first recompute

- **Category**: Correctness
- **File**: `internal/store/scope.go:294`
- **Problem**: When a `[[markdown.sources]]` entry keeps its name but gets a new path,
  `UpsertScopeFolder` updates `root_path` and keeps `scope` and `reason`. The first recompute runs 10
  seconds after the start. In that window, files that the collector finds again at the new path by
  hash are moved with `MoveDoc` and keep `team`.
- **Recommendation**: When the root changes, reset the row to `personal` (reason `root changed`) and
  write a `scope_changes` row; the next recompute sets the right scope.

### [INFO] Path matching is lexical: links, macOS case and broad mappings

- **Category**: Correctness
- **File**: `internal/app/scope.go:404`, `internal/app/scope.go:460`
- **Problem**: Possible problems, all narrow:
  - Junctions and symbolic links are not resolved. A source root that is lexically inside a mapped
    team folder but is a link to a private folder elsewhere is `team`. The other direction (a source
    reached through a link to the mapped folder) is `personal` (fail closed).
  - `sameRoot` ignores case only on Windows. On macOS (case-insensitive by default), a mapping
    `/Users/x/Team` and a source `/Users/x/team` give `personal` (fail closed); see the Phase 3
    WARNING on macOS case.
  - `[bundle.folders]` accepts a drive root or a home folder, so one mapping can make every source
    team. A `\\?\` long-path form never matches (fail closed).
  - A source whose root is a parent of the mapped folder is `personal` as a whole, also for the files
    in the mapped subfolder. This follows R14, but users can expect a per-file match.
- **Recommendation**: Reject a root path in `bundle.folders` (`classifyRoot` already returns
  `isRoot`). Write the lexical rule and the parent case in the config contract. Use one `foldCase()`
  helper for Windows and macOS if macOS is in scope.

### [INFO] Possible: ignored or untracked files inside a team repository become team

- **Category**: Spec compliance (R14)
- **File**: `internal/store/scope.go:368`
- **Problem**: Possible problem. A markdown item is team when the repository of the file is team.
  `RepoProbe` returns the repository by location only. A personal source inside a team checkout (for
  example a git-ignored `scratch/` folder) gives `team` cards for notes that the team never sees in
  the repository.
- **Recommendation**: Get a human decision. Either keep R14 and write the rule in the user docs, or
  treat ignored files (`git check-ignore`) as outside the repository.

### [INFO] Folder rows that existed after their items get no `folder_id`; folder changes are not counted

- **Category**: Maintainability
- **File**: `internal/store/scope.go:339`, `internal/store/scope.go:408`
- **Problem**: `setItemFolderTx` runs only on a write of the item. An item written before its
  `scope_folders` row existed (a development database of Phases 1–5) keeps `folder_id = NULL` until
  its file changes, so it stays personal. The start order makes this impossible for a new install.
  `ApplyScope` drops the count of `applyFolderTargets`, so `ScopeResult` has no folder count.
- **Recommendation**: In `UpsertScopeFolder`, run
  `UPDATE items SET folder_id = ? WHERE source_id = ? AND folder_id IS NULL`. Add
  `ScopeResult.Folders`.

### [INFO] `@spec` tags point at the wrong requirement

- **Category**: Maintainability
- **File**: `internal/store/scope.go:507`, `internal/store/scope_folder_test.go:268`,
  `internal/app/scope.go:318`
- **Problem**: `applyFolderTargets` and `TestScopeFolderChangeHistory` carry FR-027, which is about a
  file move. A folder scope change is FR-026 (and feature 030 FR-93 for the history row). The doc
  comment of `computeScope` puts `@modified-by` after `@spec` with a blank line between them.
- **Recommendation**: Change the tags to FR-026 and keep the tag block together.

## Positives

- `insidePath` walks the parents and compares whole components, so a sibling with the same prefix
  (`team-private`) is not inside. Trailing separators, forward slashes, drive-letter case on Windows
  and UNC parents work (checked). The config rejects `..` in `bundle.folders`.
- Fail closed is complete: no bundle, an invalid bundle and an unknown state give every folder
  `personal` with a reason. A removed allowlist entry or an unmapped name gives `no match`, and
  `applyFolderTargets` writes one `scope_changes` row with `source_kind = 'folder'`. A mapping is
  used only when the bundle lists the name.
- FR-027: `MoveDoc` sets `folder_id` and `repo_id` from the new path in the same transaction and adds
  no `scope_changes` row (tested end to end).
- FR-028: the recompute reads only `.git/config` of the repositories and the bundle. It reads no file
  and makes no LLM call. The control-set test deletes the files before the allowlist change and
  checks the LLM call count.
- The Claude Code branch of `itemScopeExpr` is unchanged, and other source kinds stay personal. The
  markdown branch uses primary-key lookups only. Folder targets are written before the item step in
  the same transaction, so items use the new folder scope at once.
- `ApplyScope` is idempotent: a second run with the same input changes no scope and writes no
  history row (tested); only `checked_at` moves.
- Sorted folder names keep the reason stable when two mappings contain the same root.

REVIEW_RESULT: critical=1 warning=3 info=5 report=specs/031-markdown-source/reviews/phase-6-workflow-kit-review.md
