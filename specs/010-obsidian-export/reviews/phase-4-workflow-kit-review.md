# Code Review: Phase 4

**Date**: 2026-11-12
**Feature**: specs/010-obsidian-export
**Scope**: git diff 010-obsidian-export...HEAD (T014, T015, T016: User Story 2, links between cards, entities
and projects)
**Files reviewed**: 9
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 3 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Regression check of the new tests (mutation run)

I ran the package tests against mutated copies of `sync.go` and `render.go` with `go test -overlay`.
The mutated files were in the scratchpad. No project file changed.

| Mutation | Test result |
|---|---|
| `buildNotes`: `Incoming: l.Outgoing` (direction flipped) | Not caught |
| `buildNotes`: every Related link points to the card itself | Not caught |
| `buildNotes`: no `ProjectLink` (no project line in any card) | Not caught |
| `buildNotes`: no entity links in any card | Not caught |
| `buildNotes`: empty `Title` for every Related link | Not caught |
| `buildNotes`: no Related links at all | Not caught |
| `writeLinkSections`: keep links with an empty target | Caught (`TestRenderCardDropsMissingTargets`) |
| `redactSnapshot`: do not redact `p.Slug` | Not caught |
| `redactSnapshot`: do not redact `e.DisplayName` | Caught (`TestExportRedactsNamesBeforeNaming`) |

The unmutated package passes: `go test ./internal/export/obsidian/` is `ok`.

## Findings

### [WARNING] No Export test checks that card notes hold the right links

- **Category**: Test quality
- **File**: `internal/export/obsidian/sync_test.go:355-420` (code under test: `internal/export/obsidian/sync.go:172-195`)
- **Problem**: `TestExportLinksResolve` checks that every link target exists and that at least one link
  exists (`links == 0`, line 417). It does not check which links a card note holds. The golden test
  `TestRenderCardLinksGolden` uses a hand-made `ExportCardView`, so it does not test the wiring in
  `buildNotes`. The mutation run shows that `buildNotes` can drop all Related links, all entity links or
  the project line, flip the `(incoming)` flag, or point every Related link to the card itself, and all
  tests still pass. So the acceptance scenarios 1–3 of User Story 2 and the Independent Test of Phase 4
  ("each card links to the other and to `sqlite (tech)`") have no test at the Export level (FR-005,
  FR-006). The code is correct today, but a later change (for example the T018 rewrite of `sync.go`)
  can break the links without a red test.
- **Recommendation**: Add an Export test (or extend `TestExportLinksResolve`) with exact checks:
  card A note holds `[[<B name>|<B title>]] — <relation>` and card B note holds the same link to A
  with `(incoming)`; a card note holds `[[SQLite (tech)|SQLite]]` and its `Project: [[...]]` line;
  the link to card 999 is absent. Also make the fixture match the store output (see the INFO below).

### [INFO] A secret in the project slug reaching the folder name has no test

- **Category**: Test quality
- **File**: `internal/export/obsidian/sync_test.go:438`, `internal/export/obsidian/sync.go:138`
- **Problem**: `redactSnapshot` redacts `p.Slug`, and `FolderName(slug)` builds the card folder from it.
  The test puts a secret in the card title, the entity display name and the project name, but uses the
  slug `"p"`. The mutation run shows that removing the slug redaction passes all tests. The slug is the
  only text that goes into a folder name. The test also does not check that a `REDACTED` marker is in
  the file names, so a change that drops the title would also pass.
- **Recommendation**: Put a secret in `Slug` too, and check the folder name. Check that the card file
  name holds `REDACTED`. T024 can cover this, but its task text does not list the slug; add it there.

### [INFO] The SC-002 link checker skips two link forms

- **Category**: Test quality
- **File**: `internal/export/obsidian/sync_test.go:346`
- **Problem**: `wikiLinkRe` matches only `[[target|display]]` with a non-empty target. A link without a
  display part (`[[target]]`) or with an empty target (`[[|display]]`) is not checked. Today the
  renderer writes neither form, and the render test catches an empty target. But the SC-002 test is
  the guard for "0 broken links", so it must see every link form.
- **Recommendation**: Match every `[[...]]` (for example `\[\[([^\]]*)\]\]`), split on the first `|`,
  and fail on an empty target.

### [INFO] The link fixture does not look like a store snapshot

- **Category**: Test quality
- **File**: `internal/export/obsidian/testdata/snapshot_links.json:19`, `:27`, `:715`
- **Problem**: `ExportSnapshot` lists each link on both cards (`internal/store/export.go:181-186`). The
  fixture lists most links on one card only: card 1 has an outgoing `related` link to card 2, but card 2
  has no incoming link to card 1. The fixture also uses the relations `same_topic` and `caused_by`,
  which the store does not allow (`internal/store/graph.go:29`). So the fixture cannot show the
  two-direction rule of FR-005. It has a missing card target (999), but no missing entity ID and no
  missing project ID, so those drop paths (`sync.go:175`, `sync.go:191`) have no Export test.
- **Recommendation**: Build the fixture from the store rules: both sides of each link, allowed
  relations only. Add one card with an unknown entity ID and one with an unknown project ID.

### [INFO] The entity kind goes into the file name without the name rules

- **Category**: Security
- **File**: `internal/export/obsidian/names.go:107`, `internal/export/obsidian/names.go:155`
- **Problem**: Possible. `EntityNoteName` and `Uniquer.Claim` apply `baseName` to the display name, but
  put `kind` into the file name as it is. Research R7 applies the name rules to all name text. Today
  this is safe: the store accepts only `tech`, `person`, `topic`, `org` and `file`
  (`internal/store/graph.go:24`, `:96`). But the export has no own check, and `Export` joins the path
  without a check that it stays inside the export folder. A bad `kind` in the database (an old row or a
  manual edit) with `/`, `..` or `:` can give an invalid file name, a broken link, or a path outside the
  folder.
- **Recommendation**: Pass `kind` through `sanitize` (or accept only the five known kinds and map other
  values to `other`). Optional: in `Export`, check that each full path stays inside `dir`.

Known items, not counted again: the pending manifest drops entries of paths that are not in the snapshot
(planned for T017/T018); a leading dot in a name can give a hidden file (open note).

## Checked and correct

- **Redaction before naming (focus 1)**: `buildNotes` calls `redactSnapshot` first (`sync.go:155`), and
  `buildNameTable`, `RenderCard`, `RenderEntity` and `RenderProject` get only the redacted copy. Card
  title, summary, keywords, questions, atoms, source fields, link relation, entity kind, name and display
  name, project slug, name and namespace are all redacted. The Related display title comes from the
  redacted title map (`sync.go:166-169`).
- **Links resolve (focus 2, SC-002, FR-008)**: card, entity and project link names come from one
  `NameTable` (`render.go:209-230`), the same names give the file paths, and `writeLinkSections` and
  `linkedEntities` drop an empty target. A card link to a card outside the snapshot gives an empty name
  and is dropped. An entity ID or project ID outside the snapshot gives no link. The `entities` property
  uses the same filtered list.
- **Uniqueness (focus 3, FR-009)**: entities and projects share one `Uniquer`, claimed in ID order, so
  the result does not depend on the snapshot order. The suffixes cannot clash across kinds: cards end in
  `(c<id>)`, entities in one of five fixed kinds, projects in `(project)`; the fallback names
  `(<kind> <id>)` and `(project <id>)` cannot equal a plain name. Card names hold the unique card ID.
  `TestBuildNameTableProjectClash` covers case and forbidden-character clashes for projects, and the
  fixture covers `SQLite`/`sqlite` and two projects named `Brain`. The Export test checks
  case-insensitive uniqueness of all file names.
- **Path traversal (focus 4)**: `baseName` turns `/` and `\` into a space and trims trailing dots, so
  `..` becomes `untitled`. Display text in links replaces `|`, `[` and `]`. Only the entity kind skips
  the rules (INFO above).
- **Determinism**: the store sorts links by other ID and relation (`internal/store/export.go:191-200`);
  the renderer sorts by relation, then title, with a stable sort. Repeated runs give the same bytes.
- **Contract**: `card_links.md`, `entity.md` and `project.md` match `contracts/note-format.md` (Related
  order, `(incoming)`, Entities section, `Project:` line, entity note without cards).
- **Logging**: the package has no log calls. Test messages do not print the secret values.
- **Test secrets**: tokens are built at run time (`"ghp_" + exportSecretToken(36)`), not one literal.
- **No schema change**: the diff touches only the export package and its test data.
- **Quality gates**: `go test ./internal/export/obsidian/` passes.

## Positives

- One name table for the whole run makes every link use the final note name, as T015 asks.
- The redacted snapshot copy is a clear boundary: no code after it can see raw text.
- Claim order by ID makes names stable when the snapshot order changes.
- The fixture includes hard names (`Anna [Lead]`, `a|b: export`, `Plan: export?`, `Use a/b paths`,
  two `Same title` cards), and the Export test checks file-name uniqueness across all folders.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/010-obsidian-export/reviews/phase-4-workflow-kit-review.md
