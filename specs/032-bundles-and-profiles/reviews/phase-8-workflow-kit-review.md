# Code Review: Phase 8

**Date**: 2026-11-29
**Feature**: specs/032-bundles-and-profiles
**Scope**: git diff 032-bundles-and-profiles...HEAD (T052–T056, Polish: docs and regression tests)
**Files reviewed**: 5
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Files: `docs/design/settings-bundle.md`, `docs/design/card-prompt.md`, `docs/design/architecture.md`,
`internal/app/profiles_nobundle_test.go`, `internal/app/scope_controlset_test.go`.

The docs were compared with `internal/bundle/*.go`, `internal/app/profiles.go`,
`internal/carder/profile.go`, `internal/carder/validate.go` and the contracts in
`specs/032-bundles-and-profiles/contracts/`. Tests were not run (the skill allows only read
commands). T057 (`mise run check`) passed before this review. T058 (manual check) is not done.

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

### [WARNING] The SC-007 test has no active profile: the catalog never loads and the cards do not fit the profile

- **Category**: Test quality
- **File**: `internal/app/scope_controlset_test.go:140` (and `:210`, `:217`)
- **Problem**: The variant `withProfiles` only writes three YAML files into the bundle folder and
  writes `ProfileID: "runbook"` on each card. No code in the test calls `bundle.LoadCatalog` or the
  `profileRunner` (`reload`, `persist`, `requeueSegments`). So nothing shows that the profile is
  active, and the profile code path never runs next to the scope runner. The fixture also cannot
  happen in the real flow. The sessions are `claude_code` dialogs, and `profileRunner.Profile`
  gives a bundle profile only to a markdown segment whose path matches a rule
  (`internal/app/profiles.go:471`). The rule glob `runbooks/*.md` matches no item. The card type
  is `decision`, but the profile allows only `[incident, note]`, so `Validate` would reject such a
  card. The test proves that the profile columns and extra bundle files do not change the scope
  filter. It does not prove SC-007 "with profiles active".
- **Recommendation**: Load the catalog in the test and check it:
  `bundle.LoadCatalog(bundleDir)` has no problems and `runbook` is active. Run one
  `newProfileRunner(..., bundleDir, ...)` cycle with `runner.st = st` before the search, so the
  profile rows, the state row and the re-queue pass run on the same store as the scope runner. Use
  an allowed type (`incident` or `note`) for the profile cards. Better still, add a markdown source
  in the team repository with a file under `runbooks/`, so one card really comes from the profile.

### [WARNING] The doc says `run` is "in the list" in run mode, but the profile block never lists it

- **Category**: Spec compliance
- **File**: `docs/design/card-prompt.md:151`
- **Problem**: The bullet sits among the bullets about the type lines of the block, so it reads as
  "the block text has a `- run - ...` line in run mode". The code does not do that.
  `profileBlock` (`internal/app/profiles.go:418`) builds the block once per profile, with no mode,
  in `buildProfileState`. Only the schema enum (`internal/carder/profile.go:77`) and `Validate`
  (`internal/carder/validate.go:157`) add `run`. In run mode the model therefore reads
  "ALLOWED card_type VALUES (use only these)" without `run`, while the schema allows `run`. The
  contract (`contracts/prompt-and-validation.md`, "Bundle profile") has the same ambiguous text.
- **Recommendation**: Change the bullet to say what the code does: "In run mode the schema enum
  and `Validate` also allow `run`; the block text does not list it." If the model must see `run`
  in the block, make a backlog issue for a code change (a run-mode block) and update the contract.

### [WARNING] The SC-001 test measures "before and after" around a no-op, not around the upgrade

- **Category**: Test quality
- **File**: `internal/app/profiles_nobundle_test.go:169` (and `:63`, `:182`)
- **Problem**: `openV7Migrated` drops the version 7 card ids that `buildV7Database` returns
  (line 63), and it migrates the database before the first search. So `before` (line 169) is
  already the state after the upgrade. The "cycle" between `before` and `after` is
  `runner.reload` with an empty root, which returns at once (`internal/app/profiles.go:163`). Part
  1 therefore compares two searches of the same unchanged database. SC-001 asks for the same
  results "before and after the upgrade". The check that the migration keeps the cards lives only
  in `TestScopeNoBundleRegression` (card ids, no search order). The checks of 0 re-queued
  segments, the provider bytes and the status output are good and real.
- **Recommendation**: Keep the version 7 card ids from `buildV7Database` and compare them with the
  cards after the migration, as `scope_nobundle_test.go` does. Also compare the search order with
  a stored golden list for the fixture (or with the order that the 031 code gives), so the
  "before" side does not come from the migrated database. Fix the doc comment of the test so that
  it states what part 1 measures.

### [INFO] A bad or reserved id drops the file; the profile is not "disabled", and a lower layer can win

- **Category**: Spec compliance
- **File**: `docs/design/settings-bundle.md:183` (and step 4 at `:52`)
- **Problem**: The doc (and the contract) say that a reserved or bad id disables the profile. In
  the code, `loadProfile` returns a problem and drops the whole file
  (`internal/bundle/catalog_load.go:236`, `:256`). The catalog has no row for it, so status shows
  no disabled profile. The same is true for broken YAML or an unknown key. When a lower layer
  declares the same id, the lower item then wins, because the broken higher file is not in the
  merge. The doc does not say this, and a reader can expect the higher layer to win always.
- **Recommendation**: Say in section 2 or 5: "A file with a problem is left out of the merge; a
  lower layer item with the same id is used instead." Change "The profile is disabled" to "The
  file is disabled" for the id case, or make the code keep a disabled row.

### [INFO] Any problem, also a nested-folder warning, stops the re-queue to another profile id

- **Category**: Spec compliance
- **File**: `docs/design/settings-bundle.md:176` (and `:31`)
- **Problem**: The doc says that a problem disables only the broken item and calls a nested folder
  "a warning". In the code, any catalog problem sets `allowMove = false`
  (`internal/app/profiles.go:297`). Then a rule change does not move old cards to the new profile
  id until all problems are gone, also when the only problem is a nested folder. Only a version
  bump still re-queues. A team that sees a harmless warning can wonder why a new rule has no effect
  on old cards.
- **Recommendation**: Add one sentence to section 5: "While the bundle has a problem, a rule
  change applies to new cards only; old cards move to the new profile after all problems are
  fixed."

### [INFO] The `.yaml` extension check is case-sensitive in the loader but not in the fingerprint

- **Category**: Correctness
- **File**: `docs/design/settings-bundle.md:30`
- **Problem**: The doc says only `.yaml` files count, which matches the loader
  (`path.Ext(...) == ".yaml"`, `internal/bundle/catalog_load.go:201`). The fingerprint uses
  `strings.EqualFold` (`internal/app/profiles.go:342`). A file `x.YAML` therefore makes each cycle
  parse again, but the loader ignores it with no problem. On Windows this is an easy mistake.
- **Recommendation**: Use the same rule in both places. Either accept `.YAML` in the loader, or
  give a problem "file extension must be .yaml" for it, and say so in the doc.

### [INFO] T058 manual check is not done

- **Category**: Spec compliance
- **File**: `specs/032-bundles-and-profiles/tasks.md` (T058)
- **Problem**: The manual steps of `quickstart.md` sections 2–5 have not run, and
  `checklists/manual-check.md` does not exist. SC-006 (a bundle change applies in 5 minutes or
  less, without a restart) has its main proof there.
- **Recommendation**: Run T058 before the merge of the feature branch into `main`.

## Positives

- `settings-bundle.md` matches the code in the key points: the layout, the layer order (builtin,
  packs in `bundle.yaml` order, bundle), whole-item replacement, rule order (highest layer first,
  file order inside a layer, first active match), case-insensitive globs, the limits (90, 4000,
  1–20, 300) and the problem texts and form `<file>:<line>:<column>: <message>`.
- The "Profile block" example in `card-prompt.md` matches `profileBlock` exactly, including the
  built-in descriptions without the trailing `;` (`typeLineRE` strips it). The contract example
  still has the `;`, so the doc is the more accurate one.
- The new section sits after section 2, so `TestSystemPromptMatchesDesign` still guards section 2.
- `TestProfilesNoBundleRegression` checks the provider bytes against `SystemPrompt` and
  `CardSchema`, compares the no-`ProfileFunc` path with the no-bundle runner, checks
  `profile_id`/`profile_version` in `cards` and `llm_calls`, and checks all three status outputs.
- `runScopeControlSet` keeps the feature 030 test unchanged and adds the profile variant with one
  flag, so both variants share one fixture.

REVIEW_RESULT: critical=0 warning=3 info=4 report=specs/032-bundles-and-profiles/reviews/phase-8-workflow-kit-review.md
