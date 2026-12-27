# Research: Manual Notes and Memory CLI

## R1. A new tool `record_note`, not a mode of `record_outcome`

- **Decision**: Add the MCP tool `record_note` and the CLI command `note`.
- **Rationale**: `record_outcome` needs a required summary of a whole implementation and makes an
  `outcome` card plus decision cards. A short fact needs one text and one card. Two names keep the
  agent instructions clear: `record_outcome` after an implementation, `record_note` for one fact.
- **Alternatives**: make `summary` optional in `record_outcome` (changes a contract of 018 and mixes
  two meanings); a `type` flag on `record_outcome` (same problem).

## R2. Write logic in `internal/outcome`

- **Decision**: Put `NoteInput`, `ValidateNote`, `MaskNote`, `NoteHash`, `BuildNote` and
  `NoteRecorder` into `internal/outcome`, next to the outcome code.
- **Rationale**: The note path uses the same helpers (title cut to 120 runes, tag cleaning, masking,
  hash format). The package already may import `store` and `redact`. No new arch component.
- **Alternatives**: a new package `internal/note` (a new component for ~150 lines; constitution VIII).

## R3. Transport: `POST /notes`, same channel as outcomes

- **Decision**: New route `POST /notes` in `internal/api`, `apiproto.NoteRequest`/`NoteAnswer`,
  `apiclient.RecordNote`. `mcpserver.Daemon` gets `RecordNote`; the existing app adapter
  (`mcpdaemon.go`) implements it. The CLI `note` command uses the same adapter.
- **Rationale**: Constitution IV: only the daemon writes. The route reuses auth, the body limit
  (64 KiB is enough: 2000 + 1000 + tags), the error format and the "daemon does not run" mapping of
  018. The route works while the user pause is on (same as `/outcomes`).
- **Alternatives**: the CLI opens the store read-write when the daemon is stopped (breaks the single
  writer rule and the lock).

## R4. Masking and duplicate key

- **Decision**: The daemon masks `text`, `reason` and each tag with `redact.Default()` first. The
  duplicate key is `sha256(type + "\n" + project + "\n" + masked text)`, stored as the item
  `external_id` with the prefix `note:`. A unique conflict returns the existing card id with
  `duplicate: true`.
- **Rationale**: Same pattern as 018 R4/R5. The reason is not in the key: a second call with a new
  reason for the same decision is a duplicate (spec FR-007). Masking before hashing means a secret
  never reaches the store, even as a hash input.

## R5. Card shape

- **Decision**: One source row of kind `manual`, name `manual` (created on first use). One item per
  record: kind `note`, title = card title, `project_id` optional. One card:
  - `card_type` = `decision` or `note`;
  - `title` = first line of the masked text, cut to 120 runes;
  - `summary` = the whole masked text;
  - `atoms_json` = `[{"type":"reason","text":<reason>}]` for a decision with a reason, else `[]`;
  - `keywords` = tags joined by spaces; `importance` = 4; `occurred_at` = call time (UTC).
  Tags also become `topic` entities; links use the existing rule (`card-prompt.md` §4) like outcome
  cards.
- **Rationale**: `DecisionRows` reads a decision card as title + first `reason` atom, so a manual
  decision appears in `get_decisions` with no change of the read code. Importance 4 matches outcome
  cards (018 R6): a fact the user wrote on purpose ranks above automatic cards.

## R6. One shared read implementation

- **Decision**: Add exported methods on `*mcpserver.Server`:
  `Decisions(ctx, DecisionsArgs) (DecisionsAnswer, string, error)`,
  `Recent(ctx, RecentArgs) (RecentAnswer, string, error)`,
  `Card(ctx, id int64) (FullCard, string, error)`.
  Each opens the store with the server opener, runs the existing tool logic and returns the answer
  struct and the text block. The MCP tool handlers call these methods and wrap the result. The CLI
  builds the server with the existing `newMCPServer(cfg)` and calls the same methods.
- **Rationale**: Issue #24 asks for one shared function. The answer structs already have JSON tags
  (they are the MCP structured content), and the text formatters already exist. `app` may import
  `mcpserver`; `mcpserver` imports stay `[search, store]`.
- **Alternatives**: move the query code into `store` (the formatting and argument checks belong to the
  tool layer); call the MCP server over an in-memory transport from the CLI (more code, slower, no
  gain).

## R7. CLI output and errors

- **Decision**: Without `--json` the CLI prints the same text block as the MCP tool. With `--json` it
  prints the answer struct as one JSON value plus a newline. A `userError` of the tool (bad limit,
  unknown project, card not found) prints its text on stderr and exits 1. Flag errors, a missing
  argument or a non-number id exit 2. A missing store prints `store not found: <path>` and exits 1.
- **Rationale**: Same answer as MCP (SC-002); exit codes of the 002 CLI contract (FR-025).

## R8. Project of the current folder

- **Decision**: `decisions` and `note` without `--project` use `currentProjectSlug(cwd)` (masked cwd,
  same rules as the collector and the MCP server). `decisions` without a project from a folder without
  a project is a usage error (exit 2). `note` without a project stores the record without a project.
  `recent` without `--project` covers all projects (same as the MCP tool).
- **Rationale**: `get_decisions` requires a project; a hook in a project folder needs no flag.

## R9. Unknown project slug for a record

- **Decision**: An unknown slug creates the project, as `RecordOutcome` does. The slug is trimmed and
  lower-cased.

## R10. SessionStart hook

- **Decision**: `docs/session-start-hook.md` shows a Claude Code `SessionStart` hook in
  `~/.claude/settings.json` (user level) that runs `memortex decisions --limit 10`. Claude Code
  adds the standard output of a `SessionStart` hook to the session context. On a non-zero exit the
  output is not added and the session starts as usual. The page gives the Windows and macOS command
  forms and explains that a folder without a project or an empty brain gives no context.
- **Rationale**: FR-030, US3; no code needed.

## R11. `search` help text

- **Decision**: Summary `search the cards in the store` (no "(debug)"); `internal/app/doc.go` comment
  updated. Flags and output unchanged.

## R12. Card exchange (feature 020)

- **Decision**: No change. Manual cards are own cards of this instance and go through the exchange
  like outcome cards (the exchange does not filter by source kind).
