# Data Model: Terminal Interface (memortex-tui)

The TUI has no storage. This file describes the in-memory state of the Bubble Tea model in
`internal/tui` and the messages that change it. Wire types come from `internal/apiproto`
(feature 007, `specs/007-local-api/data-model.md`); they are not copied here.

## Root model

| Field | Type (Go sketch) | Notes |
|---|---|---|
| `screen` | `Screen` (`search`, `card`, `feed`, `status`) | Current screen. `card` is entered from search, feed or another card |
| `width`, `height` | `int` | From `tea.WindowSizeMsg`. Below 80×24 → `tooSmall` view (FR-053) |
| `conn` | `ConnState` | See below |
| `search` | `SearchState` | |
| `card` | `CardState` | |
| `feed` | `FeedState` | |
| `status` | `StatusState` | |
| `projects` | sorted set of `string` | Project slugs seen in any answer (R8) |
| `stream` | stream handle or nil | The open event stream (R6) |
| `statusDirty` | `bool` | Set by events; cleared when a `/status` call starts (R6) |
| `stale` | `bool` | `true` while not connected and data from an earlier connection is on screen (FR-008). It lives on the root model, not in `ConnState`, because `onConnLost` and `onStatus` rebuild `ConnState` from scratch and would wipe it |
| `reopens` | `int` | Quick stream closes in a row; picks the reopen delay (R6). An event, a healthy stream or a lost connection resets it |
| `loc` | `*time.Location` | `time.Local` in the program, fixed in tests (R9) |
| `now` | `func() time.Time` | Clock; fake in tests |

## ConnState

| Field | Notes |
|---|---|
| `phase` | `connecting`, `connected`, `not_running`, `refused`, `error` |
| `attempt` | Number of failed tries since the last success; picks the interval 1, 2, 4, 8, 15 s (R5) |
| `nextRetry` | Time of the next automatic retry; shown on screen |
| `lastErr` | Short error text for the user. Never holds the token (FR-007) |

Transitions:

```text
start ──► connecting ──Status ok──► connected ──Events open──► connected (+stream)
             ▲   │                      │
             │   ├─ErrNotRunning──► not_running ─┐
             │   ├─ErrUnauthorized─► refused ────┤ retryTick or key r
             │   └─other error────► error ───────┤ (Rediscover, then Status)
             └──────────────────────────────────┘
connected ──call fails with ErrNotRunning / stream ends with daemon gone──► not_running (stale = true)
connected ──stream ends, Status still ok──► connected (reopen stream, reload status) (FR-040)
            a stream that lived < 5 s with no event is reopened after 1, 2, 4, 8, 15 s (R6), not at once
```

## SearchState

| Field | Notes |
|---|---|
| `input` | `textinput.Model`; the query text |
| `project`, `typ` | Filters; `""` means all (FR-010) |
| `limit` | 8 by default; `+` raises it to 20 and then to 50 (API max) (FR-012) |
| `seq` | Sequence number of the latest search (R7) |
| `loading` | Shows a spinner while the latest search runs |
| `hits` | `[]apiproto.SearchHit` of the latest answer |
| `selected` | Index in `hits` |
| `lastQuery` | The query and filters that produced `hits`; empty list + `lastQuery` set → "no cards found" (FR-013) |

## CardState

| Field | Notes |
|---|---|
| `current` | `apiproto.FullCard` or nil while loading |
| `viewport` | `viewport.Model`; scroll position (FR-014) |
| `relatedSel` | Selected related card |
| `history` | Stack of back targets: `{screen, cardID, selection, scroll}` (FR-015) |
| `notFound` | Set on `not_found` answer; shows "card not found" and returns to the list |

## FeedState

| Field | Notes |
|---|---|
| `project` | Filter; `""` means all (FR-021) |
| `cards` | `[]apiproto.ShortCard`, newest first; grouped by local day only in `View` (R9) |
| `cursor` | `NextCursor` of the last page; `""` = no more pages |
| `seq`, `loading` | As in search (R7) |
| `selected` | Index in `cards` |
| `seen` | Set of card ids, so a `card.created` event and a page load never show one card twice |

## StatusState

| Field | Notes |
|---|---|
| `last` | `apiproto.Status` of the latest answer (FR-030) |
| `readAt` | Time of that answer; shown as "updated 3 s ago" |
| `syncing` | Source names between `sync.started` and `sync.finished` (US-4 scenario 2) |

## Messages (Update inputs)

| Message | From | Effect |
|---|---|---|
| `tea.WindowSizeMsg` | terminal | Resize; sub-views get the new width |
| `tea.KeyPressMsg` | terminal | Keys per [contracts/cli.md](contracts/cli.md) |
| `statusMsg{status, err}` | `Backend.Status` | Connect, update status, or go to a failure phase |
| `searchMsg{seq, answer, err}` | `Backend.Search` | Drop if `seq` is old; else fill `hits` |
| `cardMsg{id, card, err}` | `Backend.Card` | Fill `card.current` or set `notFound` |
| `feedMsg{seq, page, err, append}` | `Backend.Cards` | Replace or append feed cards |
| `projectsMsg{page}` | first `Backend.Cards` after connect | Fill `projects` (R8) |
| `streamOpenedMsg{stream}` / `eventMsg{event}` / `streamClosedMsg{err}` | `Backend.Events` | R6 |
| `retryTickMsg{attempt}` | `tea.Tick` | Start a retry if `attempt` is still current |
| `statusTickMsg` | `tea.Tick` (500 ms) | Call `/status` if `statusDirty` |

Every text field from an answer or an event goes through `sanitize` before it is stored in the
model (R10).
