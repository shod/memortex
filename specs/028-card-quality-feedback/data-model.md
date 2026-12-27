# Data Model: Card Quality and Card Feedback

Migration `internal/store/migrations/0007_card_quality.sql`, schema 6 → 7. Forward-only.

**Card key.** A batch re-process (`ApplyCardResult`) deletes cards and inserts new ids with the
same `uid` (`internal/store/cardresult.go`). Marks and usage must survive it, so `card_feedback`,
`card_feedback_counts` and `card_usage` are keyed on `card_uid` (no foreign key) and join
`cards.uid` on read. A row whose uid has no card is an orphan: reads never count it, and each
quality build deletes orphans (FR-029). `card_quality` is rebuilt every hour, so it keeps
`card_id` with `ON DELETE CASCADE`.

## Tables

### `card_feedback` — kept marks (latest 20 per card)

| Column | Type | Rule |
|---|---|---|
| `id` | INTEGER PK | |
| `card_uid` | TEXT NOT NULL | `cards.uid`; no FK (see Card key) |
| `verdict` | TEXT NOT NULL | CHECK IN (`useful`, `wrong`) |
| `reason` | TEXT NOT NULL DEFAULT '' | masked by `redact`; ≤ 500 runes before masking |
| `source` | TEXT NOT NULL | CHECK IN (`agent`, `user`) |
| `client` | TEXT NOT NULL DEFAULT '' | MCP client name, `cli` or `panel`; ≤ 64 runes |
| `created_at` | TEXT NOT NULL | UTC RFC 3339 |

Index: `(card_uid, created_at DESC)`; `(card_uid, verdict, source, client, created_at)` for the
10-minute dedup.

### `card_feedback_counts` — totals for rank and report

| Column | Type | Rule |
|---|---|---|
| `card_uid` | TEXT PK | `cards.uid`; no FK |
| `useful` | INTEGER NOT NULL DEFAULT 0 | ≥ 0 |
| `wrong` | INTEGER NOT NULL DEFAULT 0 | ≥ 0 |
| `last_at` | TEXT NOT NULL | time of the latest counted mark |

Updated in the same transaction as the insert into `card_feedback`. Pruning old marks never
changes the counts.

### `card_usage` — agent usage

| Column | Type | Rule |
|---|---|---|
| `card_uid` | TEXT PK | `cards.uid`; no FK |
| `returns` | INTEGER NOT NULL DEFAULT 0 | times in an agent result list |
| `opens` | INTEGER NOT NULL DEFAULT 0 | times opened by id (`get_card`) |
| `last_used_at` | TEXT NOT NULL | |

No query text, no client, no tool argument (FR-005).

### `card_quality` — result of the last build

| Column | Type | Rule |
|---|---|---|
| `card_id` | INTEGER PK | FK `cards(id)` ON DELETE CASCADE |
| `thin` | INTEGER NOT NULL | 0/1 |
| `thin_reason` | TEXT NOT NULL DEFAULT '' | `short` or `repeats_title` |
| `dup_group` | INTEGER | NULL or the smallest card id of the group |
| `dup_score` | INTEGER | percent 0…100, NULL when no group |

Index: `(dup_group)`. The build replaces all rows in one transaction. A card created after the last
build has no row: the report counts it as "not checked yet".

### `quality_state` — one row (`id = 1`)

| Column | Type | Rule |
|---|---|---|
| `built_at` | TEXT | NULL before the first build |
| `cards_checked` | INTEGER NOT NULL DEFAULT 0 | |
| `duration_ms` | INTEGER NOT NULL DEFAULT 0 | |
| `status` | TEXT NOT NULL DEFAULT 'never' | `never`, `ok`, `failed` |
| `error_class` | TEXT NOT NULL DEFAULT '' | no card text |

## Settings (table `settings`, registry in `internal/api/settings.go`)

| Key | Type | Default | Range | Used by |
|---|---|---|---|---|
| `quality.thin_chars` | int | 40 | 0…500 | build |
| `quality.dup_threshold_pct` | int | 80 | 50…100 | build |
| `quality.unused_days` | int | 30 | 1…3650 | report |
| `quality.worst_limit` | int | 20 | 1…200 | report |
| `search.feedback_wrong_pct` | int | 30 | 0…100 | rank |
| `search.feedback_useful_pct` | int | 120 | 100…300 | rank |
| `feedback.reason_max` | int | 500 | 50…2000 | validation |

All change without restart. `settings_drift_test.go` covers the new keys.

## Go types (main fields)

- `quality.CardInput{ID, Project, Namespace, Title, Summary string/…, Atoms int, Pinned bool}`
- `quality.CardResult{ID, Thin bool, ThinReason string, DupGroup int64 (0 = none), DupScore int}`
- `quality.Mark{CardID, Verdict, Reason, Source, Client}`; `quality.ValidateFeedback(Mark, max) []FieldProblem`;
  `quality.MaskFeedback(Mark) Mark`.
- `store.FeedbackResult{Duplicate bool, Useful, Wrong int}`
- `store.FeedbackMarks{Useful, Wrong int; MarkedWrong bool}`; `store.FeedbackMarksFor(ids) map[int64]FeedbackMarks`
- `store.QualityFilter{Project, Namespace string}`
- `store.Report{BuiltAt, Status, Total, NotChecked, Thin, DupGroups, DupCards, Unused, Useful, Wrong int…;
  ByOrigin map[string]Counts; Worst []WorstCard; Groups []DupGroup}`
- `store.QualitySummary{BuiltAt *time.Time, Status string, ThinPct int, DupGroups, Unused, Wrong int}`

## Origin of a card (report breakdown)

| Origin | Rule |
|---|---|
| `imported` | `cards.sync_hash IS NOT NULL` (foreign instance) |
| `own` | source kind `manual` or `outcome` |
| `llm` | all other cards |

## State and lifecycle

- Mark: received → validated → masked → dedup check → stored by uid (counters +1) → pruned when
  beyond 20 (counters unchanged) → kept through a batch re-process (same uid) → orphan after the
  card is deleted → removed by the next quality build.
- Usage: posted (card ids) → ids mapped to uids, unknown ids skipped → upsert (+returns / +opens,
  `last_used_at`) → orphan after the card is deleted → removed by the next quality build.
- Build: `never` → `ok` | `failed` (old rows kept on failure) → next build.
