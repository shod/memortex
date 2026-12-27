# Contract: browser live updates (`GET /live`)

Research: R2. Spec: FR-021, FR-042, FR-054, FR-070, FR-071.

Format: `text/event-stream`. Keep-alive comment every 25 s. Each message:

```text
event: <name>
data: {"id":123,"project":"memortex","source":"claude-code"}
```

| Name | From daemon event | Fields | Live parts that reload |
|------|-------------------|--------|------------------------|
| `sync.started` | `sync.started` | `source` | summary-sources, sources-list |
| `sync.finished` | `sync.finished` | `source` | summary-sources, summary-cards, sources-list, queue-counts |
| `segment.queued` | `segment.queued` | `source` | queue-counts |
| `card.created` | `card.created` | `id`, `project` | summary-cards, summary-cost, feed-top (when the project matches) |
| `budget.exhausted` | `budget.exhausted` | — | summary-cost, cost, status-banner |
| `warning` | `format.warning`, `retention.warning` | `source` | sources-list |
| `reload` | `dropped`, upstream reconnect, subscriber overflow | — | every live part |
| `daemon` | upstream lost / back | `state` (`down`, `up`) | status-banner |

Rules:

- Unknown daemon events and fields are not passed on (FR-071).
- No card text, query text or token in any message.
- `live.js` maps each message to `htmx.trigger(document.body, "brain:" + name, data)`; parts use
  `hx-trigger="brain:<name> from:body"`. Without JavaScript nothing happens (FR-083).
- For `card.created`, `live.js` also triggers the browser-side event `brain:feed-card` (data: `id`,
  `project`) on each element with a `data-project` attribute that is empty (all projects) or equal
  to the card's `project`. `feed-top` listens with `hx-trigger="brain:feed-card"`, so it reloads
  only when the project matches. The check is in `live.js` because htmx `allowEval` is `false`.
