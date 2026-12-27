# Contract: `internal/redact` Go API

**Feature**: [../spec.md](../spec.md) · **Data model**: [../data-model.md](../data-model.md)

This is the public API of the package for other packages of the daemon (collectors, card
generator, export). Names and behavior below are the contract. Function bodies are not.

```go
package redact

// Result is the output of one redaction call. It never contains a secret.
type Result struct {
    Text   string         // masked text
    Total  int            // number of replaced secrets
    ByType map[string]int // replacements per type name; nil when Total == 0
}

// Rule is one secret type. Priority is the position in the rule set.
type Rule struct {
    Name   string                    // ^[a-z0-9_]+$, unique in a rule set
    Marker string                    // name in [REDACTED:<Marker>]; "" means Name
    Find   func(text string) [][2]int // byte spans [start, end) of secrets
}

// RegexpRule builds a Rule whose secret is capture group `group` of re.
func RegexpRule(name string, re *regexp.Regexp, group int) Rule

// Redactor is an immutable ordered rule set. Safe for concurrent use.
type Redactor struct { /* unexported */ }

// New validates the rules and builds a Redactor. The order of rules is their priority.
func New(rules ...Rule) (*Redactor, error)

// Default returns the built-in rule set (research R4). Same value on every call.
func Default() *Redactor

// Redact masks all secrets in text.
func (r *Redactor) Redact(text string) Result

// Types returns the type names in priority order.
func (r *Redactor) Types() []string

// Redact is Default().Redact(text).
func Redact(text string) Result
```

## Behavior

| ID | Contract | Spec |
|---|---|---|
| C1 | Each secret becomes `[REDACTED:<Marker or Name>]` | FR-002, FR-006 |
| C2 | Bytes outside accepted spans are not changed (CRLF, Unicode stay) | FR-010 |
| C3 | Overlaps: earlier rule wins; same rule: earlier start, then longer span wins; each secret counts once | FR-008 |
| C4 | Existing `[REDACTED:<name>]` in the input is kept and not counted | FR-009 |
| C5 | Same input → same `Result` | FR-011 |
| C6 | No I/O, no network, no logging, no panics on any valid Go string (also invalid UTF-8) | FR-011, FR-015 |
| C7 | `New` returns an error for an empty, invalid or duplicate name, an invalid marker or a nil `Find` | FR-013 |
| C8 | `Find` spans out of range or with `start >= end` are ignored, not a panic | FR-013 |
| C9 | Empty input → `Result{Text: "", Total: 0, ByType: nil}` | spec edge cases |

## Built-in types (`Default().Types()`)

`private_key`, `jwt`, `anthropic_key`, `openai_key`, `github_token`, `gitlab_token`, `aws_key`,
`telegram_token`, `db_url`, `env_secret`, `high_entropy`. Patterns: research R5–R8.

## Example (illustrative)

```text
in:  connect postgres://app:<pw>@db:5432/main and export API_KEY="abc123def"
out: connect postgres://app:{P}@db:5432/main and export API_KEY="[REDACTED:env_secret]"
     where {P} is the marker [REDACTED:password]
ByType: {db_url: 1, env_secret: 1}, Total: 2
```
