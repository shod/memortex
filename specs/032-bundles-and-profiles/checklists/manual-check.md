# Manual Check: Feature 032 (T058)

Run of `quickstart.md` sections 2–5 by hand.

- **Date**: 2026-11-29
- **Build**: `bin/memortex.exe` from branch `032-bundles-and-profiles` (commit `dc8b9da`)
- **Bundle**: copy of `internal/bundle/testdata/profiles-valid/`
- **Provider**: `claude-cli` / `haiku` (real LLM calls)
- **Setup**: own data folder, `api_port = 47931`, `panel_port = 47932`, one markdown source.
  The live daemon on port 47821 was not touched.

## Result

| Section | Step | Result |
|---------|------|--------|
| 2. No bundle | `status` has no `profiles:` line | PASS |
| 2. No bundle | same search results, 0 re-queued | PASS |
| 3. Fixture bundle | `profiles:` line, one line per profile with its layer, no `!` profile lines | PASS |
| 3. Fixture bundle | card has profile id and version of the matching profile | PASS |
| 3. Fixture bundle | card type is one of the allowed types | PASS |
| 4. Broken profile | `! profile error: <file>:<line>:<col>: unknown key ...` | PASS |
| 4. Broken profile | profile `disabled`, other profiles `active` | DIFFERS (see N-2) |
| 4. Broken profile | no segment re-queued | PASS |
| 5. Version bump | `requeued_total` grows only by the segments of that profile | PASS |
| 5. Version bump | old cards stay searchable until the new cards exist | PASS |
| 5. Same version, new text | no re-queue, drift warning on the profile line | PASS |

## Evidence

### Section 2: no bundle

The daemon started on the database that already held profile rows. The config had no
`[bundle]` table.

- `Scope: no bundle · personal 2`; no `profiles:` line.
- `queue: 0 pending, 0 processing, 0 failed`.
- `memortex search kickoff` returned the same two cards.

### Section 3: fixture bundle

`status` showed `profiles: 3 (3 active, 0 disabled) · packs: base · custom types: 2`:

```text
default        v1  builtin
meeting-notes  v3  bundle
runbook        v1  pack:base
```

The file `src/notes/meetings/2026/kickoff.md` matched the rule `notes/meetings/**/*.md`.
Two cards came out, both with `profile_id = meeting-notes` and `profile_version = 3`.
Their types were `decision` and `task`. The profile allows `decision`, `task` and `incident`.
The `llm_calls` row had the same profile id and version.

### Section 4: broken profile

After the key `instruction:` was added, the next reload (2 minutes or less) printed:

```text
! profile error: profiles/meeting-notes.yaml:9:1: unknown key "instruction"
! profile error: packs/base/profiles/meeting-notes.yaml:3:18: profile_version went down from 3 to 1
```

`requeued_total` stayed 0.

### Section 5: version bump

1. The typo was removed and `profile_version` went from 3 to 4.
2. After the reload: `meeting-notes  v4  bundle`, `requeued_total` = 1 (one segment), and the
   old cards #1 and #2 stayed searchable while the segment waited in the queue.
3. The carder made cards #3 and #4 with `profile_version = 4`. Then the old cards were gone.
4. One sentence was added to `instructions` with `profile_version` still 4. The profile line
   showed `! content changed, profile_version is the same`. `requeued_total` stayed 1.

## Notes

### N-1: rule paths start at the source root (documentation)

A rule glob matches the path **relative to the markdown source root**. In the first run the
source root was the `notes` folder, so the file path was `meetings/2026/kickoff.md`. The rule
`notes/meetings/**/*.md` did not match, and the card got the profile `default`. Quickstart
step 3.3 does not say this. Fix: say that the source root is the parent of `notes/`.

### N-2: a broken profile file falls back to a lower layer (documentation)

Quickstart step 4 says the profile becomes `disabled`. In the fixture the pack `base` has a
profile with the same id. The broken bundle file is dropped, so the pack profile wins, and the
profile stays `active`. This follows the layer model and `research.md` (a lower version keeps
the profile active). A profile is `disabled` only when no lower layer has the same id.
Fix: change step 4 or use a profile id that only the bundle has.

### N-3: version and layer disagree in the broken state (INFO)

While the bundle file was broken, `status` showed `meeting-notes  v3  pack:base`. The pack
file has `profile_version: 1`. The version comes from the guard (the last good version), the
layer comes from the winning file. The extra problem line `profile_version went down from 3 to 1`
explains it, but the single line is easy to misread.

### N-4: test setup (not a feature problem)

- A daemon with its own data folder still reads the real Claude Code sessions of the user
  (`%USERPROFILE%\.claude\projects`). The first run queued 131 real segments. The next runs
  used an empty `USERPROFILE` and `CLAUDE_CONFIG_DIR` set to the real folder, so that the
  `claude` CLI could still log in.
- Command flags must come before the query: `memortex search --config ... kickoff`. After the
  query the flags are not read, and the command opens the default store.
- The fixture `sources.yaml` has a folder without a local path. `status` shows
  `! bundle error: sources.yaml:7:5: folder "team-notes" has no path ...`. This is expected.
