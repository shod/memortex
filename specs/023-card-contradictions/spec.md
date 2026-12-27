# Feature Specification: Card Contradiction Detection

**Feature Branch**: `023-card-contradictions`

**Created**: 2026-11-15

**Status**: Draft

**Input**: User description: "Detect contradictions between cards (GitHub issue #21). Problem: an old
decision card and a newer card can say opposite things; an agent can find the old card and act on a
stale decision. Idea: a background job in the daemon finds candidate pairs of cards about the same
project and topic (same project, similar FTS5 terms; no embeddings, intent OOS-2), asks the cheap LLM
only for those pairs whether they contradict, and records the result. Reuse the existing card link
relation "supersedes" where the newer card replaces the older one. Agents must see the conflict:
get_decisions/search/get_card should show that a card is superseded or in conflict. Show conflicts in
the panel and the TUI if they exist. Keep LLM cost inside intent SC-3; text sent to the LLM goes
through internal/redact. Reference: GBrain "dream cycle" does dedup and contradiction detection."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - The brain finds a stale decision (Priority: P1)

I decided something in a project ("we keep the cache in memory"). Later a session or a manual note
says the opposite ("we moved the cache to Redis"). The daemon notices this on its own. It checks the
new card against the older decisions of the same project and records that the new card supersedes
the old decision, or that the two cards conflict.

**Why this priority**: Without detection there is nothing to show. This is the core of the feature
and it needs no change in any client.

**Independent Test**: Seed a project with an old decision card. Add a newer card that says the
opposite. Let the detection run with a fake checker. Check that a "supersedes" or "conflicts" link
between the two cards exists, and that unrelated cards get no link.

**Acceptance Scenarios**:

1. **Given** an old decision card and a newer card in the same project that replaces it, **When**
   the detection runs, **Then** the brain records that the newer card supersedes the old one.
2. **Given** an old decision card and a newer card in the same project that disagree but do not
   clearly replace each other, **When** the detection runs, **Then** the brain records a conflict
   between the two cards.
3. **Given** two cards in the same project that agree or talk about different things, **When** the
   detection runs, **Then** the brain records no link, and it does not check that pair again.
4. **Given** two cards in different projects, **When** the detection runs, **Then** the pair is
   never checked.
5. **Given** the daily LLM budget is used up, **When** new cards arrive, **Then** the detection
   waits and continues after the budget resets; no card is lost from the check.

---

### User Story 2 - An agent sees that a decision is stale (Priority: P1)

An agent asks for the decisions of a project, searches, or opens a card. Next to a superseded card
it sees "superseded by #N". Next to a card in conflict it sees "conflicts with #N". The agent does
not follow a stale decision without a warning.

**Why this priority**: This is the user value: the agent stops acting on stale decisions. It is P1
together with Story 1, but it can be tested on its own with links created by hand.

**Independent Test**: Create a "supersedes" link and a "conflicts" link between seeded cards. Call
the decision list, the search and the full card read (MCP tools and the matching CLI commands).
Check the marks in the text and in the structured answer.

**Acceptance Scenarios**:

1. **Given** card A is superseded by card B, **When** an agent lists the decisions of the project,
   **Then** card A shows "superseded by #B".
2. **Given** card A is superseded by card B, **When** an agent searches and card A is in the
   results, **Then** card A shows the same mark.
3. **Given** card A and card B conflict, **When** an agent opens card A, **Then** the card shows
   "conflicts with #B", and card B shows "conflicts with #A".
4. **Given** a card has no such links, **When** an agent reads it, **Then** the answer is the same
   as before this feature.

---

### User Story 3 - I correct a wrong detection (Priority: P2)

The cheap LLM can be wrong. I see a wrong "superseded" mark on a decision that is still valid. I
remove the link with one command. The brain does not create the same link for that pair again.

**Why this priority**: A wrong mark hides a valid decision. The user must be able to fix it, but
the feature works without this for most cases.

**Independent Test**: Create an automatic link, reject it with the command, run the detection again
on the same pair. Check that the link is gone and stays gone.

**Acceptance Scenarios**:

1. **Given** an automatic "supersedes" link between A and B, **When** I reject it, **Then** the
   link is removed and no mark shows on A or B.
2. **Given** a rejected pair, **When** the detection runs again, **Then** the pair is not checked
   and no link comes back.
3. **Given** a link that I did not reject, **When** I run the reject command with a wrong pair,
   **Then** the command says that no such link exists and changes nothing.

---

### User Story 4 - I see conflicts in the panel and the TUI (Priority: P3)

When I open a card in the panel or the TUI, I see the same marks as the agent. I can open the
other card from the mark.

**Why this priority**: Useful for review, but agents are the main readers of the brain.

**Independent Test**: Seed linked cards, open card A in the panel and in the TUI, check the mark
and the link to card B.

**Acceptance Scenarios**:

1. **Given** card A is superseded by card B, **When** I open card A in the panel, **Then** I see
   "superseded by #B" and a link that opens card B.
2. **Given** the same cards, **When** I open card A in the TUI, **Then** I see the same mark.

---

### Edge Cases

- A card is superseded by two newer cards: it shows both card ids.
- A chain: A is superseded by B, and B is superseded by C. Each card shows only its direct links.
- The newer card is deleted or replaced by a new version of the same session: links of the deleted
  card go away with it.
- The LLM answer is not valid: the pair counts as not checked and goes back to the queue with the
  same retry rules as card generation.
- The LLM is not configured or the provider fails: the detection pauses, the rest of the daemon
  works as before.
- Both cards have the same date: the card with the higher id counts as newer.
- A card text has secrets: the text is masked before it goes to the LLM (it is already masked in
  the store, and the check masks it again).
- A very large project with many decisions: only the best candidates go to the LLM, up to a fixed
  number per new card.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The daemon MUST check each new card against older decision cards of the same project.
  A pair is a candidate only when the two cards share enough search terms; the check MUST NOT use
  embeddings or vector search.
- **FR-002**: The daemon MUST send at most a fixed number of candidate pairs per new card to the
  LLM (default 3, a setting).
- **FR-003**: The LLM check MUST give one of three results for a pair: the newer card supersedes the
  older one, the two cards conflict, or no contradiction.
- **FR-004**: The brain MUST record "supersedes" as a link from the newer card to the older card,
  and "conflicts" as a link between the two cards. Links from the detection MUST be marked as
  automatic.
- **FR-005**: The brain MUST remember every checked pair with its result, so a pair is never sent
  to the LLM twice unless one of the two cards changes.
- **FR-006**: All card text sent to the LLM MUST go through secret masking first.
- **FR-007**: Detection calls MUST count against the same daily LLM budget as card generation. When
  the budget is used up, the detection MUST pause and continue after the reset.
- **FR-008**: The daemon MUST also check existing cards (cards created before this feature) in the
  background, newest projects first, within the budget.
- **FR-009**: The decision list, the search results and the full card read MUST show "superseded by
  #N" on a superseded card and "conflicts with #N" on a card in conflict, in the text answer and in
  the structured answer. The MCP tools and the matching CLI commands MUST give the same answer.
- **FR-010**: Cards without such links MUST give the same answers as before this feature.
- **FR-011**: The user MUST be able to reject an automatic "supersedes" or "conflicts" link between
  two cards with one CLI command. The brain MUST remove the link and MUST NOT create it again for
  that pair.
- **FR-012**: The panel and the TUI MUST show the same marks on a card, with a way to open the
  other card.
- **FR-013**: The detection MUST record the model, the tokens and the cost of every LLM call, the
  same way as card generation.
- **FR-014**: The detection MUST NOT change the search ranking: a superseded card is marked, not
  hidden or moved down.

### Key Entities

- **Contradiction link**: a link between two cards of the same project. Kinds: "supersedes" (from
  the newer card to the older one) and "conflicts" (between two cards). Origin: automatic or manual.
- **Checked pair**: two card ids, the content versions of both cards at check time, the result
  (supersedes, conflicts, none, rejected) and the check date. It stops repeated LLM calls.
- **Detection cost record**: the model, the tokens and the cost of one check, counted in the daily
  budget.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On a test set of 20 card pairs (10 real contradictions, 10 pairs without one), the
  detection finds at least 8 of the 10 contradictions and links at most 1 of the 10 other pairs.
- **SC-002**: A new card that contradicts an older decision shows the mark on the older card
  within 60 minutes after the new card appears.
- **SC-003**: The detection uses at most 20% of the daily LLM budget of the brain, and the total
  cost stays inside the daily and monthly budget.
- **SC-004**: An agent that asks for the decisions of a project sees every superseded decision
  marked, with 0 superseded decisions shown without a mark.
- **SC-005**: Reading a card or a decision list with marks takes no more than 10% longer than
  before, on a store of 10 000 cards.
- **SC-006**: 0 unmasked secrets in the text sent to the LLM for checks, on the secret test set.

## Assumptions

- Only decision cards are checked as the older card. A newer card of any type (session, note,
  decision) can supersede or conflict with them. Older non-decision cards are out of scope.
- The detection runs inside the daemon as a background job, like card generation. Clients only
  read the result.
- The search does not hide superseded cards (FR-014). The agent decides what to do with the mark.
- The check uses the same cheap LLM provider and settings as card generation.
- Only automatic links can be rejected with the new command; manual links keep working as before.
- Deduplication of cards (also in the GBrain "dream cycle") is not part of this feature.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-5, SC-3, SC-5
- **PRD**: FR-10, FR-20, FR-43, FR-44, FR-45, FR-50, FR-60, FR-73, FR-75
- **Deferred**: card deduplication → a later feature (no number yet); graph view of links (FR-74) →
  stays deferred
