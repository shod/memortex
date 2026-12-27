# Data Model: Due Items

Feature 033. No schema change: the schema version stays as it is. All entities are computed on each
request from rows that feature 031 writes (see [research.md](research.md) R1, R2).

## Stored input (read only)

| Source | Field | Use |
| --- | --- | --- |
| `items` (`kind = 'file'`, source kind `markdown`) | `id` | key of the note |
| | `title` | item title (masked) |
| | `url` | relative file path (masked) |
| | `scope` | `personal` or `team` (feature 030) |
| | `stale_at` | must be NULL (active note) |
| | `occurred_at` | last text change (R2) |
| | `meta_json.frontmatter` | masked frontmatter map |
| `sources` | `name`, `kind`, `enabled` | source name; only enabled `markdown` sources |
| `cards` | `MIN(id)` per `item_id` | card id for `get_card`; 0 when the note has no card yet |

## DueNote (store → mcpserver)

One row of `Store.DueNotes`.

| Field | Type | Notes |
| --- | --- | --- |
| `ItemID` | int64 | |
| `Title` | string | |
| `Path` | string | `items.url` |
| `Source` | string | source name |
| `Scope` | string | `personal` or `team` |
| `ChangedAt` | time.Time | `items.occurred_at`, UTC |
| `Frontmatter` | map[string]any | decoded from `meta_json`; nil when absent |
| `CardID` | int64 | 0 = no card yet |

## DueSettings (config `[due]`)

| Field | TOML key | Default | Rule |
| --- | --- | --- | --- |
| `DateField` | `date_field` | `next_action_date` | non-empty, at most 100 characters |
| `OwnerField` | `owner_field` | `owner` | same |
| `NextActionField` | `next_action_field` | `next_action` | same |
| `StatusField` | `status_field` | `status` | same |
| `ClosedStatuses` | `closed_statuses` | `["done", "closed", "cancelled"]` | list of non-empty strings; compared case-folded and trimmed; an empty list turns the rule off |
| `Days` | `days` | 7 | 0..365 |
| `StallDays` | `stall_days` | 14 | 0..3650; 0 turns the stalled rule off |

## DueQuery (request)

| Field | Default | Rule |
| --- | --- | --- |
| `Scope` | `all` | `personal`, `team` or `all` |
| `Owner` | none | 1..200 characters after trimming; case-folded match |
| `Days` | `DueSettings.Days` | 0..365 |
| `Limit` | 20 | 1..100 |

## DueItem (answer)

| Field | JSON | Notes |
| --- | --- | --- |
| Title | `title` | |
| Owner | `owner` | omitted when empty; a list owner is joined with a comma and a space |
| Next action | `next_action` | omitted when empty |
| Due date | `due_date` | `YYYY-MM-DD`; omitted when the note has no valid date in the window |
| Marks | `marks` | subset of `overdue`, `due_today`, `upcoming`, `stalled`, in this order |
| Days late | `days_late` | > 0 only with `overdue` |
| Days in window | `days_left` | ≥ 0 with `due_today` or `upcoming` |
| Days without change | `days_unchanged` | only with `stalled` |
| Last change | `changed` | `YYYY-MM-DD` (local date of `ChangedAt`) |
| Path | `path` | |
| Source | `source` | |
| Scope | `scope` | always present (FR-015) |
| Card id | `card_id` | omitted when 0 |

## DueAnswer

| Field | JSON | Notes |
| --- | --- | --- |
| Today | `today` | `YYYY-MM-DD` |
| Days | `days` | the window used |
| Scope | `scope` | the scope used |
| Owner | `owner` | omitted when no filter |
| Total | `total` | matching items before the limit |
| Counts | `counts` | `overdue`, `due_today`, `upcoming`, `stalled`, `bad_dates` |
| Items | `items` | at most `Limit`; never null |

## Rules (state of one note)

Evaluated per note, in this order:

1. Owner filter does not match → skip.
2. Status field is a closed value → skip.
3. Not tracked (no date, owner or next action value) → skip.
4. Parse the date field. A present but invalid value → `bad_dates + 1`, no date marks.
5. Valid date `d`: `d < today` → `overdue`; `d == today` → `due_today`;
   `today < d ≤ today + days` → `upcoming`; later → no date mark.
6. `stall_days > 0` and `today − localDate(ChangedAt) > stall_days` → `stalled`.
7. No mark → skip. Otherwise the note is one item (group 1 with a date mark, else group 2).

## status

`apiproto.Status.Due` = `{ "overdue": N }` when at least one markdown source is enabled; omitted
otherwise. N = `counts.overdue` of `SelectDue` with scope `all`, no owner, `days` = 0.
