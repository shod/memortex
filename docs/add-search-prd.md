# Task: analyze and improve semantic search in memortex

## Context

Memortex is a memory service for coding agents. It stores "cards" and exposes

these tools: `search`, `get_decisions`, `get_card`, `recent`, `search_context`,

`record_note`, `record_outcome`, `find_similar_features`.

I found these problems while I used it on the project `acme-b2c`:

1. `search` works by words, not by meaning.

   - The query "final document with 4 tickets" does not find the card that

     says "четыре тикета".

   - Russian and English queries do not find each other.

2. `search` returns at most 50 cards. It has no pagination (no `offset` or

   `cursor`).

3. `search` has no filter by date. I can filter only by `project` and `type`.

4. `get_decisions` has a `module` parameter. It matches whole words in the

   card text. It is not a real module tag. `module: "rate-limit"` returns 0

   results, but `module: "rate"` returns 7.

5. The `search` result shows only a short `summary`. Links and facts are in

   `atoms`, which I can read only with `get_card`.

6. Two cards can conflict. Example: card 5468 says "agreed", card 5470 says

   "proposals, not accepted". The service does not show this conflict.

7. Short exact queries work well: an ID (`2EiSSVpM97k9uQvWjQ4WdC`), a code

   (`TrustProxies`), `Fix Plan`. Do not break this.

## Rules

- Do not change anything in phase 1. Read code only.

- Do not delete or migrate existing cards without my written yes.

- Do not send card text to an outside service (for example an embedding API)

  without my written yes. Cards can hold private project data.

- Keep all files, comments and commit messages in English.

- Do not commit. Show me the diff.

## Phase 1: analysis (read only)

Answer these questions. Quote file paths and line numbers.

1. What is the architecture? Language, storage (SQLite, PostgreSQL, other),

   how the MCP tools connect to the storage.

2. How does `search` work today? Full-text index, `LIKE`, BM25, or other?

   How does it rank results? What is the default `limit`?

3. How does `get_decisions` match `module`? Where do module names come from?

4. How does the service create the `keywords`, `entities` and `atoms` fields

   of a card? Who writes them (a model or a rule)?

5. How many cards exist now? What is the average card size?

   Are embeddings stored anywhere?

6. Which tests exist for search? Which cases are missing?

Then write a short report:

- Bottlenecks (max 5).

- A table of options with effort (S/M/L) and risk.

## Phase 2: plan (wait for my approval)

Propose a plan with small steps. Use this order unless phase 1 shows a better one:

1. Search API (effort S):

   - add `date_from` and `date_to` filters to `search`;

   - add `offset` or `cursor`;

   - return `has_more` and `total`;

   - return `atoms` of type `link` in the search result.

2. `module` (effort S): normalize names (`rate-limit` = `rate limit` = `rate_limit`),

   or add a real tag list.

3. Query expansion (effort S/M): add synonyms and translations (RU/EN)

   before the search. Keep the exact-match path.

4. Hybrid search (effort M/L):

   - keep the keyword index (BM25) for IDs, codes, IPs and names;

   - add a vector index with multilingual embeddings;

   - merge the two ranked lists with Reciprocal Rank Fusion;

   - make the embedding model a config option;

   - prefer a local model. Ask me before any outside API.

5. Conflict marker (effort M): when two cards of type `decision` on the same

   topic have different status, mark them in the result.

For every step give: files to change, tests to add, how to roll back.

## Phase 3: implementation (only after I approve a step)

- One step = one branch = one reviewable diff.

- Write tests first for each step.

- Do not break these regression queries (they must still return card 5435

  in the top 3):

  - `2EiSSVpM97k9uQvWjQ4WdC`

  - `Fix Plan`

  - `TrustProxies`

- Add these new queries as tests (semantic search, after step 4):

  - "итоговый документ с 4 тикетами и схемами" → card 5435

  - "ограничение числа запросов" → cards about rate limit

  - "rate limit" and "лимит запросов" must give similar top-5 results.

## Output format

- Start with the main answer in 2-3 sentences.

- Then details in short paragraphs, numbered steps, one action per step.

- Write warnings before the step they apply to.
