# Feature Specification: Card Quality and Card Feedback

**Feature Branch**: `028-card-quality-feedback`

**Created**: 2026-11-17

**Status**: Draft

**Input**: User description: "Measure card quality and collect card feedback (GitHub issue #32). Problem:
cards come from a cheap LLM, and bad cards can pile up: duplicates, noise, wrong facts (mem0 audit
mem0ai/mem0#4573 found 97.8% junk). We do not measure card quality now. Proposal: (1) quality metrics:
near-duplicate cards, empty or very short cards, cards that no search ever returns; (2) a quality report
in the panel and in `memortex status`; (3) an MCP tool (or a field on an existing tool) for card
feedback: `useful` or `wrong`; (4) use the feedback in the search rank and in the quality report.
Constraints: no LLM at search time (SC-1), the daemon is the only DB writer (MCP writes through the
local API, like record_outcome), feedback text goes through internal/redact, UI clients read only
through the local API."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - See how healthy the brain is (Priority: P1)

The brain has collected cards for weeks. I want to know how many of them are junk. I open the quality
report and see numbers: how many cards in total, how many are thin (almost no content), how many are
near-duplicates of another card, and how many cards no agent ever received in a result. I also see a
short list of the worst cards, with a link to each card.

**Why this priority**: Without measurement there is no way to know whether the brain helps or slowly
fills with noise. The report needs no new input from agents: thin cards and duplicates come from the
cards themselves. It is the base for every other story.

**Independent Test**: Seed a database with normal cards, thin cards and near-duplicate pairs. Ask for
the quality report. Check that the counts match the seed and that each listed card links to a real card.

**Acceptance Scenarios**:

1. **Given** a database with 100 cards, of which 7 are thin and 3 pairs are near-duplicates, **When** I
   open the quality report, **Then** it shows 100 cards in total, 7 thin cards and 3 duplicate groups.
2. **Given** the quality report, **When** I select a duplicate group, **Then** I see the cards of the
   group side by side (title, project, date, type) and can open each card.
3. **Given** an empty database, **When** I open the quality report, **Then** it shows zero counts and a
   short note that there are no cards yet, not an error.
4. **Given** the quality report, **When** I run `memortex status`, **Then** the status shows one
   short quality line with the share of thin cards, the number of duplicate groups and the number of
   cards marked wrong.

---

### User Story 2 - An agent marks a card as useful or wrong (Priority: P1)

An agent receives cards in a search result. One card helped it solve the task. Another card is wrong:
it states an old fact or a fact that never was true. The agent marks the first card `useful` and the
second card `wrong`, with a short reason. The brain saves the mark.

**Why this priority**: Only the reader of a card can tell whether the card is right. Agents read cards
every day, so they are the cheapest source of quality signal. This story also gives the user the same
action from the command line.

**Independent Test**: Start the daemon with a seeded card. Call the feedback tool with `wrong` and a
reason. Read the card back and check that it shows one `wrong` mark with the redacted reason.

**Acceptance Scenarios**:

1. **Given** a card that exists, **When** an agent sends `useful` for it, **Then** the brain saves one
   `useful` mark with the time and the source of the mark, and replies with a short confirmation.
2. **Given** a card that exists, **When** an agent sends `wrong` with a reason that holds an API key,
   **Then** the brain saves the reason with the key replaced by a redaction marker.
3. **Given** a card id that does not exist, **When** an agent sends feedback for it, **Then** the brain
   replies with a clear "card not found" error and saves nothing.
4. **Given** the daemon is not running, **When** an agent sends feedback, **Then** the tool returns an
   error that says the daemon is not running, and nothing is saved.
5. **Given** the same client sends the same mark for the same card twice within 10 minutes, **When**
   the second mark arrives, **Then** the brain keeps one mark, not two.
6. **Given** the user runs the command line with a card id and `wrong`, **When** the daemon runs,
   **Then** the result is the same as a mark from an agent, with the source shown as the user.

---

### User Story 3 - Search trusts good cards more and wrong cards less (Priority: P2)

A card got `wrong` marks. Next time an agent searches for the same topic, that card is lower in the
result, and when it is still shown, the agent sees that it was marked wrong. A card with `useful`
marks is a little higher.

**Why this priority**: Feedback has value only when it changes what agents receive. It comes after the
marks exist (Story 2).

**Independent Test**: Seed two cards that match the same query with the same base score. Mark one card
`wrong`. Run the search. Check that the wrong card is lower and carries a "marked wrong" flag.

**Acceptance Scenarios**:

1. **Given** two cards with the same base score for a query, **When** one card has more `wrong` marks
   than `useful` marks, **Then** search ranks it below the other card.
2. **Given** two cards with the same base score, **When** one card has more `useful` marks than `wrong`
   marks, **Then** search ranks it above the other card.
3. **Given** a card with more `wrong` than `useful` marks, **When** it appears in a search result or in
   a card read, **Then** the result shows a flag that the card was marked wrong and the counts of marks.
4. **Given** the search is run with feedback, **When** the database holds 10 000 cards and 5 000 marks,
   **Then** the top 8 results still come within the existing search time limit, with no LLM call.

---

### User Story 4 - Find cards that nobody uses (Priority: P2)

Some cards never reach any agent: no search ever returns them, and no agent ever opens them. They may
be noise. The brain counts how often each card is returned to an agent, so the quality report can list
cards that are old enough and were never returned.

**Why this priority**: "Never used" is a strong junk signal, but it needs some days of usage data
before it means anything, so it comes after the first two stories.

**Independent Test**: Seed cards older than the usage window. Run searches that return some of them.
Open the quality report and check that only the cards that were never returned are counted as unused.

**Acceptance Scenarios**:

1. **Given** an agent search that returns 8 cards, **When** the search ends, **Then** the brain adds one
   return to the usage count of each of the 8 cards and saves the time of the last return.
2. **Given** an agent opens a card by id, **When** the read ends, **Then** the brain adds one open to the
   usage count of that card.
3. **Given** a card older than the usage window (default 30 days) with no returns and no opens, **When**
   the quality report is built, **Then** the card is counted as unused.
4. **Given** a card younger than the usage window, **When** the report is built, **Then** the card is
   never counted as unused.
5. **Given** the daemon is not running during an agent search, **When** the search ends, **Then** the
   search result is still returned to the agent; the usage of that search is lost and the agent sees no
   error.
6. **Given** usage counting, **When** the brain saves usage, **Then** it saves only card ids, counts and
   times; it never saves the query text.

---

### User Story 5 - Review and act on the report in the panel and the TUI (Priority: P3)

I open the panel and go to the quality page. I see the counts, the worst cards and the duplicate
groups. On a card page I can mark the card `useful` or `wrong` myself. The TUI status screen shows the
same short quality line as `memortex status`.

**Why this priority**: The command line and agents already cover the core. The panel makes the review
comfortable, but the feature has value without it.

**Independent Test**: Start the panel against a daemon with seeded quality data. Open the quality page
and check the counts. Mark a card wrong from the card page and check that the count on the quality page
grows by one.

**Acceptance Scenarios**:

1. **Given** the panel is open, **When** I open the quality page, **Then** I see the same counts as the
   quality report of the daemon.
2. **Given** a card page in the panel, **When** I press "wrong" and enter a reason, **Then** the mark is
   saved with the source shown as the user, and the page shows the new counts.
3. **Given** the TUI status screen, **When** quality data exists, **Then** it shows the quality line.
4. **Given** a new card or a new mark, **When** the panel quality page is open, **Then** the page
   updates without a manual reload.

### Edge Cases

- A card is deleted (tombstone from the card exchange) after it got marks: its marks and usage are
  removed with it and do not count in the report.
- A card is imported from another instance: marks and usage are local to this instance. They are not
  exported to other instances.
- A card has many marks from many sessions: the report and the rank use the counts, not the list.
  The brain keeps at most the latest 20 marks with reasons per card; older marks keep only their count.
- A reason is empty: allowed for `useful` and for `wrong`. A reason longer than the limit (default 500
  characters) is rejected with a clear error.
- A verdict other than `useful` or `wrong`: rejected with a clear error that lists the allowed values.
- Two cards are near-duplicates, but one of them supersedes the other (a link from contradiction
  detection): they still count as a duplicate group, and the group shows the link.
- A pinned profile card (the `person` type from the profile file) is short by design: pinned cards are
  never counted as thin.
- Cards created by the user (manual notes and agent outcomes) are counted in the report, with their
  origin shown, so the user can tell LLM cards from own cards.
- The local API is down when the panel opens the quality page: the page shows the usual "daemon not
  available" state, not an error page.
- The duplicate check meets a very large project (thousands of cards): the report is built in the
  background and may be up to one hour old; the report shows the time it was built.

## Requirements *(mandatory)*

### Functional Requirements

#### Quality metrics

- **FR-001**: The brain MUST classify a card as **thin** when its summary is shorter than a threshold
  (default 40 characters) and it has no atoms, or when its title and summary say the same thing. Pinned
  cards are never thin. The threshold is a user setting.
- **FR-002**: The brain MUST find **near-duplicate** cards: cards of the same project and namespace whose
  title and summary words overlap above a threshold (default 0.8 on a 0..1 scale). The check uses only
  the card text, with no LLM and no embeddings. Near-duplicates form groups; one card belongs to at most
  one group. The threshold is a user setting.
- **FR-003**: The brain MUST count, for each card, how many times an agent received it in a search
  result and how many times an agent opened it by id, and MUST save the time of the last return or open.
- **FR-004**: The brain MUST classify a card as **unused** when it is older than the usage window
  (default 30 days, a user setting) and has zero returns and zero opens.
- **FR-005**: Usage data MUST hold only card ids, counts and times. It MUST NOT hold the query text or
  any other text of the agent.

#### Quality report

- **FR-006**: The brain MUST build a quality report with: the total number of cards; the number and the
  share of thin cards; the number of duplicate groups and of cards in them; the number of unused cards;
  the number of cards with `useful` marks and with `wrong` marks; the time the report was built.
- **FR-007**: The report MUST break down every count by origin of the card: generated by the LLM, written
  by the user or an agent (notes and outcomes), imported from another instance.
- **FR-008**: The report MUST list the worst cards (default 20): cards marked wrong first, then thin
  cards, then unused cards; each entry has the card id, title, project, type, date and the reasons it is
  listed.
- **FR-009**: The report MUST list the duplicate groups with the cards of each group.
- **FR-010**: The report MUST support filters by project and by namespace.
- **FR-011**: The daemon MUST build the report in the background, at most once per hour and on request,
  without any LLM call, and without breaking the idle limits of the daemon (intent SC-7).
- **FR-012**: `memortex status` MUST show one quality line: thin share, duplicate groups, unused
  cards, wrong-marked cards, and the age of the report.
- **FR-013**: The local API MUST serve the report to its clients, with the same access rules as the other
  read endpoints.

#### Card feedback

- **FR-014**: Agents MUST be able to mark a card `useful` or `wrong`, with an optional short reason,
  through a new MCP tool.
- **FR-015**: The user MUST be able to mark a card the same way from the command line and from the card
  page of the panel.
- **FR-016**: Each mark MUST save: card id, verdict, reason (after redaction), source (`agent` or
  `user`), the name of the client when known, and the time.
- **FR-017**: The reason MUST go through secret redaction before it is saved, written to a log, or shown.
- **FR-018**: The MCP process and the UI clients MUST NOT write the database. Marks MUST go through the
  local API of the daemon; the daemon is the only writer.
- **FR-019**: A mark for a card that does not exist, a verdict outside `useful` and `wrong`, or a reason
  over the limit MUST be rejected with a clear error and MUST save nothing.
- **FR-020**: The same verdict for the same card from the same source and client within 10 minutes MUST
  count once.
- **FR-021**: When the daemon is not running, the feedback tool and the command MUST return an error
  that says so and MUST save nothing.

#### Use of feedback in search

- **FR-022**: Search MUST lower the score of a card with more `wrong` than `useful` marks and MUST raise
  the score of a card with more `useful` than `wrong` marks. The factors are user settings (defaults:
  ×0.3 for net wrong, ×1.2 for net useful). Search MUST still make no LLM call.
- **FR-023**: Search results, card reads and the decision list for agents MUST show a "marked wrong" flag
  and the counts of marks for a card with more `wrong` than `useful` marks.
- **FR-024**: Search with feedback MUST stay inside the existing search time limit (top 8 in at most
  100 ms on 10 000 cards).

#### Usage counting path

- **FR-025**: The MCP server MUST report the ids of returned and opened cards to the daemon in the
  background after each agent read, with a short timeout. A failure MUST NOT change or delay the answer
  to the agent.
- **FR-026**: Reads by the panel, the TUI and the user command line MUST NOT count as agent usage.

#### Clients

- **FR-027**: The panel MUST have a quality page with the report (FR-006…FR-010) and MUST update it live
  when a card or a mark is added.
- **FR-028**: The TUI status screen MUST show the quality line of FR-012.
- **FR-029**: Marks and usage of a card MUST be removed when the card is removed, and MUST be kept
  when the brain re-processes the card text into a new card with the same identity.
- **FR-030**: Marks and usage MUST NOT be exported to other instances or to the Obsidian export.

### Key Entities

- **Card mark**: one verdict on one card. Attributes: card, verdict (`useful`/`wrong`), redacted reason,
  source (`agent`/`user`), client name, time.
- **Card usage**: per card counters. Attributes: card, number of returns in search results, number of
  opens by id, time of the last return or open.
- **Quality report**: a snapshot built by the daemon. Attributes: build time, filters, counts by
  category and by origin, the list of worst cards, the list of duplicate groups.
- **Duplicate group**: a set of two or more near-duplicate cards of one project and namespace, with the
  overlap score.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On a seeded test set with known thin cards and known duplicate pairs, the report finds at
  least 90% of them, and at most 5% of the normal cards are flagged.
- **SC-002**: The user can see the quality state of the whole brain in one command or one page, in under
  10 seconds from the request.
- **SC-003**: After an agent marks a card `wrong`, the next search for the same topic shows that card
  lower and flagged, with no restart.
- **SC-004**: 100% of mark reasons in the test set with secrets are saved without the secrets.
- **SC-005**: Search time stays inside the existing limit (top 8 in at most 100 ms on 10 000 cards) with
  5 000 marks and full usage data.
- **SC-006**: Building the report on 10 000 cards adds no LLM cost and keeps the idle daemon inside its
  memory and CPU limits between builds.

## Assumptions

- Agents use the new MCP tool when the tool description asks them to mark cards they used. The feature
  does not force agents to give feedback.
- Near-duplicates are found by word overlap only. Cards that say the same thing in different words are
  not found; that is acceptable without embeddings (intent OOS-2).
- The feature does not delete or hide cards. Removing bad cards is a separate item (backlog #39, full
  forget). The report only shows them.
- The trust level of a card (backlog #37) is a separate feature. This feature adds marks, not trust.
- One user and one machine view: marks are not shared between instances.
- Default thresholds (40 characters, 0.8 overlap, 30 days, ×0.3, ×1.2) are starting values; the user can
  change them in the settings without a restart.
- The panel page for card counts by type (backlog #43) is a separate feature.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3, G-4, G-5; SC-1, SC-3, SC-4, SC-5, SC-7; OOS-2 (no embeddings for duplicates)
- **PRD**: US-1, US-6, US-7; FR-03, FR-05, FR-06, FR-10, FR-20, FR-50, FR-53, FR-60, FR-61, FR-62, FR-73,
  FR-75, FR-76, FR-80, FR-84; NFR-01, NFR-03, NFR-05
- **Deferred**: removal of bad cards → backlog #39; card trust level → backlog #37; lessons from
  repeated errors → backlog #35; card type chart → backlog #43; quality judgment by an LLM → not
  planned (cost, constitution III)
