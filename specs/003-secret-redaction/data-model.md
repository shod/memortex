# Data Model: Secret Redaction

**Feature**: [spec.md](spec.md) · **Research**: [research.md](research.md)

The feature has no database schema change. All entities are in-memory values in `internal/redact`.
Feature 004 writes `Result.Total` to the existing column `segments.redactions`.

## Rule

One secret type (spec Key Entities: Rule).

| Field | Meaning | Validation |
|---|---|---|
| `Name` | Type name, for example `github_token`. Used in the marker and in counts. | `^[a-z0-9_]+$`; unique in a rule set |
| `Marker` | Name inside the marker. Empty means "same as `Name`". Only `db_url` sets it (`password`). | empty or `^[a-z0-9_]+$` |
| `Find` | Returns the byte spans `[start, end)` of secrets in the text. | spans are inside the text, `start < end` |

- The rule has no state. The same rule can run in parallel (FR-012).
- Priority is the position of the rule in the rule set (R3, R4).

## Rule set (`Redactor`)

The ordered list of rules (spec Key Entities: Rule set).

- `Default()` is the built-in rule set from research R4. It is built once and shared by all
  callers.
- `New(rules...)` builds a rule set for tests and future extensions. It returns an error when a
  name is invalid or used twice, or when `Find` is nil.
- The rule set is immutable after it is built.

## Span (internal)

A candidate match before the overlap step (R2).

| Field | Meaning |
|---|---|
| `Start`, `End` | Byte offsets in the original text |
| `Rule` | Index of the rule (= priority); index `-1` for a protected existing marker |

Accepted spans do not overlap. The output keeps every byte outside accepted spans.

## Result

The output of one call (spec Key Entities: Redaction result).

| Field | Meaning | Rules |
|---|---|---|
| `Text` | The masked text | equals the input when `Total == 0` |
| `Total` | Number of replaced secrets | `Total == sum(ByType)`; protected markers do not count |
| `ByType` | Number of replacements per type name | only types with count > 0; nil when `Total == 0` |

- `Result` never holds a secret or a part of a secret (FR-015).
- Idempotency: `Redact(Redact(x).Text)` gives `Text` equal to `Redact(x).Text` and `Total == 0`
  (FR-009).

## Marker

Format: `[REDACTED:<name>]`, where `<name>` matches `^[a-z0-9_]+$`.
The protection pattern for existing markers is `\[REDACTED:[a-z0-9_]+\]` (R4, rule 0).
