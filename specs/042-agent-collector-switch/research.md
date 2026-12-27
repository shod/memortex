# Research: Config Switch for Agent Session Collectors

Feature: [`spec.md`](spec.md). Plan: [`plan.md`](plan.md). The sources are the code on `main`.

## R1. Config form

- **Decision**: One table `[collectors]` with one boolean key per agent: `claude_code`, `codex`,
  `cursor`. `true` is on (default), `false` is off.
- **Rationale**: The key names equal the source kinds, so no mapping table is necessary. A boolean
  is the usual on/off form in TOML.
- **Alternatives**: One table per agent (`[collectors.codex] enabled = false`) gives more text for
  one value. A list `disabled = ["codex"]` cannot show the default of each agent in the template.

## R2. Unknown names and wrong types

- **Decision**: The raw field is a free map (`map[string]any`) without a `toml` tag, the same trick
  as `mcp.profiles`. `config` checks it by hand. A known key with a value that is not a boolean
  gives a `*config.Error` with the key name and the position, and no value text. An unknown key
  gives an entry in `Config.CollectorProblems`. The daemon logs one warning per entry.
- **Rationale**: The decoder rejects unknown fields (`DisallowUnknownFields`). A struct would stop
  the start for an unknown agent name, against FR-010.
- **Consequence**: `TestTemplateKeysMatchStructs` takes its keys from the `toml` tags and rejects a
  template line for any other key. The test therefore adds the three `collectors.<kind>` keys to its
  list of expected keys. All old checks stay. A separate test checks the three template lines.
- **Safety**: The key name is user text. The log masks it and cuts it, the same as for the
  `[markdown]` problems.

## R3. Zero value of the resolved setting

- **Decision**: The resolved type stores "off" flags (`ClaudeCodeOff`, `CodexOff`, `CursorOff`).
- **Rationale**: Many tests build a `Config` by hand. The zero value must keep all collectors on
  (SC-005).

## R4. Where the daemon stops an off collector

- **Decision**: Three places, all fed by `cfg.Collectors`:
  1. `runDaemonWith` does not call `ensureClaudeCodeSource` or `ensureCodexSource` for an off kind
     (FR-007).
  2. `startClaudeCodeWatchers` skips a source of an off kind (FR-002).
  3. The scheduler gets the option `WithOffKinds`. The timer pass, `Trigger`, `TriggerAll` and
     `TriggerSources` start no run for an off kind. `TriggerReport` gets the list `Off`.
- **Rationale**: The scheduler and the watcher function are the only callers of the collector
  factories. No job runs, so no session file is read and no sync run row is written.
- **Alternatives**: To write `sources.enabled = 0` breaks FR-012 and Assumption "not stored in the
  database". Not to register the factory gives the warning "no job factory for source kind".

## R5. How queued segments wait

- **Decision**: `store.NextBatch` gets a variadic option `SkipSourceKinds(kinds...)`. All three
  selections use it: the requeued batch, the retry batch and the new batch. The query is constant
  and reads the kinds with `json_each(?)` (gosec G202). The carder gets the option
  `WithSkipSourceKinds`, and `buildCarderRunner` sets it from the config.
- **Rationale**: `NextBatch` is the only entry to an LLM call for a queued segment. A batch holds
  the segments of one item, so one batch has one source kind.
- **Consequence**: Status, attempts and order do not change (FR-004). A segment that was
  `processing` at a crash goes back to `pending` by the usual recovery, then waits.
- **Retries**: A due `failed` batch also waits. A retry is an LLM call (SC-002).
- **Alternatives**: A new segment status needs a migration and changes the rows, against FR-004.

## R6. What "no LLM call for new work" does not cover

- **Decision**: The contradiction check, the case router and the profile runner do not change.
- **Rationale**: FR-004 and SC-002 cover only the card queue. These runners work on stored cards,
  and FR-005 keeps stored cards in use. An off collector makes no new card, so it gives them no new
  work.

## R7. Presentation of an off collector

- **Decision**: The stored rows do not change. The read side changes in one place per surface:
  - `GET /sources`, `GET /status` and `memortex status` mark a source of an off kind with
    `disabled_by_config`.
  - For such a source they leave out the warnings, the backfill progress, and the status and error
    of the last sync. The time of the last sync stays.
  - They add the block `collectors_off`: one entry per off kind with the stored counts.
- **Rationale**: FR-009 asks for no failed or stalled state. A filter on the server side covers
  the CLI, the TUI, the panel and the tray at the same time. FR-005 allows this: the views leave
  these fields out, and no row is deleted or changed.
- **Kind without a source**: `collectors_off` has an entry with `sources: 0`. So `status` shows all
  off collectors (SC-006).

## R8. Manual sync

- **Decision**: `SyncAnswer` gets the field `off` (source names, left out when empty). The HTTP
  status stays 202. The panel shows a fixed notice. The tray shows one message. The user pause is
  checked first, as today.
- **CLI and TUI**: `memortex` has no sync command, and the TUI has no sync key. So the manual sync
  paths are the API, the tray and the panel (User Story 1, scenario 5). This feature adds no sync
  command.

## R9. Doctor

- **Decision**: The retention check of Claude Code gives SKIP when `claude_code` is off. The
  collector check ("last session") gives SKIP when `claude_code` and `codex` are both off.
- **Rationale**: Both checks warn about collection. FR-009 forbids new warnings for an off
  collector.

## R10. The CLI and a daemon with an older config

- **Decision**: `memortex status` reads the config file, the same as for all other settings. The
  local API shows the config that the daemon read at its start.
- **Consequence**: Between a config change and the restart, the two answers can differ. The user
  guide says "Restart the daemon after a change".

## R11. Database

- **Decision**: No migration. One new read query counts the stored data of a source kind.
