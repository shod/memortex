# Research: Card Quality and Card Feedback

## R1. Where the logic lives

- **Decision**: a new component `internal/quality` with pure functions (thin rule, tokenizer,
  duplicate grouping, mark validation and masking). It may depend on `store` and `redact`. Only `app`
  uses it. The component goes into `.go-arch-lint.yml` before any code.
- **Rationale**: the same split as `internal/contradict` and `internal/outcome`; logic is test-first
  without a database.
- **Alternatives**: logic inside `store` (mixes SQL and rules, `store` must stay a leaf); inside
  `search` (wrong owner, search must stay fast and small).

## R2. Near-duplicate detection without LLM and embeddings

- **Decision**: word sets from title + summary: lower-case, split on non-letters and non-digits,
  keep words of 3+ runes, drop a short stop list (EN and RU). Similarity is Jaccard
  `|A∩B| / |A∪B|`. Default threshold 0.8 (`quality.dup_threshold`, percent 50…100). Candidate pairs
  come from an inverted index word → cards inside one project and namespace; words held by more than
  50 cards of the project are skipped as index keys. Groups are built with union-find, so one card is
  in at most one group. The group score is the minimum pair score on its edges.
- **Rationale**: deterministic, fast (10 000 cards in well under 5 s), fits intent OOS-2. The
  inverted index avoids n² on large projects.
- **Alternatives**: MinHash/LSH (more code, no need at this scale); FTS5 `MATCH` per card (10 000
  queries per build, slower); LLM judge (cost, constitution III).
- **Tuning**: the labeled fixture in `internal/quality/testdata/` checks SC-001 (≥ 90% found,
  ≤ 5% false). If 0.8 misses the target, the tasks change the default, not the rule.

## R3. Storage

- **Decision**: migration `0007_card_quality.sql`:
  - `card_feedback` — one row per kept mark (latest 20 per card);
  - `card_feedback_counts` — `useful`, `wrong` per card, updated in the same transaction (rank reads
    one row, no aggregate);
  - `card_usage` — `returns`, `opens`, `last_used_at` per card;
  - `card_quality` — `thin`, `dup_group`, `dup_score` per card, written by the build;
  - `quality_state` — one row: `built_at`, `cards_checked`, `duration_ms`, `status`, `error_class`.
  `card_quality` references `cards(id) ON DELETE CASCADE`. `card_feedback`, `card_feedback_counts`
  and `card_usage` are keyed on `card_uid` without a foreign key: a batch re-process
  (`ApplyCardResult`) deletes cards and inserts new ids with the same uid, and marks must survive it.
  Reads join `cards.uid`, so a row of a deleted card (orphan) never counts; each quality build
  deletes orphans (FR-029). Found by `/speckit-analyze` (finding C1).
- **Rationale**: per-card classification lets the report filter by project and namespace with plain
  SQL; counters keep search one join.
- **Alternatives**: one JSON snapshot of the report (no filters, stale counts of marks); aggregate
  `card_feedback` at search time (slower, grows with marks).
- **Also**: `docs/design/schema.sql` is out of date (schema 5, no 0006 tables). The same change brings
  it to schema 7.

## R4. Mark write path

- **Decision**: MCP tool `rate_card` → `Daemon.RateCard` (`internal/app/mcpdaemon.go`) →
  `apiclient.Client.RateCard` → `POST /feedback` → `api.FeedbackRecorder` → `app.feedbackRecorder`
  → `quality.ValidateFeedback` → `quality.MaskFeedback` (`redact`) → `store.AddFeedback`. The CLI
  `rate` and the panel card form use the same endpoint with `source=user`. The MCP client name comes
  from the MCP `initialize` client info; the CLI sends `cli`, the panel `panel`.
- **Dedup**: the same `(card, verdict, source, client)` within 10 minutes returns `duplicate: true`
  and writes nothing (FR-020).
- **Pruning**: after the insert, rows of the card beyond the latest 20 are deleted; the counters keep
  the totals.
- **Rationale**: the same path as `record_note`; the daemon stays the only writer (constitution IV).

## R5. Feedback in the rank

- **Decision**: `store.Candidate` gets `Useful`, `Wrong` (LEFT JOIN `card_feedback_counts`).
  `search.feedbackFactor(useful, wrong)`: `wrong > useful` → `search.feedback_wrong_pct / 100`
  (default 30); `useful > wrong` → `search.feedback_useful_pct / 100` (default 120); else 1.
  `Score = BM25 × importance × freshness × feedback`. Pinned cards get the factor too: a wrong pinned
  card must drop.
- **Flag**: `marked_wrong = wrong > useful`. `ShortCard`, `FullCard`, `apiproto.SearchHit` and
  `apiproto.FullCard` get an optional `feedback` object `{useful, wrong, marked_wrong}`, omitted when
  both counts are 0, so old answers do not change (like the 023 marks). The text form adds one line
  `Marked wrong by feedback (useful N, wrong M).`
- **Alternatives**: hide wrong cards (the spec keeps them findable); a continuous formula on the net
  count (harder to explain, no evidence it is better).

## R6. Usage counting

- **Decision**: an MCP middleware after a successful tool call collects card ids: `returned` from
  `search`, `search_context`, `recent`, `get_decisions`, `find_similar_features`,
  `get_project_summary`; `opened` from `get_card`. It posts `{tool, returned, opened}` to
  `POST /usage` in a goroutine with a 2 s timeout (`context.WithoutCancel`, the `reportFailure`
  pattern). A failure is silent (no stderr line: usage is best effort) (FR-025). The daemon upserts
  `card_usage`; unknown ids are skipped. At most 50 ids per post.
- **Not counted**: panel, TUI and CLI reads do not pass the MCP server (FR-026).
- **Alternatives**: count in the API on `/search` (counts panel reads, wrong signal); log every query
  (privacy, FR-005).

## R7. Build schedule

- **Decision**: `qualityRunner` (Runner) builds 1 minute after start, then every 60 minutes, and on
  `Wake` from `POST /quality/rebuild`. One build at a time; a request during a build sets one more
  build after it. It reads input cards with `store.QualityInput` (id, project, namespace, title,
  summary, atoms count, pinned) in pages, computes in `quality.Build`, and writes with one
  transaction `store.SaveQuality` (replace all rows of `card_quality`, update `quality_state`). It
  publishes the event `quality.built`. A failed build keeps the old rows and writes `status=failed`.
- **Rationale**: report up to 1 hour old (spec edge case); simple and idle-friendly (SC-006).

## R8. Report on read

- **Decision**: `store.QualityReport(filter)` runs a few indexed queries: totals by origin, thin,
  duplicate groups (with cards), unused (`occurred_at` older than `quality.unused_days`, no usage
  row or zero counts), marked cards, and the worst list (wrong first, then thin, then unused; ties by
  newest). Origin: `imported` when `cards.sync_hash` is not null; `own` when the source kind is
  `manual` or `outcome`; else `llm`. `store.QualitySummary()` gives the status line.
- **Status line**: `Quality: thin 7% · dup groups 3 · unused 41 · wrong 2 · built 12 min ago`, or
  `Quality: not built yet`.

## R9. Panel and TUI

- **Decision**: panel page `/quality` (nav item "Quality") with tiles (total, thin, dup groups,
  unused, wrong), a by-origin table, the worst list and the duplicate groups; filters project and
  namespace in the URL; parts reload on `brain:quality.built` and `brain:feedback.recorded`. The card
  page gets a feedback block: counts, flag, and a form (verdict buttons + reason field) that posts to
  the panel route `POST /cards/{id}/feedback`, which calls the API. The "Rebuild now" button posts to
  `/quality/rebuild`. The TUI status screen gets a `quality` row with the status line text.
- **Rationale**: same patterns as the settings form and the summary parts; strict CSP needs no JS.

## R10. Events

- **Decision**: two new SSE events from the daemon: `feedback.recorded` (`{card_id, verdict}`) and
  `quality.built` (`{built_at, status}`). The panel `mapEvent` passes them through. No card text in
  events.
