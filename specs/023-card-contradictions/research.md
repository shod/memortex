# Research: Card Contradiction Detection

All decisions below come from the current code (schema version 5) and the spec. No open questions
remain.

## R1. Where the job lives

- **Decision**: a new package `internal/contradict` with the detection logic (candidate choice,
  prompt, answer check, verdict). A `contradictRunner` in `internal/app` runs it as a background
  loop, like `exchangeRunner` (`internal/app/exchange.go`): a `Wake()` channel, a debounce and a
  15-minute timer.
- **Rationale**: `carder` may not import `search` (`.go-arch-lint.yml`), and card generation is a
  different loop with batches and segments. A separate package keeps `carder` unchanged. The runner
  pattern already exists three times (carder, export, exchange).
- **Alternatives considered**: a step inside `carder.processBatch` (rejected: a check blocks card
  generation, and old cards need a backfill that has no batch); the per-source `scheduler` (rejected:
  it serves collectors only).
- **Arch rule**: new component `contradict` → `store`, `search`, `redact`, `carder`, `queue`.
  `carder` gives the `Provider` interface and its errors; `queue` gives `NextAttempt`, `BudgetDay`,
  `Exceeded`; `search` gives `BuildMatch`.

## R2. Wake-up

- **Decision**: `carderEmitter` (`internal/app/carder.go`) already calls `wakeExport()` after
  `card.created`. It also calls `wakeContradict()`. The note path (`outcomeRecorder.publishCreated`)
  does the same. The 15-minute timer covers the backfill and missed wakes.
- **Rationale**: the hub can be nil when the API is off, so a direct wake is safer than an SSE
  subscription. SC-002 (60 minutes) holds with a 15-minute timer.

## R3. Which cards are scanned

- **Decision**: one scan path for new and old cards. A card needs a scan when it has no row in
  `contradiction_scans`, or when its text hash differs from the stored one. The runner takes up to
  20 such cards per tick, newest first (`occurred_at DESC, id DESC`), and skips cards without a
  project.
- **Rationale**: FR-008 (backfill) and FR-001 (new cards) share code. Newest first gives value fast
  and matches "newest projects first".
- **Text hash**: SHA-256 of `title + "\n" + summary` of the card. Cards have no content hash
  column; this hash is cheap and changes when the LLM rewrites the card.

## R4. Card identity across re-processing

- **Decision**: scans and checked pairs are keyed by card `uid`, not by `id`. Links in `card_links`
  stay keyed by id (existing table).
- **Rationale**: `storeCardsTx` deletes and re-inserts cards of a batch, so ids change, while `uid`
  carries over (`batchIdentitiesTx`). `ON DELETE CASCADE` removes the old links. When the runner
  scans a card with a known `uid` and the same hashes on both sides of a stored pair, it re-applies
  the stored verdict as a link without a new LLM call (FR-005).

## R5. Candidate pairs

- **Decision**: for a scanned card N with project P:
  1. Build the match with `search.BuildMatch(title + " " + keywords)`.
  2. Call `store.SearchCandidates` with `ProjectSlug=P`, `CardType="decision"`, `To=N.occurred_at`,
     `Limit=10`.
  3. Drop N itself, cards that are newer than N (later `occurred_at`, or the same time and a higher
     id), and pairs that already have a stored verdict with the same hashes (or `rejected`).
  4. Keep the best `contradict.max_pairs` (default 3) by BM25.
- **Rationale**: FTS5 only (intent OOS-2, constitution III). BM25 order gives the closest topics.
  N of any type can be the newer card; only decisions are the older card (spec Assumptions).

## R6. LLM call

- **Decision**: reuse the provider that the daemon builds for the carder (`newProvider` in
  `internal/app/carder.go`), with the same model setting. Prompt v1 is embedded in
  `internal/contradict/prompt/system_v1.txt`; the answer schema in
  `internal/contradict/schema/verdict.schema.json`. The input holds the two cards (date, type,
  title, summary, atoms), the older first. All text goes through `redact.Default()` before the call
  (FR-006, constitution II).
- **Answer**: `{"verdict": "supersedes" | "conflicts" | "none", "reason": "<= 200 chars"}`.
  Validation is hand-written, like `carder.Validate`. An invalid first answer gets one repeat with
  the error text; a second invalid answer counts as a failed attempt.
- **Rationale**: one provider config for the user; the PRD FR-41 provider choice applies to both
  jobs.

## R7. Budget and metering

- **Decision**: a new table `contradiction_calls` records every call (provider, model,
  prompt_version, tokens, cost, outcome, budget_day, times). `Store.BudgetUsage` adds its
  `SUM(cost_usd)` to the card cost for the day (FR-007, FR-013). Calls do not count as cards.
- **Sub-limit**: setting `contradict.daily_usd` (default 0.20) caps the detection cost per day.
  The detection stops for the day when its own cost or the total budget (`budget.daily_usd`) is
  reached, and continues the next budget day (SC-003).
- **Rationale**: `llm_calls` has `batch_id NOT NULL` and a CHECK on `outcome`; a change needs a table
  rebuild. A separate table is a small, forward-only migration.
- **Limit errors**: a provider `*LimitError` pauses the runner until its reset time, like the carder.

## R8. Failures and retries

- **Decision**: a failed scan (provider error, two invalid answers) stores `attempts + 1` and
  `next_attempt_at` from `queue.NextAttempt` (15 min, 1 h, 6 h). After 4 attempts the scan gets
  status `failed` and is not tried again until the card text changes.
- **Rationale**: the spec edge case asks for the same retry rules as card generation.

## R9. Marks on the read paths

- **Decision**: a store read `LinkMarks(ctx, cardIDs []int64) (map[int64]Marks, error)` with
  `Marks{SupersededBy, ConflictsWith []int64}`, one query over `card_links` with `IN (...)` for
  `relation IN ('supersedes','conflicts')`. It uses the primary key and `idx_card_links_dst`.
  - `mcpserver` adds the marks to `DecisionItem`, `ShortCard` and `FullCard` (fields
    `superseded_by`, `conflicts_with`, both `omitempty`) and one text line per mark.
  - `api` adds the same fields to `apiproto.SearchHit` and `apiproto.FullCard`.
  - The CLI `search` command (its own writer in `internal/app/search.go`) prints the same line.
  - The CLI `decisions`, `recent` and `card` reuse `mcpserver`, so they get the marks for free.
- **Rationale**: FR-009, FR-010 (`omitempty` keeps old answers byte-equal), SC-005 (one indexed
  query per answer).
- **Related list**: `CardDetail` lists links without the relation. Cards linked by `supersedes` or
  `conflicts` are left out of `Related`, so a card is not shown twice.

## R10. Reject command

- **Decision**: CLI `memortex reject-link <id> <id>` → `POST /links/reject` on the daemon →
  `store.RejectContradiction`. In one transaction it deletes the automatic `supersedes` and
  `conflicts` links between the two cards (both directions) and sets the pair verdict to `rejected`.
  The answer says how many links it removed; 0 links gives exit 1 with "no automatic link between
  #A and #B".
- **Rationale**: constitution IV (only the daemon writes); same channel as `note` (feature 022).
- **Manual links**: links with `origin='manual'` are never touched.

## R11. Panel and TUI

- **Decision**: both clients read the new `apiproto.FullCard` fields. The panel template
  `card.html` shows "Superseded by #N" and "Conflicts with #N" with links to `/cards/N`. The TUI
  `cardText()` shows the same lines, and the marked cards join the list that `openRelated` opens.
- **Rationale**: FR-012; both clients already open linked cards.

## R12. Brain sync

- **Decision**: no change. Sync import drops `origin='auto'` links of an imported card, so automatic
  contradiction links stay local. Each instance scans the cards in its own store, imported cards
  included.

## R13. Quality evaluation (SC-001)

- **Decision**: a fixture `internal/contradict/testdata/eval_pairs.json` with 20 pairs (10
  contradictions, 10 not). Unit tests use a fake provider. A test behind the build tag `llmeval`
  runs the real provider on the fixture and prints recall and false positives. It is a manual step
  in the quickstart, not part of `mise run check`.
