# Contract: `POST /doctor/probe`

A new route of the local API (PRD FR-60). It needs the token like every route (FR-62).

## Request

No body.

## Behavior

The daemon opens one writer transaction. It inserts one probe row, reads it back, and rolls the
transaction back. No row stays in the database. The route does not create a card, an event or a log
line with user data. It does not send an SSE event.

## Answer

`200` when the steps ran, with `ok` true or false:

```json
{ "ok": true, "steps": ["insert", "read", "rollback"] }
```

```json
{ "ok": false, "failed_step": "insert", "error": "attempt to write a readonly database" }
```

`error` is a safe, redacted text (no paths of user data, no secrets).

`401` with the standard error object when the token is wrong. The doctor reports this as a FAIL of
the `daemon` check.

## Client

`apiclient.Client.DoctorProbe(ctx) (apiproto.ProbeAnswer, error)`.

## Tests

- Table test of the handler with a fake store for each failed step.
- After a successful probe the card count and the row counts of all tables are unchanged.
- A request without the token gets `401`.
