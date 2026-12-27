# Contract: carder part of `memortex status`

**Command**: `memortex status` (text) and `memortex status --json` | **Spec**: FR-025,
FR-017, FR-013a

The status report gets one new object `carder`. It is present when the store is present. Existing
fields do not change.

## JSON

```json
"carder": {
  "state": "paused_budget",
  "reason": "daily card limit reached (300)",
  "resume_at": "2026-11-07T00:00:00+01:00",
  "provider": "claude-cli",
  "model": "haiku",
  "queue": { "pending": 120, "processing": 0, "failed": 2, "failed_final": 1 },
  "today": { "day": "2026-11-06", "cards": 300, "cost_usd": 0.4123, "calls": 212 },
  "limits": { "daily_cards": 300, "daily_usd": 1.0 }
}
```

| Field | Rule |
|---|---|
| `state` | `idle` \| `working` \| `paused_budget` \| `paused_limit` \| `not_ready`; `idle` when the table has no row yet |
| `reason` | safe text; omitted when empty |
| `resume_at` | local time with offset; only for the two paused states |
| `queue.failed_final` | failed segments with no next attempt (4 attempts done) |
| `today` | sums of `llm_calls` for the local budget day |

## Text

```text
carder:         paused (budget) until 2026-11-07 00:00 — daily card limit reached (300)
provider:       claude-cli / haiku
queue:          120 pending, 0 processing, 2 failed (1 final)
today:          300 cards, $0.4123, 212 calls (limits: 300 cards, $1.00)
```

The text never shows segment text, card text or the API key.
