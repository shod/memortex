# Contract: Contradiction Check LLM Input and Answer

Prompt version 1. Files: `internal/contradict/prompt/system_v1.txt`,
`internal/contradict/schema/verdict.schema.json`.

## Input

All text is masked with `redact` before it goes into the input (constitution II). Atoms are cut to
the first 10. The older card comes first.

```text
<older_card>
id: 812
date: 2026-10-02
type: decision
title: Keep the card cache in memory
summary: ...
atoms:
- ...
</older_card>
<newer_card>
id: 1290
date: 2026-11-10
type: session
title: Move the card cache to Redis
summary: ...
atoms:
- ...
</newer_card>
```

## System prompt (meaning)

- Both cards are from the same project.
- Answer `supersedes` when the newer card changes or cancels the decision of the older card.
- Answer `conflicts` when the two cards say opposite things and it is not clear that the newer one
  replaces the older one.
- Answer `none` when they agree, talk about different things, or one only adds details.
- When unsure, answer `none`. A wrong link costs more than a missed one.
- Answer with JSON only.

## Answer

```json
{"verdict": "supersedes", "reason": "The newer session moved the cache from memory to Redis."}
```

| Field | Rule |
|---|---|
| `verdict` | required; one of `supersedes`, `conflicts`, `none` |
| `reason` | required string; trimmed; cut to 200 characters; masked before it is stored |

- Extra fields are ignored. Text around the JSON object is an invalid answer.
- An invalid first answer gets one repeat. The repeat adds `<validation_error>…</validation_error>`
  with the error text.
- A second invalid answer is a failed attempt (research R8).
