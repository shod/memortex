# Contract: Prompt Composition and Card Type Validation

## Built-in default profile

- Id `default`, version `1`, layer `builtin`.
- System prompt: `carder.SystemPrompt`, byte for byte.
- Schema: `carder.CardSchema`, byte for byte.
- Allowed types: the 8 built-in types of `card.schema.json`.
- Every segment that is not a markdown segment, and every markdown segment with no matching rule,
  uses this profile.

## Bundle profile

System prompt = `SystemPrompt` + `"\n\n"` + block:

```text
PROFILE meeting-notes v3 (from the settings bundle; it adds rules to the text above):
<redacted instructions>

ALLOWED card_type VALUES (use only these):
- decision - a decision was made / an option was chosen (and why);
- task - something to do / an open task;
- incident - <redacted description from card-types/incident.yaml>
```

- Built-in types use the description of the base prompt, unless a layer declares the same id with
  its own description.
- In run mode the schema enum and `Validate` also allow `run`; the block text does not list it
  (FR-013).
- The order of the list is the order of `card_types` in the profile file.

Schema = `CardSchema` with `$defs.card.properties.card_type.enum` replaced by the allowed list.
All other parts of the schema stay the same.

## Validation

- `Validate` rejects a card whose `card_type` is not in the allowed list of the batch. The error
  text names the type and the list, so the retry prompt can fix it (FR-42).
- A batch answer with one bad card is invalid as a whole, as today.

## Records

Each card and each `llm_calls` row of the batch records `profile_id` and `profile_version` next to
`model` and `prompt_version`. `FindReuse` reuses an answer only when the profile id and version
match too.

## Store and clients

- `store.ValidCardType(t)` is true for the built-in types, `outcome`, and any id that matches
  `^[a-z][a-z0-9-]{1,39}$`.
- The type filter of the local API (`internal/api/params.go`) and of MCP tools
  (`internal/mcpserver/input.go`) accepts the same values.
- The TUI and the panel show a custom type with their default glyph. Their filter lists stay
  built-in.
