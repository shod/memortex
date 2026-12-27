# Implementation Plan: Settings Bundles, Layers, Card Prompt Profiles and Custom Card Types

**Branch**: `032-bundles-and-profiles` | **Date**: 2026-11-28 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/032-bundles-and-profiles/spec.md`

## Summary

The settings bundle of feature 030 gets packs, card prompt profiles, path rules and custom card
types. `internal/bundle` parses the new files and resolves four layers (built-in, packs, bundle,
local config) into one catalog, with problems that carry the file, the line and the column. The
daemon reloads the catalog on the same 2-minute poll as the scope loop. For each batch of a
markdown segment, the carder takes the profile that the first matching rule gives: the profile
adds a marked block to the base system prompt and narrows the `card_type` enum of the schema.
All other batches use the built-in `default` profile, which sends the same prompt and schema
bytes as today. Each card and LLM call records the profile id and version. A drift pass re-queues
only the segments whose profile version went up or whose rule now gives another profile, inside
the daily budget. Decisions: [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (`go.mod`; toolchain 1.27.4 pinned in `mise.toml`)

**Primary Dependencies**: `go.yaml.in/yaml/v3` (already direct), `github.com/pelletier/go-toml/v2`
(config, already direct), `modernc.org/sqlite`. No new modules (research R3).

**Storage**: SQLite; migration `0010_card_profiles.sql` (next free number at implementation time):
new columns on `cards` and `llm_calls`, new table `prompt_profiles`, a profile state row
([data-model.md](data-model.md)).

**Testing**: `go test` through `mise run test`; table tests and fixtures in
`internal/bundle/testdata/` and `internal/carder/testdata/`; store tests on a temporary database.

**Target Platform**: Windows 11 first, Linux for CI (`CGO_ENABLED=0`).

**Project Type**: single Go module; daemon `cmd/memortex` with internal packages.

**Performance Goals**: a bundle change applies to new cards in 5 minutes or less (SC-006; the poll
is 2 minutes). Profile resolution per batch is an in-memory glob match and adds no measurable time.

**Constraints**: no LLM call outside card generation (constitution III); re-queue stays inside
the daily limits (FR-43); all bundle text passes `internal/redact` (constitution II); with no bundle
the prompt, schema, search results and queue stay the same (intent SC-9).

**Scale/Scope**: a bundle with tens of profiles, rules and types; up to tens of thousands of
markdown segments in one drift pass (one indexed query on `cards(profile_id, profile_version)`).

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Notes |
|-----------|--------|-------|
| I. Local-first | PASS | The bundle is a local folder; no new network call |
| II. Secrets never cross the boundary | PASS | Instructions and descriptions are redacted at load, before the LLM, the log and `status` (research R10) |
| III. Cheap by design | PASS | No LLM in load, resolve or drift; re-queue goes through the budgeted queue; `FindReuse` keeps working per profile (R7, R8) |
| IV. Single writer | PASS | Only the daemon writes `prompt_profiles`, the new columns and re-queues; migration is forward-only |
| V. Quality gates | PASS | No linter or architecture exception; `carder` does not import `bundle` (R1) |
| VI. Test-first | PASS | The glob matcher, layer resolution, validation and drift pass are core logic: red tests with fixtures first |
| VII. Spec-driven, traceable | PASS | Spec has `## Traceability` with intent and PRD IDs |
| VIII. Simplicity, few dependencies | PASS | No new module; one small matcher; the resolver function has a second use in tests (no bundle) |
| IX. Tolerant to input drift | PASS | A broken bundle file disables one item, gives a problem and never stops the daemon (FR-020) |
| X. Windows-first | PASS | Rule paths use `/` and match without case; bundle files read through `os.Root` as in 030 |

Post-design re-check (after Phase 1): PASS. No violations; Complexity Tracking stays empty.

## Project Structure

### Documentation (this feature)

```text
specs/032-bundles-and-profiles/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── bundle-files.md
│   ├── prompt-and-validation.md
│   └── status-output.md
├── checklists/requirements.md
└── tasks.md              # /speckit-tasks
```

### Source Code (repository root)

```text
internal/bundle/
├── catalog.go            # Catalog, Profile, CardType, Rule, Layer; Resolve
├── catalog_load.go       # read packs, profiles/, card-types/, rules.yaml; problems
├── glob.go               # *, ?, ** matcher, case-insensitive
├── bundle.go             # `packs` key in bundle.yaml (existing file)
└── testdata/profiles-*/  # fixture bundles: valid with a pack, one per problem type

internal/carder/
├── profile.go            # carder.Profile, ProfileFunc, block and schema composition
├── validate.go           # Validate with the allowed type list (existing file)
├── batch.go              # use the batch profile; record profile id and version (existing)
└── testdata/             # answers with allowed, custom and not-allowed types

internal/store/
├── migrations/0010_card_profiles.sql
├── cards.go              # ValidCardType accepts well-formed custom ids; profile columns
├── queue.go              # FindReuse with profile; BatchContext.ItemPath
├── cardresult.go         # delete old cards of the batch segments on save
└── profiles_state.go     # prompt_profiles rows, state row, drift query, re-queue

internal/app/
├── profiles.go           # reload loop, fingerprint, in-memory catalog, drift pass
├── run.go                # wire the ProfileFunc into the carder (existing)
└── status.go             # profiles block and lines (existing)

internal/apiproto/types.go    # ProfilesStatus
internal/api/params.go        # type filter accepts custom ids
internal/mcpserver/input.go   # type filter accepts custom ids
internal/config/              # test: profile keys in config.toml are rejected

docs/design/settings-bundle.md   # new: one short example bundle
docs/design/card-prompt.md       # new section: the profile block
```

**Structure Decision**: one Go module, existing package layout. New code goes into the existing
components `bundle`, `carder`, `store`, `app`, `apiproto`, `api`, `mcpserver`; no new component in
`.go-arch-lint.yml`.

## Complexity Tracking

No constitution violations. This section stays empty.
