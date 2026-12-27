# Feature Specification: Settings Bundles, Layers, Card Prompt Profiles and Custom Card Types

**Feature Branch**: `032-bundles-and-profiles`

**Created**: 2026-11-28

**Status**: Draft

**Input**: User description: "Settings bundles, layers, card prompt profiles and custom card types for memortex. Layers from general to specific: built-in defaults shipped with memortex, packs (folders `packs/<id>/` inside the bundle, enabled in `bundle.yaml`), the bundle itself (path from feature 030), the local config (paths and keys only, it cannot widen scope). A profile or a card type with the same id on a higher layer replaces the lower one; `status` shows which layer gave each profile. The bundle folder `profiles/` holds rules `path glob → profile`; a profile adds instructions to the system prompt of docs/design/card-prompt.md and restricts the allowed card types. The bundle folder `card-types/` declares custom card types that extend card.schema.json; a card with an undeclared type fails validation. Profiles change only how text is parsed and never affect scope. Errors in a bundle (unknown type, broken YAML) are reported with file, line and column like config.toml; a broken profile is disabled and the rest of the bundle keeps working. The core ships no industry packs and no team-specific card types: tests use a fixture pack in testdata/, and the docs show one short example. The profile id and version are stored on each card next to the prompt version (FR-44); after a profile change only cards made with that profile are queued again, within the daily budget (FR-43). Out of scope: a UI or an API to edit bundles. Covers FR-86, FR-88, FR-40, FR-43, FR-44; intent G-7."

## Clarifications

### Session 2026-11-28

- Q: Which sources do the `path glob → profile` rules of a bundle apply to? → A: Only markdown
  files of feature 031; the glob matches the path relative to the source folder; all other
  sources get the built-in default profile.
- Q: What makes a bundle profile "changed", so that the cards made with it are queued again? →
  A: Only a higher `version` in the profile file; an edit without a version bump applies to new
  cards only, and `status` warns that the content changed but the version did not.
- Q: How does the rule format stay open for sources without a file path (for example email of
  feature 012)? → A: Each rule has an optional key `source`; the only valid value now is
  `markdown`, which is also the default; a later feature adds other values with their own match
  keys.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - A profile shapes the cards of matching sources (Priority: P1)

A team keeps a settings bundle. The bundle has a profile for the files of one area, for example
meeting notes. The profile adds instructions for the card maker and allows only some card types.
When memortex makes cards from a source that matches the profile rule, the card maker uses these
instructions and these types. Sources that match no rule get cards exactly as before.

**Why this priority**: This is the main value of the feature. Team-specific parsing lives in the
bundle, and the core stays general (G-7).

**Independent Test**: Use a fixture bundle with one profile and one rule. Run card generation on
one matching and one non-matching segment. Check the system prompt and the allowed types for each
segment, and check the profile id and version on each card.

**Acceptance Scenarios**:

1. **Given** a bundle with a rule `notes/**/*.md → meeting-notes` and a profile `meeting-notes`,
   **When** memortex makes a card from `notes/2026/kickoff.md`, **Then** the system prompt has the
   profile instructions, and the card has the profile id `meeting-notes` and its version.
2. **Given** the same bundle, **When** memortex makes a card from a source that matches no rule,
   **Then** the system prompt and the allowed types are the built-in ones, and the card has the
   built-in default profile.
3. **Given** a profile that allows only `decision` and `task`, **When** the model returns a card of
   the type `note` for a matching source, **Then** the answer fails validation and follows the
   existing retry rules.
4. **Given** a profile that matches a source of scope `personal`, **When** the card is made,
   **Then** the card scope is `personal`; a profile never changes scope.

---

### User Story 2 - Custom card types from the bundle (Priority: P1)

A team declares its own card types in the folder `card-types/` of the bundle, for example
`incident`. Each type has an id and a description that tells the model when to use it. A profile
can allow a custom type. The model then can return cards of that type, and search and other
clients show the type as any built-in type.

**Why this priority**: Profiles without custom types can only narrow the built-in list. Custom
types let a team keep its own vocabulary without a change in the core.

**Independent Test**: Use a fixture pack that declares one custom type and a profile that allows
it. Check that a card of that type passes validation and is searchable, and that a card of an
undeclared type fails validation.

**Acceptance Scenarios**:

1. **Given** a declared custom type `incident` and a profile that allows it, **When** the model
   returns a card with the type `incident`, **Then** the card passes validation and is saved.
2. **Given** no declaration of the type `outage`, **When** the model returns a card with the type
   `outage`, **Then** the answer fails validation.
3. **Given** a profile that allows an undeclared type, **When** memortex loads the bundle, **Then**
   it reports an error with the file, the line and the column, and disables that profile.

---

### User Story 3 - Layers: packs, the bundle and the local config (Priority: P2)

A team reuses a pack of profiles and card types (a folder `packs/<id>/` inside the bundle). The
bundle enables the pack in `bundle.yaml` and replaces one profile of the pack with its own version.
The user sees in `status` which layer gave each active profile.

**Why this priority**: Layers let a team start from a shared pack and change only what is
different. It is valuable, but profiles and types work without packs.

**Independent Test**: Use a fixture bundle that enables a fixture pack and overrides one profile
id. Check the active set of profiles and types, and the layer of each in `status`.

**Acceptance Scenarios**:

1. **Given** a pack with profiles `a` and `b`, and a bundle with its own profile `b`, **When**
   memortex loads the bundle, **Then** the active profile `a` comes from the pack and the active
   profile `b` comes from the bundle, and `status` shows the layer of each.
2. **Given** a pack folder that `bundle.yaml` does not enable, **When** memortex loads the bundle,
   **Then** nothing from that pack is active.
3. **Given** `bundle.yaml` enables a pack that does not exist, **When** memortex loads the bundle,
   **Then** it reports an error with the file, the line and the column, and the other layers keep
   working.
4. **Given** the local config, **When** it tries to declare a profile, a card type or a team
   source, **Then** memortex rejects it with an error; the local config holds paths and keys only.

---

### User Story 4 - A broken part of a bundle does not stop the rest (Priority: P2)

A team member makes a mistake in one profile file (broken YAML or an unknown card type). memortex
reports the error with the file, the line and the column, disables only that profile, and keeps
all other profiles, types and card generation running.

**Why this priority**: A bundle is shared. One mistake must not stop card generation for the whole
team.

**Independent Test**: Use fixture bundles with one broken profile, one broken card type and one
broken rule file. Check the errors in `status` and the log, and check that the other parts stay
active.

**Acceptance Scenarios**:

1. **Given** a profile file with broken YAML, **When** memortex loads the bundle, **Then** `status`
   and the log show the file, the line and the column, the profile is disabled, and other profiles
   stay active.
2. **Given** a rule that points to a disabled or missing profile, **When** a source matches that
   rule, **Then** the system skips the rule and checks the next rules; if no other rule matches,
   the source gets the built-in default profile. A warning names the skipped rule.
3. **Given** a broken card type file, **When** memortex loads the bundle, **Then** that type is not
   declared, and the profiles that allow it are disabled with an error that names the type.

---

### User Story 5 - A profile change re-queues only its own cards (Priority: P3)

The team improves a profile. memortex finds the cards made with the old version of that profile
and queues their segments again. The daily budget applies. Cards made with other profiles stay as
they are.

**Why this priority**: Without this step, old cards keep the old parsing for ever. It comes after
the main flow works.

**Independent Test**: Make cards with two profiles from fixture segments. Change one profile. Check
that only the cards of that profile are queued again, and that the queue stops at the daily budget.

**Acceptance Scenarios**:

1. **Given** cards made with profiles `a` and `b`, **When** the version of profile `a` goes up,
   **Then** only the segments of cards made with `a` and an older version are queued again.
2. **Given** an edit of profile `a` without a higher version, **When** memortex reloads the bundle,
   **Then** no card is queued again, new cards use the new text, and `status` shows a warning.
3. **Given** a re-queue that is larger than the daily budget, **When** the budget is used up,
   **Then** the rest waits for the next day, and the old cards stay searchable until their new
   cards are ready.
4. **Given** no bundle, **When** memortex starts after the upgrade, **Then** no card is queued again
   and search results stay the same (SC-9).

---

### Edge Cases

- No bundle is configured: the active set is the built-in defaults only; the system prompt, the
  card types and the prompt version are the same as before this feature.
- The allowlist of feature 030 is invalid, but `profiles/` and `card-types/` are valid: profiles
  and types still work; scope stays fail-closed as feature 030 defines.
- A source matches several rules: the first matching rule wins (see Assumptions).
- A profile allows no types at all, or only types that are not declared: the profile is disabled
  with an error.
- A pack or the bundle declares a profile with the id `default`: the id is reserved for the
  built-in default profile, so that profile is disabled with an error. The built-in default stays
  in use for sessions, notes and unmatched files.
- A profile excludes `run`, but the segment is an autonomous run: `run` stays allowed for run mode
  (see Assumptions).
- A custom type has the same id as a built-in type: the higher layer replaces the description; the
  type id stays the same, so existing cards stay valid.
- A card type is removed from the bundle, but old cards have it: the old cards stay searchable with
  their type; they are not invalid in the database.
- Two packs declare the same id: the pack listed later in `bundle.yaml` wins, and `status` shows it.
- A profile file has an unknown key: error with the file, the line and the column, as in feature
  030.
- Profile instructions contain text that looks like a secret: the text goes through redaction
  before a log or `status` shows it.
- The bundle changes while the daemon runs: the new profiles and types apply to new cards without a
  restart, in 5 minutes or less (see Assumptions).

## Requirements *(mandatory)*

### Functional Requirements

#### Bundle layout and layers

- **FR-001**: The system MUST read these parts of the bundle folder from feature 030:
  `bundle.yaml`, `profiles/`, `card-types/` and `packs/<id>/`. Feature 030 already reads
  `sources.yaml`.
- **FR-002**: `bundle.yaml` MUST accept a list of enabled packs by id. A pack MUST be a folder
  `packs/<id>/` with the same inner layout for `profiles/` and `card-types/`.
- **FR-003**: The system MUST build the active set of profiles and card types from four layers,
  from general to specific: built-in defaults, enabled packs, the bundle, the local config.
- **FR-004**: An item with the same id on a higher layer MUST replace the item of the lower layer
  as a whole. Among packs, a pack listed later in `bundle.yaml` MUST be the higher one.
- **FR-005**: The local config MUST hold only paths and keys. It MUST NOT declare profiles, card
  types or rules, and it MUST NOT widen scope. A violation MUST be an error with its position.
- **FR-006**: The built-in defaults MUST hold the built-in card types of `card.schema.json` and one
  built-in default profile. The built-in default profile MUST produce the same system prompt and
  the same allowed types as before this feature.
- **FR-007**: The core MUST ship no industry packs and no team-specific card types or profiles.

#### Profiles and rules

- **FR-008**: The folder `profiles/` MUST hold profile files and a rule list `path glob → profile
  id`. Each profile MUST have an id, a version, instructions, and a list of allowed card types.
- **FR-009**: For each segment, the system MUST choose one profile by the rules. A segment that
  matches no rule MUST get the built-in default profile.
- **FR-010**: Rules MUST apply only to segments of the markdown source (feature 031). The glob
  MUST match the file path relative to its configured source folder, with `/` as the separator, so
  one bundle gives the same result on every machine. Segments of all other sources (Claude Code
  sessions, manual notes and others) MUST get the built-in default profile. A rule MAY name its
  source kind with the key `source`; when the key is missing, the kind is `markdown`. Any other
  value MUST give a problem with file, line and column, and the system MUST skip that rule.
- **FR-011**: A profile MUST add its instructions to the system prompt of `card-prompt.md`. The
  base system prompt MUST stay the same; the profile text MUST come in a separate, marked part.
- **FR-012**: A profile MUST restrict the card types that the model may return for its segments.
  The answer schema and the profile part of the system prompt MUST list only the allowed types.
  The base system prompt keeps its fixed type descriptions. The system MUST reject an answer with
  another type through the existing validation and retry rules (FR-42 of the PRD).
- **FR-013**: The type `run` MUST stay allowed for segments in run mode, also when a profile does
  not list it.
- **FR-014**: A profile MUST NOT change the scope of any item. Scope MUST come only from feature
  030.

#### Custom card types

- **FR-015**: The folder `card-types/` MUST declare custom card types. Each type MUST have an id and
  a description that tells the model when to use it.
- **FR-016**: A declared custom type MUST extend the list of card types of `card.schema.json` for
  validation. A card with a type that no layer declares MUST fail validation.
- **FR-017**: A card of a custom type MUST be stored, searched and shown like a card of a built-in
  type.
- **FR-018**: A custom type id MUST start with a lower case letter, MUST hold only lower case
  letters, digits and `-`, and MUST be 2…40 characters long. A built-in type id is also allowed.

#### Errors and isolation of broken parts

- **FR-019**: The system MUST report each bundle error (broken YAML, unknown key, unknown card type,
  missing pack, missing profile in a rule, bad id) with the file, the line and the column, in the
  same format as `config.toml` errors and feature 030 errors.
- **FR-020**: A broken profile, card type or rule MUST be disabled alone. The rest of the bundle,
  card generation and search MUST keep working.
- **FR-021**: A profile that allows a type that is not declared MUST be disabled with an error that
  names the type.
- **FR-022**: Text from bundle files that goes to the log or to `status` MUST pass through
  redaction (`internal/redact`).

#### Status

- **FR-023**: `status` MUST list the active profiles with their id, version and source layer
  (built-in, pack id, bundle), the number of declared custom types, and the bundle errors.

#### Card records and re-queue

- **FR-024**: Each new card MUST record the profile id and the profile version, next to the model
  and the prompt version (FR-44 of the PRD). Cards made before this feature MUST read as the
  built-in default profile.
- **FR-025**: When a profile changes, the system MUST queue again only the segments of cards made
  with that profile and an older version. Cards of other profiles MUST NOT be queued again.
- **FR-026**: A profile MUST count as changed only when its `version` field gets a higher value.
  An edit of the profile content without a higher version MUST apply to new cards only and MUST
  NOT queue old cards again. In that case `status` MUST show a warning that names the profile: the
  content changed, but the version did not.
- **FR-027**: Re-queued work MUST respect the daily limits of FR-43 of the PRD. An old card MUST
  stay searchable until its new card replaces it.
- **FR-028**: A change of a rule that moves a segment to another profile MUST queue that segment
  again, under the same budget rules.
- **FR-029**: With no bundle, the system MUST NOT queue any card again after the upgrade.

#### Reload

- **FR-030**: A change in `bundle.yaml`, `profiles/`, `card-types/` or an enabled pack MUST apply
  to new cards without a daemon restart.

### Key Entities

- **Settings bundle**: the folder from feature 030. In this feature it also gives packs, profiles,
  rules and custom card types.
- **Layer**: one source of settings: built-in, a pack, the bundle, the local config. Layers have a
  fixed order from general to specific.
- **Pack**: a reusable folder `packs/<id>/` inside the bundle with its own profiles and card types.
  It is active only when `bundle.yaml` enables it.
- **Profile**: id, version, instructions for the card maker, allowed card types, source layer.
- **Rule**: a path glob and a profile id. The first matching rule chooses the profile of a segment.
- **Card type**: id and description. Built-in types come from `card.schema.json`; custom types come
  from `card-types/`.
- **Card (extended)**: an existing card that now also records the profile id and version.
- **Bundle problem**: a file, a line, a column and a message, as in feature 030.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With no bundle configured, a fixed query set gives the same results before and after
  the upgrade, and 0 cards are queued again (intent SC-9).
- **SC-002**: On a fixture bundle, 100% of segments that match a rule get cards with that profile
  id and version, and 100% of segments that match no rule get the built-in default profile.
- **SC-003**: On fixture answers, 100% of cards with an undeclared or a not-allowed type fail
  validation, and 100% of cards with an allowed custom type pass.
- **SC-004**: For each fixture error type, the report names the right file, line and column, and
  all other profiles and types stay active.
- **SC-005**: After a change of one profile, 0 cards of other profiles are queued again, and the
  daily card and cost limits are never exceeded by the re-queue.
- **SC-006**: A change in the bundle applies to new cards in 5 minutes or less, without a restart.
- **SC-007**: On the control set of feature 030, team-level queries still return 0 personal items
  with profiles active (NFR-09).

## Assumptions

- The bundle path, the bundle id and the fail-closed allowlist come from feature 030 and stay as
  they are.
- Rule order: rules are checked in file order; the first match wins. Rules of a higher layer are
  checked before rules of a lower layer.
- A custom type adds only an id and a description. It does not add new card fields; the other
  fields of `card.schema.json` stay the same for all types.
- The atom types and entity kinds of `card.schema.json` stay fixed; only card types are extensible.
- After a re-queue, the new cards of a segment replace its old cards in one step: the old cards
  stay searchable until the new result is saved, and then the system deletes them. This extends
  the current replace rule of card generation, which deletes cards by batch only.
- The prompt version of the base system prompt does not change because of this feature; the profile
  id and version describe the extra part.
- Bundle reload uses the same watch or poll period as the allowlist reload of feature 030 (5
  minutes or less).
- The docs show one short example of a bundle with one pack, one profile and one custom type. Tests
  use a fixture pack in `testdata/`.
- A UI or an API to edit bundles is out of scope.

## Traceability *(shod-speckit)*

- **Intent**: G-7, SC-9
- **PRD**: US-13; FR-86, FR-88, FR-40, FR-43, FR-44; NFR-09 (no regression); §5 row 032
- **Deferred**: workflow schemas in the bundle (`workflows/`, FR-100) → feature 035; MCP scope and
  client profiles (FR-94…FR-97) → feature 034; due items (FR-87) → feature 033; the allowlist and
  scope (FR-90…FR-93) → feature 030
