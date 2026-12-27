# Contract: MCP Tool `record_note`

Extends [018 mcp-tools](../../018-mcp-agent-tools/contracts/mcp-tools.md). The server now has ten
tools. Error style, the unknown-tool answer and failure reports stay as in 018.

## `record_note` (FR-001, FR-002, FR-004…FR-011)

Description (shown to agents): "Save one short decision or note in the brain right now. Use it for a
fact that no session holds, for example 'we chose X because Y'. For the result of a whole
implementation use record_outcome."

Input schema:

| Field | Type | Required | Rule |
|---|---|---|---|
| `text` | string | yes | 1-2000 characters |
| `type` | string | no | `note` (default) or `decision` |
| `reason` | string | no | up to 1000 characters; only for `decision` |
| `project` | string | no | project slug; default: the project of the server working folder |
| `tags` | array of string | no | up to 10 short words |

Answer text:

```text
Saved decision #512 in project memortex.
```

```text
Already saved: note #498 in project memortex.
```

Structured content: `{"card_id": 512, "type": "decision", "project": "memortex", "duplicate": false}`.
`project` is `""` when the record has no project.

Errors (tool errors, `isError: true`):

| Case | Text |
|---|---|
| daemon does not run | `the brain daemon does not run; start it. The note was not saved` |
| invalid field | `note not saved: <field>: <problem>; ...` |
| API not available | `the brain daemon API is not available (<reason>); check memortex status. The note was not saved` |
| other daemon error | `note not saved: the brain daemon answered <code>; check memortex status` |

The tool never stores the record in any other place.
