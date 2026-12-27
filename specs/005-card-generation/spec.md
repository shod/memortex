# Feature Specification: Card Generation

**Feature Branch**: `005-card-generation`

**Created**: 2026-11-06

**Status**: Draft

**Input**: User description: "Card generation: segment batches, prompt and JSON schema from
docs/design/card-prompt.md and card.schema.json, providers claude-cli and anthropic-api, validation and
retry, backoff, daily budget, cost accounting, entities and links without an LLM. Covers FR-40…FR-46."

## Clarifications

### Session 2026-11-06

- Q: Does the reported cost of `claude-cli` count against `budget.daily_usd`? → A: Yes. The
  reported cost counts for both providers, and the dollar limit applies to both.
- Q: Which provider is the default on a new install? → A: `claude-cli`. This feature measures
  `anthropic-api` on real sessions; the default changes later only if the measurement is better.
- Q: What does the carder do when the provider reports a usage or rate limit? → A: It pauses the
  whole carder until the time the provider gives (1 hour if none), counts no attempt, and shows
  "provider limit" in the daemon status.
- Q: Where does the daemon read the `anthropic-api` key from? → A: Only from the environment
  variable `ANTHROPIC_API_KEY`; the key never goes into a file.
- Q: How does the first backfill share the daily budget with new work? → A: New work always goes
  first; old sessions use only the budget that is left. No part of the budget is kept for backfill.
- Q: The backoff lists four waits (15 min, 1 h, 6 h, 24 h) but stops after 4 attempts; which rule
  wins? (found by `/speckit-analyze`) → A: 4 attempts with 3 waits: 15 min, 1 h, 6 h. The 24 h step
  is removed; PRD FR-42 and the design docs are updated.

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). Feature 004 already turns Claude
Code sessions into clean, redacted segments that wait in the queue. This feature takes these
segments, sends them in small groups to a cheap LLM, and stores the answer as search cards. After
that, search (feature 001) and MCP (feature 006) can find the user's work.

Terms used in this spec:

- **Segment**: a clean, redacted piece of a session record that waits in the queue (from feature 004).
- **Batch**: a group of pending segments of one session record that goes to the LLM in one call.
- **Card**: one search entry with a title, a summary, keywords, questions, exact facts ("atoms"),
  entities, a type and an importance.
- **Carder**: the part of the daemon that builds the LLM input, calls the provider, checks the answer
  and stores the cards.
- **Provider**: the way the carder calls an LLM: `claude-cli` (the local Claude Code command on the
  user's subscription) or `anthropic-api` (a cheap model over the vendor API with a key).
- **Card answer format**: the JSON answer format in `docs/design/card.schema.json` (version 1).
- **Budget day**: one calendar day in the local time of the machine, from midnight to midnight.
- **Entity**: a normalized name of a technology, person, topic, organization or file.
- **Link**: a "related" connection between two cards, built from shared entities without an LLM.

### User Story 1 - Queued segments become search cards without user action (Priority: P1)

As the user, I do nothing by hand: closed segments of my sessions become search cards. A new or
different AI agent then finds my decisions and fixed errors with normal words in Russian or English.

**Why this priority**: This is the core value (PRD US-1, US-3). Without cards, the database has
segments but search and MCP return nothing.

**Independent Test**: Put the redacted segment of the design example (`card-prompt.md` §5) in the
queue. Use a fake provider that returns `card.example.json`. Run one carder pass. Check that one
card of type `error_fix` exists with all fields mapped by `card-prompt.md` §4, and that a search
for "webhook timeout" finds it.

**Acceptance Scenarios**:

1. **Given** pending segments of one session record, **When** the carder runs, **Then** it packs
   them in order into batches: the total text of a batch is at most `llm.max_card_chars`
   characters, a `run` segment is always alone in its batch, and every segment of the batch gets
   the same batch id.
2. **Given** a batch, **When** the carder builds the LLM input, **Then** the input has the header
   and body of `card-prompt.md` §1 (source, kind, date, project, known projects, title, mode,
   number of segments, previous card) and the system prompt of `card-prompt.md` §2, with no
   change of meaning.
3. **Given** a valid answer with cards, **When** the carder stores it, **Then** each card gets the
   fields of the answer, the session record, the first segment of the batch, the batch id, the next
   sequence numbers of the record, the namespace of the source, and the end time of the last
   segment of the batch; all segments of the batch get the status `carded`; and the cards appear
   in the search index in the same transaction.
4. **Given** a valid answer with `skip=true`, **When** the carder stores it, **Then** no card is
   created and all segments of the batch get the status `skipped` with the reason from the answer.
5. **Given** a card with a `project_hint` and a session record without a project, **When** the
   card is stored, **Then** the card links to the project with that slug or alias; **Given** an
   unknown hint, **Then** the card has no project and no error occurs.
6. **Given** a batch in `run` mode (from fixture `run_night.jsonl` of feature 004), **When** the
   carder processes it with a fake provider, **Then** the result is exactly 1 card of type `run`
   and at most 3 other cards; extra cards are a validation error.
7. **Given** a session record that already has cards, **When** the next batch of the same record
   goes to the LLM, **Then** the input carries the title and summary of the last card of this
   record as the previous card.

---

### User Story 2 - Bad answers and provider errors do not lose work or loop forever (Priority: P1)

As the user, I trust that a wrong LLM answer never reaches the database, and that a broken
provider does not block the queue or burn money in a loop. Failed batches come back later on
their own, and after some attempts they stop and are visible as failed.

**Why this priority**: The cards are the product. One invalid card can break search or MCP, and an
endless retry loop breaks the cost limit (intent SC-3, PRD FR-42).

**Independent Test**: Use a fake provider that returns invalid JSON twice. Check that the carder
retries once with the validation error text, then marks all segments of the batch `failed` with
the error and the next attempt time 15 minutes later. Move the clock and repeat until the fourth
attempt; check that the segments stay `failed` with no next attempt.

**Acceptance Scenarios**:

1. **Given** an answer that does not match the card answer format, **When** the carder checks it,
   **Then** it sends one repeat request that contains the validation error text, and stores
   nothing from the invalid answer.
2. **Given** the repeat answer is also invalid, or the provider returns an error or a timeout,
   **When** the attempt ends, **Then** all segments of the batch get the status `failed`, the last
   error text, attempts plus 1, and a next attempt time of 15 minutes, 1 hour or 6 hours after the
   1st, 2nd or 3rd failed attempt; after the 4th failed attempt there is no next attempt time.
3. **Given** a failed batch whose next attempt time has come and that has fewer than 4 attempts,
   **When** the carder runs, **Then** it takes the batch again; **Given** 4 failed attempts,
   **Then** the carder never takes it again on its own.
4. **Given** the daemon stops while a batch is in progress, **When** the daemon starts again,
   **Then** the segments of that batch are pending again and no partial cards exist.
5. **Given** a batch that the carder processes again (a retry or a rebuild), **When** the new
   answer is stored, **Then** the old cards of this batch are removed and the new cards are
   written in one transaction, so search never shows both.
6. **Given** a provider error text or an answer text, **When** the carder writes it to the log or
   to the error field, **Then** the text first goes through secret redaction.

---

### User Story 3 - Spending has a hard daily limit and is visible (Priority: P1)

As the user, I set a daily limit of cards and of money, and I never get a surprise bill. When the
limit is reached, the carder pauses until the next budget day and tells the rest of the system.
I can see what each card cost.

**Why this priority**: Intent SC-3 ($1 per day, $10 per month) and PRD US-8. The first run over
months of old sessions (backfill) can create thousands of batches.

**Independent Test**: Set `budget.daily_cards` to 3. Queue 10 batches. Use a fake provider that
returns 1 card per batch. Run the carder. Check that it creates 3 cards, emits one
`budget.exhausted` event, stops calling the provider, and resumes after the clock passes local
midnight.

**Acceptance Scenarios**:

1. **Given** each provider call, **When** it ends, **Then** the carder records the model, the
   prompt version, the input and output tokens and the cost in US dollars, and stores them on each
   card of that call; for a skip answer it still counts the cost for the budget day.
2. **Given** the number of cards or the money spent in the current budget day reaches
   `budget.daily_cards` or `budget.daily_usd`, **When** the carder wants to start the next batch,
   **Then** it does not call the provider, it emits the event `budget.exhausted` once, and it
   waits until the next local midnight.
3. **Given** the user changes a budget, model or provider setting, **When** the carder starts the
   next batch, **Then** it uses the new value without a daemon restart.
4. **Given** pending batches from new and old sessions, **When** the carder picks the next batch,
   **Then** it takes the batch with the newest segment end time first, so fresh work reaches
   search first.
5. **Given** a call that would start below the limit, **When** it ends above the limit, **Then**
   its cards are stored and the carder pauses after it (the limit can be passed by at most one
   call).

---

### User Story 4 - Cards connect through shared entities (Priority: P2)

As the user, I see which cards are about the same technologies, people and topics, so the panel
can later show a graph and related cards. This needs no extra LLM calls.

**Why this priority**: PRD FR-45. It improves navigation, but search works without it.

**Independent Test**: Store two cards of the same project, two days apart, that both name the
entities `postgresql` and `migrations`. Check that each entity exists once, that both cards point
to them, and that a `related` link with weight 2 exists between the cards.

**Acceptance Scenarios**:

1. **Given** a stored card with entities, **When** the carder saves them, **Then** it creates or
   reuses one entity per kind and normalized name (lower case, trimmed), and links the card to it.
2. **Given** a new card, **When** another card has 2 or more shared entities, or is in the same
   project within ±7 days with at least 1 shared entity, **Then** the carder creates a `related`
   link with the weight equal to the number of shared entities.
3. **Given** link building, **When** it runs, **Then** it makes no LLM call.

---

### User Story 5 - Unchanged text never costs money twice (Priority: P2)

As the user, a daemon restart, a full resync or a rebuild of a session never sends the same text
to the LLM again (PRD FR-46, constitution III).

**Why this priority**: Repeated paid calls break the cost limit and give duplicate cards.

**Independent Test**: Card a batch with a fake provider. Rebuild the session record so that it
gives the same segment text. Run the carder. Check that the provider got no call and the cards are
still in place.

**Acceptance Scenarios**:

1. **Given** a segment whose content hash matches a segment that already has cards or a skip
   result for the same prompt version, **When** the carder meets it, **Then** it reuses that
   result and makes no LLM call.
2. **Given** a changed segment text, **When** the carder meets it, **Then** it treats the segment
   as new work.

---

### User Story 6 - The user chooses the provider (Priority: P2)

As the user, I choose in the settings between my Claude subscription (`claude-cli`) and a cheap
model over the API (`anthropic-api`). A third provider can come later without a change in the
queue, budget or storage logic.

**Why this priority**: PRD FR-41 and the open PRD question about the default provider. The user
needs to measure both on real sessions.

**Independent Test**: Run the same batch through each provider with a recorded answer. Check that
both give the same stored card and both report model, tokens and cost.

**Acceptance Scenarios**:

1. **Given** `llm.provider = claude-cli`, **When** the carder calls the provider, **Then** it runs
   the local Claude Code command in the dedicated LLM working folder, so feature 004 never
   indexes these calls (PRD FR-32).
2. **Given** `llm.provider = anthropic-api` and a configured API key, **When** the carder calls the
   provider, **Then** it asks for an answer in the card answer format with the model from
   `llm.model`.
3. **Given** a missing API key, a missing Claude Code command or an unknown provider name, **When**
   the carder starts, **Then** it does not process batches, logs one clear error, and shows the
   reason in the daemon status; the rest of the daemon keeps working.

---

### Edge Cases

- A single dialog segment longer than `llm.max_card_chars`: the carder cuts it at `USER:` /
  `ASSISTANT:` line borders into parts. The parts stay one batch: one call per part, in order, and
  the cards of all parts are written together.
- An answer with `skip=false` and an empty card list: the carder treats it as a skip with the
  reason `empty_answer`.
- An answer with `skip=true` and some cards: invalid; it goes through the repeat rule.
- An answer with more than 5 cards, or a `run` batch with not exactly 1 `run` card: invalid.
- A card of type `run` from a `dialog` batch: invalid.
- An answer that contains a placeholder like `[REDACTED:api_key]`: stored as is; the carder never
  tries to restore it.
- An answer text that contains a value that looks like a secret: the stored card text goes through
  redaction again before the write.
- The provider is slow: one call has a time limit; on timeout the attempt fails with backoff.
- The provider reports a usage or rate limit (for example, the subscription limit): the carder
  pauses until the given retry time, and no batch loses an attempt (FR-013a).
- The clock goes over midnight during a call: the cost counts for the day when the call ended.
- A session record gets new segments while its earlier batch is in progress: the new segments wait
  for the next pass; the order of card numbers stays stable.
- The source file of a session is gone: cards stay; the carder still works on queued segments.
- Two equal entity names with different case or spaces: one entity.
- A daemon with an empty queue: the carder makes no call and uses no CPU between checks.
- A first backfill of many old sessions on a busy day: new segments always go first; old sessions
  can wait for several budget days and lose nothing.

## Requirements *(mandatory)*

### Functional Requirements

#### Batches and order

- **FR-001**: The carder MUST take only segments with the status `pending`, or `failed` with a next
  attempt time in the past (FR-012).
- **FR-002**: The carder MUST pack segments of one session record in sequence order into batches
  with a total text size of at most `llm.max_card_chars`; a `run` segment MUST be alone in its
  batch; an oversize `dialog` segment MUST be one batch that is cut at speaker line borders into parts;
  each part gets its own call, and the cards of all parts are written in one transaction.
- **FR-003**: The carder MUST process batches newest first (by the end time of the last segment),
  also during the first backfill. Old sessions MUST use only the budget that new work leaves; no
  part of the daily budget is kept for backfill.
- **FR-004**: The carder MUST mark the segments of a batch as `processing` while the call runs, and
  the daemon MUST return them to `pending` on start-up and on a clean stop (PRD FR-14).
- **FR-005**: The carder MUST process at most one batch at a time.

#### LLM input and answer

- **FR-006**: The carder MUST build the input and the system prompt by `card-prompt.md` §1–§2 and
  MUST give the prompt a version number that it stores on each card.
- **FR-007**: The carder MUST accept only an answer that is valid by `card.schema.json` and by the
  extra rules in the Edge Cases (skip and cards agree; `run` card rules).
- **FR-008**: On an invalid answer, the carder MUST send one repeat request with the validation
  error text; on a second invalid answer the attempt fails.
- **FR-009**: Only redacted text MUST go to the provider; the carder MUST redact the stored card
  text, error texts and log lines once more before the write.

#### Storage mapping

- **FR-010**: The carder MUST map the answer to the database by `card-prompt.md` §4: card fields,
  keywords joined with ", ", questions joined by line, atoms as JSON and as plain text, project by
  hint, card time, namespace, sequence numbers, batch id, segment statuses.
- **FR-011**: All writes of one batch result (cards, entities, links, segment statuses, cost) MUST
  be in one transaction; a rebuild of a batch MUST replace its old cards in that transaction.

#### Retry and backoff

- **FR-012**: A failed attempt MUST set the segment status `failed`, the last error, attempts
  plus 1, and the next attempt time by the steps 15 min, 1 h, 6 h after the 1st, 2nd and 3rd failed
  attempt; after the 4th failed attempt there MUST be no next attempt.
- **FR-013**: A provider timeout, a provider error, an unreadable answer and a second invalid
  answer MUST all count as a failed attempt. A usage or rate limit report from the provider is not
  a failed attempt (see FR-013a).
- **FR-013a**: When the provider reports a usage or rate limit, the carder MUST return the segments
  of the batch to `pending` without an attempt count, pause all batches until the retry time that
  the provider gives (1 hour if it gives none), and show the state "provider limit" with the resume
  time in the daemon status.

#### Providers

- **FR-014**: The carder MUST support the providers `claude-cli` and `anthropic-api` behind one
  provider contract (input, system prompt, answer text, model, tokens, cost); the active provider
  and the model MUST come from the settings.
- **FR-015**: The `claude-cli` provider MUST run in the dedicated LLM working folder and MUST pass
  the system prompt and the input without the user's interactive tools or session history.
- **FR-016**: The `anthropic-api` provider MUST read the API key only from the environment variable
  `ANTHROPIC_API_KEY`. The key MUST never go into the configuration file, the database, a log or
  an error text.
- **FR-017**: A provider that is not ready (missing key, missing command, unknown name) MUST stop
  only the carder, with one clear error in the log and in the daemon status.

#### Budget and cost

- **FR-018**: The carder MUST store the model, prompt version, input tokens, output tokens and cost
  for every card; the cost of a call with several cards MUST be split so that the sum is the call
  cost; the cost of skip and failed calls MUST also count for the budget day.
- **FR-019**: Before each call, the carder MUST compare the cards created and money spent in the
  current budget day with `budget.daily_cards` and `budget.daily_usd`; at the limit it MUST pause
  until the next local midnight and emit `budget.exhausted` once per budget day. The dollar limit
  MUST apply to both providers; for `claude-cli` the carder uses the cost that the command reports.
- **FR-020**: Changes of `llm.*` and `budget.*` settings MUST take effect at the next batch without
  a restart.

#### Entities and links

- **FR-021**: The carder MUST upsert each entity by kind and normalized name and link it to the
  card.
- **FR-022**: The carder MUST create `related` links by `card-prompt.md` §4 (2+ shared entities, or
  same project within ±7 days and 1+ shared entity), with the weight equal to the shared entity
  count, without an LLM call.

#### Reuse

- **FR-023**: The carder MUST NOT call the LLM for a batch whose segment content hashes and prompt
  version match an earlier carded or skipped result; it MUST reuse that result.

#### Observability

- **FR-024**: The carder MUST emit the events `card.created` (per card) and `budget.exhausted`
  inside the daemon, for the local API (feature 007) to forward.
- **FR-025**: The daemon status MUST show the queue size by status, the cards and cost of the
  current budget day, the active provider and model, and the carder state (working, idle, paused
  by budget, paused by provider limit, provider not ready).

### Key Entities

- **Batch**: a group of segments of one session record sent in one call; has an id, a mode
  (`dialog` or `run`), the number of segments and the previous card text.
- **Card**: the search entry; links to the session record, the first segment, the batch, a project
  and entities; holds the type, title, summary, keywords, questions, atoms, importance, time,
  namespace, model, prompt version, tokens and cost.
- **Entity**: a unique pair of kind and normalized name; many cards point to one entity.
- **Link**: a `related` connection between two cards with a weight.
- **Provider call**: one request to the LLM with its model, tokens, cost, time and result (cards,
  skip or error).
- **Budget day**: the counters of cards and money for one local calendar day.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With the provider available and the budget not reached, a closed segment becomes a
  searchable card within 15 minutes of entering the queue, so a session is searchable within
  45 minutes of its last message (PRD NFR-02).
- **SC-002**: At the default limits, the carder never spends more than one call over
  `budget.daily_usd` or `budget.daily_cards` in a budget day, in 100% of test runs.
- **SC-003**: On the realistic test set (the fixtures of feature 004), the average cost per card is
  low enough that 300 cards cost at most $1.00 with the default `anthropic-api` model (intent SC-3).
- **SC-004**: 0 invalid cards reach the database: every stored card passes the card answer format
  check, in 100% of test runs with invalid fake answers.
- **SC-005**: A restart or a full resync with no file change causes 0 provider calls.
- **SC-006**: A run batch gives exactly 1 `run` card and at most 3 event cards (design §12 item 6).
- **SC-007**: On the secret test set of feature 003, 0 secrets appear in the provider input, in the
  cards and in the logs (intent SC-5, design §12 item 8).
- **SC-008**: In a test with the provider down for 2 days, every failed batch stops after
  4 attempts and the daemon keeps running.
- **SC-009**: With the cards of this feature, an agent answers at least 4 of 5 control questions
  about the user's work correctly from the first search (intent SC-4); checked by hand on real
  sessions.

## Assumptions

- Feature 004 already writes closed, redacted segments with content hashes; this feature does not
  change segmentation or the `run` digest.
- The default provider is `claude-cli` (see Clarifications; it is also the current default in the
  settings table). This feature includes a measurement of both providers on real sessions (PRD §7
  open question): cost per card, time per card and answer validity rate. The result can change the
  default later without a spec change.
- The `claude-cli` provider reports a cost in its answer. The budget uses this reported cost on the
  subscription too (see Clarifications), so the dollar limit also bounds subscription use. If no
  cost is reported,
  the carder estimates it from tokens and a price table in the configuration.
- The budget day uses the local time zone of the machine.
- The API key for `anthropic-api` lives only in the environment variable `ANTHROPIC_API_KEY` (see
  Clarifications), outside all files and the database (constitution I and II).
- One call has a time limit of 5 minutes; this value is a configuration default, not a user
  decision.
- The local API, SSE and tray display of events and costs are in features 007 and 008; this
  feature only produces the events and the status data.
- Cards from `profile.md` (pinned `person` cards) are part of feature 006, not this feature.
- Rebuilding all cards after a prompt version change is possible by the data model but has no user
  command in this feature.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3, G-4, G-5; SC-2, SC-3, SC-4, SC-5, SC-6
- **PRD**: US-1, US-3, US-4, US-5, US-8; FR-40, FR-41, FR-42, FR-43, FR-44, FR-45, FR-46; FR-14,
  FR-32 (used, owned by 002 and 004); NFR-02, NFR-06, NFR-08; design `docs/design/card-prompt.md`
  §1–§4, `docs/design/card.schema.json`, `docs/design/spec-collector-claude-code.md` §7.4, §8,
  §12 items 6 and 8
- **Deferred**: SSE delivery of `card.created` and `budget.exhausted`, `/queue` and `/costs`
  endpoints → feature 007 (FR-60, FR-61); tray status "budget exhausted" and backfill progress →
  feature 008 (FR-70); queue and cost pages → feature 009 (FR-73); graph view of links → FR-74
  (after M2); profile cards → feature 006 (FR-52)
