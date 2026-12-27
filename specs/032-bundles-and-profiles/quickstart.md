# Quickstart: Validate Feature 032

This guide proves the feature end to end. File formats: [contracts/bundle-files.md](contracts/bundle-files.md).
Prompt and validation: [contracts/prompt-and-validation.md](contracts/prompt-and-validation.md).
Status: [contracts/status-output.md](contracts/status-output.md).

## Prerequisites

- Feature 030 (bundle path, allowlist) and feature 031 (markdown source) are merged.
- `mise install` is done.

## 1. Automated checks

1. Run `mise run test`.
2. Make sure these test groups pass:
   - `internal/bundle`: layer resolution, the glob matcher, one fixture per problem type.
   - `internal/carder`: the default profile sends the same prompt and schema bytes; a bundle
     profile adds the block and narrows the enum; a not-allowed type fails validation.
   - `internal/store`: migration, `FindReuse` with the profile, re-queue keeps old cards until the
     new result is saved.
   - `internal/app`: the drift pass (version bump, rule change, guard on problems), reload in 5
     minutes or less, status block.
3. Run `mise run check`. It must pass.

## 2. No bundle (intent SC-9)

1. Start the daemon with no `[bundle] path`.
2. Run `memortex status`.
3. Expect: no `profiles:` line.
4. Run a fixed query set before and after the upgrade.
5. Expect: the same results and 0 re-queued segments.

## 3. Manual run with the fixture bundle

1. Copy the fixture bundle from `internal/bundle/testdata/profiles-valid/` to a temporary folder.
2. Set `[bundle] path` in `config.toml` to that folder.
3. Add a markdown source folder with a file `notes/meetings/2026/kickoff.md` that matches a rule.
   A rule glob matches the path relative to the source root. Set the source root to the parent
   of `notes/`. If the root is `notes/` itself, the path is `meetings/2026/kickoff.md`, the
   rule does not match, and the card gets the profile `default`.
4. Run `memortex status`.
5. Expect: the `profiles:` line, one line per profile with its layer, no `!` lines.
6. Wait for card generation.
7. Run `memortex search kickoff`.
8. Expect: the card has the profile id and version of the matching profile, and its type is one
   of the allowed types.

## 4. Broken profile

1. Add a key `instruction:` (a typo) to one profile file of the temporary bundle.
2. Wait 2 minutes for the next reload.
3. Run `memortex status`.
4. Expect: a line `! profile error: profiles/<file>.yaml:<line>:<column>: unknown key ...`
   and no segment is re-queued. The other profiles stay `active`.
5. Expect for the broken profile:
   - If no lower layer has a profile with the same id, the profile is `disabled`.
   - If a pack has a profile with the same id (as in the fixture, `meeting-notes` in pack
     `base`), the broken file is dropped and the pack profile takes over. The profile stays
     `active`, and `status` shows the layer `pack:base`.

## 5. Version bump

1. Fix the typo.
2. Raise `profile_version` of one profile by 1.
3. Wait for the reload.
4. Expect: `requeued_total` in the status block goes up only by the number of that profile's
   segments; the old cards stay searchable until their new cards exist.
5. Change the instructions of the same profile without a new `profile_version`.
6. Expect: no re-queue, and the status line of the profile shows the drift warning.
