# Contract: LLM input and answer

**Package**: `internal/carder` | **Spec**: FR-006–FR-010 | **Design**: `docs/design/card-prompt.md`
§1–§4, `docs/design/card.schema.json`

## System prompt

- File `internal/carder/prompt/system_v1.txt`, embedded; text of prompt design §2 without change.
- `PromptVersion = 1`. A change of the text needs a new file and a new version.

## User input

```text
<meta>
source: <sources.kind>
kind: <items.kind>
date: <items.occurred_at, RFC 3339 UTC>
project: <projects.slug of the item, or "unknown">
known_projects: <slug and aliases of all projects, comma-separated, sorted>
title: <items.title, or "unknown">
mode: <dialog | run>
segments: <number of segments in the batch, or "part k of n" for an oversize segment>
previous_card: <title> — <summary> of the last card of this item, or "none">
</meta>
<content>
<segment texts in seq order, joined with one empty line>
</content>
```

Rules:

- All text comes from the database and is already redacted (feature 004). The builder redacts
  `previous_card` and `title` once more (cheap; guards against older rows).
- `mode` is `run` when the batch has a `run` segment, else `dialog`.
- Golden test: the design example (prompt design §5) gives a byte-exact expected input.

## Answer validation

The answer must decode as the schema (`additionalProperties: false` at every level) and pass:

| Rule | Source |
|---|---|
| `skip` and `cards` required; `cards` ≤ 5 | schema |
| card: `card_type` in 8 values; `title` 5–90 runes; `summary` 20–500; `keywords` 5–25 items of 2–40; `questions` 2–6 items of 8–160; `atoms` ≤ 12, `type` in 8 values, `text` 3–600; `entities` ≤ 15, `kind` in 5 values, `name` 1–60; `importance` 1–3; `project_hint` null or ≤ 60 | schema |
| `skip_reason` null or ≤ 200 | schema |
| `skip=true` and `cards` not empty → invalid | spec edge case |
| `skip=false` and `cards` empty → skip with reason `empty_answer` | spec edge case |
| `mode=run`: exactly one `run` card, at most 3 others | spec US1-6, design §12 item 6 |
| `mode=dialog`: no `run` card | spec edge case |

Lengths count Unicode runes, not bytes (the JSON-schema meaning).

## Repeat request (FR-008)

When the first answer is invalid, the carder sends the same `System` and this `Input`:

```text
<original input>

<validation_error>
Your previous answer was not valid: <validator text, max 1000 chars>.
Return only JSON that matches the schema.
</validation_error>
```

The invalid answer text is not sent back (it can be long, and the model does not need it). A
second invalid answer is a failed attempt. Both calls get an `llm_calls` row (`attempt` 1 and 2).

## Mapping to the database

See [data-model.md](../data-model.md) § Card. All writes of one batch result are in one
transaction (FR-011): delete old cards of the `batch_id`, insert cards, entities, card entities,
links, the `llm_calls` row(s), and the new segment status.
