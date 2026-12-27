# Data Model: Tray App (memortex-tray)

**Feature**: `specs/008-tray-app/spec.md` · **Plan**: [plan.md](plan.md)

The tray keeps no persistent data. All entities live in memory in `internal/tray`. Wire types come
from `internal/apiproto` (feature 007) plus the two additions in `contracts/`.

## Conn (connection state) — spec Key Entities "Connection state"

| Field | Type | Rule |
|-------|------|------|
| Phase | enum `connected`, `connecting`, `not_running`, `refused` | exactly one |
| NextRetry | time | set in `connecting`, `not_running`, `refused` |
| Attempt | int | resets to 0 on success; delay = min(1 s · 2^attempt, 15 s) (FR-004) |
| LastError | string | plain text without the token (FR-014) |

Transitions:

```text
start ──► connecting ──ok──► connected ──stream end / transport error──► connecting
              │  ▲                         │
              │  └──── retry timer ────────┘
              ├─transport error──► not_running ──retry──► connecting
              └─unauthorized────► (discover again) ─still refused─► refused ──retry──► connecting
```

## State (tray state) — spec Key Entities "Tray state"

| Field | Type | Source |
|-------|------|--------|
| Conn | Conn | connection loop |
| CardsTotal | int | `status.cards_total`; +1 on `card.created` |
| QueuePending | int | `status.queue.pending` (+ `processing`); updated on `segment.queued` and re-reads |
| TodayUSD | float64 | `status.carder.today_usd` |
| CarderState | string | `status.carder.state`; `budget.exhausted` → `paused_budget`/`paused_limit` |
| Paused | bool | `status.paused`; set at once after a successful pause/resume answer |
| Running | set of source names | `/sources` (no `finished_at`), `sync.started` / `sync.finished` (R4) |
| Warnings | list of {Source, Kind, Message, RaisedAt} | `status.warnings`; `format.warning`, `retention.warning` add (R5) |
| LogDir | string | `status.log_dir`, else local path rules (R6) |
| Busy | enum `none`, `restarting`, `starting` | controller |
| ReadAt | time | time of the last status read |

Validation: counts are ≥ 0; unknown events and unknown fields are ignored (FR-006).

## Input (what changes State) — `Reduce(State, Input) State`

| Input | Effect |
|-------|--------|
| `StatusRead{Status}` | replace counts, carder, paused, warnings, log dir; ReadAt = now |
| `SourcesRead{SourceList}` | replace Running |
| `EventIn{Event}` | per event name, see R4/R5; `dropped` → request re-read |
| `ConnChanged{Conn}` | replace Conn; on `connected` → request re-read |
| `BusyChanged{Busy}` | replace Busy |
| `ActionDone{Kind, Err}` | on pause/resume success set Paused; error → message (not stored) |

`Reduce` returns the new State and a list of follow-up commands (`ReadStatus`, `ReadSources`)
for the controller. It is pure; tests drive it with table inputs.

## IconState — spec FR-010, FR-011

`not_available` if Conn.Phase ≠ connected; else `warning` if Warnings ≠ ∅ or CarderState ∈
{`paused_budget`, `paused_limit`}; else `syncing` if Running ≠ ∅; else `idle`.

## Tooltip — spec FR-012, R15

Lines in priority order; lines drop from the end to fit 127 UTF-16 units:

1. `memortex: <state word>` (+ `(paused)` when Paused)
2. cause line for `warning` / `not_available` (newest warning `source: message`, `+N more`;
   or "daemon is not running" / "access refused, check the token file" / "connecting…")
3. `cards <n> · queue <n> · today $<0.00>`

## Menu (menu model) — spec FR-020…FR-029

| Item | Text | Enabled when |
|------|------|--------------|
| sync | "Sync now" | connected and not Paused and Busy = none |
| pause | "Pause" / "Resume" (by Paused) | connected and Busy = none |
| open_ui | "Open interface" | always (disabled when no program found, R9) |
| logs | "Open logs" | always |
| daemon | "Restart daemon" (connected) / "Start daemon" (not connected) | Busy = none |
| exit | "Exit" | always |

## Interface choice — spec Key Entities

| Field | Type |
|-------|------|
| Kind | `panel`, `tui`, `none` |
| Path | absolute program path (empty for `none`) |
| Searched | list of folders searched (for the FR-043 message) |
