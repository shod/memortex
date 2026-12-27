# Research: MCP Server

All unknowns of the Technical Context are resolved below. No `NEEDS CLARIFICATION` remains.

## R1. MCP library: official Go SDK v1.8.0

- **Decision**: Use `github.com/modelcontextprotocol/go-sdk` v1.8.0 (latest stable, 2026-09-04),
  package `mcp`. Register tools with the generic `mcp.AddTool[In, Out]`, serve with
  `server.Run(ctx, &mcp.StdioTransport{})`, test with `mcp.NewInMemoryTransports()` and
  `mcp.NewClient`.
- **Rationale**: The constitution names this SDK. `AddTool` infers the input and output JSON
  schemas from Go structs (via `github.com/google/jsonschema-go`), validates the input and turns a
  handler error into a result with `IsError: true`, which is FR-006. It is pure Go (NFR-04) and needs
  Go 1.25+ (we use 1.27).
- **Alternatives considered**: hand-written JSON-RPC over stdin (more code, protocol drift risk);
  `mark3labs/mcp-go` (not official, the constitution names the official SDK).
- **License and maintenance**: MIT; maintained by the MCP organization together with Google;
  regular releases. Transitive modules: `jsonschema-go`, `uritemplate`, `segmentio/encoding`,
  `golang-jwt`, `x/oauth2` (the last two are for HTTP auth and are not used by STDIO, but they are in
  the module graph).

## R2. Server lifecycle and exit

- **Decision**: `mcpCommand` builds the server, installs a signal context (`os.Interrupt`, and
  `SIGTERM` on Linux) and calls `Run`. `Run` returns when stdin reaches EOF or the context ends;
  both give exit code 0 (FR-007). A transport error other than EOF gives exit 1 with one stderr
  line. Logs go to stderr with the existing `logModeMCP`; stdout is owned by the transport.
- **Rationale**: MCP hosts stop servers by closing stdin. A clean 0 avoids "server crashed"
  messages in the host.

## R3. Lazy read-only store open

- **Decision**: `internal/mcpserver` takes an `Opener` (a function that returns `*store.Store`).
  The first tool call opens the store with `store.Open(ctx, path, store.ReadOnly)`. A failed open is
  not cached: the next call tries again. A successful open is kept until exit. A missing file gives
  the tool error `brain database not found at <path>; start the daemon: memortex run`; a schema
  mismatch gives `brain database schema is version <found>, this memortex needs <want>; update
  memortex or start the daemon to migrate`.
- **Rationale**: FR-005 needs the handshake to work without a database, so the agent can show a
  useful message. The daemon may create the database later; a retry picks it up without a restart.
- **Alternatives considered**: open at start and exit 1 (the host shows only "failed to start",
  and the agent cannot tell the user what to do).

## R4. Input validation

- **Decision**: Input structs carry `jsonschema` descriptions; the SDK checks types and required
  fields. Handlers check ranges and values: `query` 1–1000 runes after trim; `limit` 1–50; `days`
  1–365; `type` in the 8 card types; `id` ≥ 1. Unknown fields are rejected by the inferred schema
  (`additionalProperties: false`). Errors list the allowed range or values.
- **Rationale**: Clear errors let the agent fix its call by itself (spec edge cases).

## R5. Profile file parsing (no LLM)

- **Decision**: Read the file as bytes; drop a UTF-8 BOM; normalize CRLF to LF; reject size
  > 64 KB and invalid UTF-8 (FR-067). Split at lines that start with `##` (level-2 heading
  outside fenced code blocks). Text before the first `##` (after trim, excluding a single `#`
  title line) is section "Profile". A file with no `##` and non-empty text is one section "Profile".
  Empty sections (no text after trim) use the heading as the summary.
- **Card mapping**: title = heading (max 120 runes); summary = section text (max 1 500 runes, "…"
  when cut); keywords = title + section text (max 4 000 runes) so FTS finds every word; questions
  empty; atoms `[]`; type `person`; importance 3; pinned; no project; namespace `personal`;
  `occurred_at` = file modification time; model `profile`; prompt version 0 is not allowed by the
  store, so 1; tokens and cost 0.
- **Rationale**: FR-062, FR-064. The profile is written by the user and is already short; an LLM
  adds cost and drift. Keywords give search all the words without new columns.

## R6. Redaction of the profile

- **Decision**: Run `redact` over the whole normalized file text once, before the split. The
  redaction count goes to the sync run counters.
- **Rationale**: One pass is simpler and catches secrets that cross a heading line. Constitution II.

## R7. Change detection and id stability

- **Decision**: The source cursor stores `sha256:<hex>` of the raw file bytes. Same hash → no write,
  sync run `ok` with zero changes (FR-065). Different hash → `ReplaceProfileCards` in one
  transaction: for each section at position `i` (seq `i`), update the card with `(item_id, seq=i)`
  only when its title, summary or keywords differ, else leave it; insert new positions; delete
  cards with seq ≥ number of sections. The item row is updated with the new `occurred_at`.
- **Rationale**: FR-065 asks that unchanged sections keep their id and date. The existing unique key
  `(item_id, seq)` gives the position key without a migration. The FTS triggers keep the index right.
- **Trade-off**: inserting a section in the middle shifts later positions, so their cards are
  updated in place (same ids, new text). This matches the spec ("the card of the section at the same
  position keeps its id").

## R8. Profile source, item and warnings

- **Decision**: `run` ensures one source row: kind `manual`, name `profile`, interval 900 s,
  `config_json` `{}`. The item row: kind `note`, external id `profile.md`, title "Profile",
  url = absolute file path. Warnings use the existing `source_warnings` table with kinds
  `profile_missing` and `profile_invalid`; the message holds the path only, never file text. A good
  read clears both warnings.
- **Rationale**: `status` already lists source warnings (feature 004), so the user sees the problem
  without new UI. A missing file keeps the cards (FR-066).

## R9. Profile path setting

- **Decision**: Store setting `profile.path` (text). Empty or missing → `DefaultProfilePath` = the
  folder of the resolved `config.toml` + `profile.md` (Windows `%APPDATA%\memortex\profile.md`,
  Linux `$XDG_CONFIG_HOME/memortex/profile.md`). A relative value is resolved against the config
  folder. The setting is read on each sync, so a change works without restart (PRD FR-06).
- **Rationale**: PRD FR-52 "path in settings"; the config contract says product settings live in
  the store. No migration: the default depends on runtime paths, so it is not seeded.

## R10. Answer shape and size

- **Decision**: Each result has one `TextContent` block and `StructuredContent` (the typed `Out`
  value; the SDK also fills the output schema). Text form for a short card:

  ```text
  #42 decision · memortex · 2026-11-03 · SQLite chosen over Postgres
     One-file database, no server, FTS5 for search. …
  ```

  The summary in short cards is cut at 400 runes with "…" (full text is in `get_card`). The
  `search` text starts with `Found N cards for "<query>":`; an empty result says
  `No cards found for "<query>".` Structured fields use snake_case.
- **Rationale**: FR-051, FR-052. 8 × (≈ 40 + 120 tokens) ≈ 1 300 tokens, under 2 000. The token test
  uses a rough count of `len(runes)/3` for mixed RU/EN text, which over-estimates real tokens.

## R11. Queries for `recent`, `about_me`, `get_card`

- **Decision**: New read methods in `internal/store` (see [contracts/store-api.md](contracts/store-api.md)):
  `RecentCards` (namespace, optional project slug, since, limit; `ORDER BY occurred_at DESC, id
  DESC`; index `idx_cards_ns`), `ActiveProjects` (cards with a project in the last 30 days, grouped,
  up to 10 projects, top 3 titles per project with `ROW_NUMBER()`), `ProfileCards` (pinned `person`
  cards of the profile item, by seq), `CardDetail` (card + project slug + entities + up to 5 linked
  cards in both directions, by weight then date + source reference from `items` and `sources`).
  "Last N days" is `occurred_at >= now − N×24 h` in UTC.
- **Rationale**: Keeps SQL in the store layer; the MCP server stays thin. All are single queries
  well under 50 ms on 10 000 cards.

## R12. Agent setup documentation

- **Decision**: Add `docs/mcp-setup.md` with the Claude Code command
  (`claude mcp add --scope user brain -- <abs path>\memortex.exe mcp`) and the Claude Desktop
  `claude_desktop_config.json` entry. The daemon does not edit agent settings (spec Assumptions).
