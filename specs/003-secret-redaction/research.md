# Research: Secret Redaction

**Feature**: [spec.md](spec.md) · **Plan**: [plan.md](plan.md) · **Date**: 2026-11-05

Each decision has an ID (R1…R12). Tasks and code comments reference these IDs.

## R1. Match engine: Go `regexp` (RE2) from the standard library

- **Decision**: Every rule finds its secrets with `regexp` from the standard library, plus small
  Go checks after the match (name words, value exceptions, entropy).
- **Rationale**: RE2 runs in linear time. A crafted or very large input (several MB, spec edge
  case) cannot cause catastrophic backtracking. It is pure Go (NFR-04), it has no new dependency
  (constitution VIII), and compiled patterns are safe for parallel use (spec FR-012).
- **Alternatives considered**: `github.com/dlclark/regexp2` (lookbehind, but backtracking and a
  new module); a hand-written scanner (faster, but harder to read and to extend, FR-013); an
  embedded gitleaks or betterleaks rule set (hundreds of rules, a large dependency, and no control
  over markers and counts).
- **Consequence**: RE2 has no lookbehind. Rules express a left boundary as a non-capturing prefix
  `(?:^|[^A-Za-z0-9_-])` and mark the secret with a capture group (R3).

## R2. One pass over the original text, then pick spans that do not overlap

- **Decision**: The redactor runs every rule on the **original** text and collects candidate spans
  (start, end, type, marker). Then it sorts them by rule priority, then by start position, then by
  length (longer first). It accepts each span that does not overlap an accepted span. In the last
  step it builds the output from left to right in one pass.
- **Rationale**: This gives the spec rules directly: a more specific rule wins (FR-008), and each
  secret counts once (FR-008). Text outside accepted spans is copied byte for byte (FR-010). The
  result does not depend on map order or goroutines (FR-011).
- **Alternatives considered**: Apply rules one after another on the changed text. This is
  simpler, but a later rule can see markers and parts of earlier replacements. Then idempotency
  and "count once" need extra special cases.

## R3. Rule shape: name, finder, marker; priority is the list order

- **Decision**: A rule is a type name, a finder function that returns the byte spans of secrets,
  and an optional marker name (empty means "same as the type name"). The order of rules in the
  rule set is their priority. Most rules use one constructor: a regexp plus the number of the
  capture group that holds the secret.
- **Rationale**: A new type is one entry in the list plus tests (FR-013, US-4). A finder function
  lets complex rules (`env_secret`, `high_entropy`) run Go checks after the regexp. The marker
  field covers the `db_url` exception: the marker is `password`, the count goes to `db_url`
  (FR-006).
- **Alternatives considered**: An interface with methods per rule (more code, no second use yet);
  a regexp only (cannot express value exceptions or entropy).

## R4. Priority order of the built-in rules

- **Decision**: The order is: (0) existing markers, (1) `private_key`, (2) `jwt`,
  (3) `anthropic_key`, (4) `openai_key`, (5) `github_token`, (6) `gitlab_token`, (7) `aws_key`,
  (8) `telegram_token`, (9) `db_url`, (10) `env_secret`, (11) `high_entropy`.
- **Rationale**: Multi-line blocks and JWTs come first, because they contain substrings that other
  rules match. `anthropic_key` comes before `openai_key`, because `sk-ant-…` also matches the
  OpenAI pattern. Fixed-format types come before `env_secret`. For `ANTHROPIC_API_KEY=sk-ant-…`
  the more informative type `anthropic_key` wins. `high_entropy` is the last safety net
  (FR-008).
- **Existing markers**: Rule (0) protects every existing `[REDACTED:<name>]` in the input. It wins
  over all rules, it does not change the text, and it does not count. This gives idempotency
  (FR-009) and the edge case "markers in the source text".

## R5. Fixed-format patterns (refine design §9)

| Type | Pattern (RE2, secret = group 1) | Notes |
|---|---|---|
| `anthropic_key` | `(?:^\|[^A-Za-z0-9_-])(sk-ant-[A-Za-z0-9_-]{20,})` | |
| `openai_key` | `(?:^\|[^A-Za-z0-9_-])(sk-(?:proj-)?[A-Za-z0-9_-]{20,})` | loses to `anthropic_key` by priority |
| `github_token` | `(?:^\|[^A-Za-z0-9_])(gh[pousr]_[A-Za-z0-9]{30,}\|github_pat_[A-Za-z0-9_]{40,})` | |
| `gitlab_token` | `(?:^\|[^A-Za-z0-9_-])(glpat-[A-Za-z0-9_-]{20,})` | |
| `aws_key` | `(?:^\|[^A-Za-z0-9])(AKIA[0-9A-Z]{16})(?:[^A-Za-z0-9]\|$)` | exact length |
| `telegram_token` | `(?:^\|[^0-9])([0-9]{8,10}:[A-Za-z0-9_-]{35})(?:[^A-Za-z0-9_-]\|$)` | exact 35, so `12345678:word` does not match |
| `jwt` | `(?:^\|[^A-Za-z0-9_-])(eyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)` | |
| `private_key` | `(?s)(-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----\|\z))` | lazy; a truncated block goes to the end of the text; LF and CRLF |

- The trailing boundary groups (`aws_key`, `telegram_token`) are outside group 1. They are not
  replaced.
- Matches can be adjacent (two keys split by one comma). The trailing boundary consumes one
  character, so the finder restarts the search one character after the end of group 1, not after
  the full match. Tests cover this case.

## R6. `env_secret`: four forms, a name check and value exceptions

- **Decision**: One rule with four regexps. Each regexp has a name group and a value group:
  1. Line assignment: `(?m)^[ \t]*(?:export[ \t]+)?(NAME)[ \t]*=[ \t]*(VALUE)`.
     `VALUE` is `"…"`, `'…'` (the secret is inside the quotes) or `[^\s'"]+`. A `#` inside an
     unquoted value is part of the value; only `#` after whitespace starts a comment (dotenv
     rule). So `PASSWORD=abc#def` masks `abc#def` in full.
  2. Line key with a colon (`.env` with `:` and YAML):
     `(?m)^[ \t]*(?:-[ \t]+)?(NAME)[ \t]*:[ \t]+(VALUE)(?:[ \t]+#.*)?[ \t]*$`, with the
     same `VALUE` as form 1.
     An unquoted value must run to the end of the line. Then prose such as `Token: we need to fix
     it` is not masked.
  3. JSON key: `"(NAME)"[ \t]*:[ \t]*("…"|[^,}\]\s]+)`.
  4. Long CLI flag and URL query: `(?:--(NAME)(?:=|[ \t]+)|[?&](NAME)=)(VALUE)`, where a CLI value
     does not start with `-`, and a query value ends at `&`, `#` or whitespace.
- **Name check (Go)**: Make the name upper-case and remove `_`, `-` and `.`. The name matches
  when it contains `SECRET`, `TOKEN`, `PASSWORD`, `PASS`, `APIKEY` or `PRIVATE` (spec FR-005).
  So `API_KEY`, `api-key`, `Api.Key` and `apiKey` all match.
- **Value exceptions (Go, clarification Q2)**: Skip the value when it is empty, a number
  (`^-?[0-9]+(\.[0-9]+)?$`), `true`, `false` or `null` (any letter case), or it starts with
  `[REDACTED:`.
- **Rationale**: These forms cover what agents show most often: `.env`, `export`, YAML, JSON
  configs, `--password x`, `?api_key=x` (clarification Q1). Short flags (`-p`) are never
  checked.
- **Known false positives (accepted by the spec assumption "when in doubt, mask")**: names with
  `PASS` inside another word (`PASSPORT`, `COMPASS`, `BYPASS`) with a string value. The SC-002
  control set measures the rate.

## R7. `db_url`

- **Decision**: `(?i)(?:^|[^A-Za-z0-9+.-])[a-z][a-z0-9+.-]*://[^\s:/?#@]+:([^\s/?#]+)@[A-Za-z0-9\[]`.
  Group 1 (the password) gets the marker `[REDACTED:password]`, and the count goes to `db_url`
  (FR-006). Group 1 is greedy and may contain `@`, so it runs to the **last** `@` before the
  host: `user:p@ss@host` masks `p@ss` in full. The host must start with a letter, a digit or `[`
  (IPv6).
  An empty password (`user:@host`) does not match. A password that is already a marker is
  protected by rule (0).
- **Rationale**: The rule works for any scheme (postgres, mysql, redis, amqp, https). The spec
  needs "user:password@host" for any connection string, not only databases.

## R8. `high_entropy`: candidate tokens, entropy and exclusions

- **Decision**:
  1. Candidate token: a maximal run of `[A-Za-z0-9_+~.-]` of 32 or more bytes. All other
     characters split tokens: whitespace, quotes, brackets, `/`, `\`, `:`, `=`, `?`, `&`, `#`,
     `@`, `,`, `;` and all non-ASCII characters.
  2. Trim `.`, `-` and `_` at both ends. Check the length again.
  3. The token must contain at least one ASCII letter and at least one digit.
  4. The token must not be a UUID: `^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`.
  5. Shannon entropy over bytes `H = -Σ p·log2(p)` must be **greater than** 4.0.
- **Paths and URLs**: `/`, `\` and `:` split tokens. So a path or a URL becomes short segments,
  and normal segments never reach 32 characters. A long random segment inside a path or URL
  (`/api/keys/<token>`) is still masked. This is the safe direction.
- **Hashes**: A hexadecimal string has at most 16 different symbols, so its entropy is at most
  log2(16) = 4.0. The rule needs more than 4.0, so git hashes, SHA-256 values and other hex hashes
  are never masked. No git context is necessary (spec assumption).
- **Long identifiers**: Step 3 (a letter and a digit) excludes long names without digits, such as
  `TestRedactHighEntropyWithLongIdentifierName`. Their entropy can be above 4.0.
- **Accepted miss**: Standard base64 with `/` splits into segments. A short base64 secret can then
  be missed. JWTs and the known token types use URL-safe alphabets and have their own rules. This
  is documented. The SC-001 control set has no type that depends on it.
- **Alternatives considered**: Split on whitespace only (§9 literally): every long path and URL
  becomes a candidate, and the "not a path" check needs heuristics. Different thresholds for
  base64 and hex (detect-secrets style): more parameters, and §9 gives one threshold.

## R9. Synthetic secrets in tests without a secret-scanner exception

- **Decision**: Tests build positive secrets at run time from parts, for example
  `"sk-" + "ant-" + strings.Repeat("A1b2", 6)`. Random-looking tokens come from `math/rand/v2`
  with a fixed seed (`rand.NewChaCha8`), so they are the same in every run. The negative control
  text for SC-002 is a plain file `internal/redact/testdata/clean_corpus.txt` with no secrets.
- **Rationale**: The `betterleaks` step in `hk` and CI scans the repository. Literal synthetic keys
  in test files would fail it, and an allowlist is an exception that needs a human decision
  (AGENTS.md). Values built at run time never appear as one literal, so no exception is
  necessary. FR-016 (no real credentials) is true by construction.
  Expected outputs follow the same rule. The scanner also flags `user:[REDACTED:password]@host`
  as a credential URI, so tests build expected `db_url` outputs from parts as well.
- **Alternatives considered**: A betterleaks allowlist for `internal/redact/testdata/` (needs a
  human decision, and it hides real leaks in that folder); base64-encoded fixtures (harder to
  read).

## R10. Test coverage rule for each type (FR-014)

- **Decision**: All table cases live in one map, keyed by type name: `cases[type] = {positive,
  negative}`. A meta test reads `redact.Default().Types()`. It fails when a type has fewer than 3
  positive or 3 negative cases, or when the map has a type that the rule set does not have.
- **Rationale**: A new type without tests breaks the build (US-4 scenario 2). A deleted type
  cannot leave dead tests.

## R11. Performance check (SC-004)

- **Decision**: Add a benchmark `BenchmarkRedact1MB` on generated mixed text with about 1% secret
  lines. Add a test that redacts 1 MB and fails when it takes more than 1 s. The test is skipped
  when `CI` is set, the same as the search perf test (commit b57c960), because shared CI runners
  give unstable timings.
- **Expected cost**: 11 linear regexp scans plus one token scan over 1 MB is tens of milliseconds
  on a desktop CPU.

## R12a. Guard: no I/O and no logging in the package (FR-011, FR-015)

- **Decision**: A test parses the non-test `.go` files of `internal/redact` with `go/parser` and
  fails when a file imports `os`, `os/exec`, `io/fs`, `log`, `log/slog`, `net` or any `net/...`
  package, or calls `fmt.Print*` or `fmt.Fprint*`. Errors from `New` contain only rule names and
  reasons, never text.
- **Rationale**: The rule "no secret goes to a log" then has a check, not only a comment. The test
  is pure Go and needs no new linter config.
- **Alternatives considered**: `depguard` in `.golangci.yml` for one path (more config; the test
  stays local to the package).

## R12. Callers and the architecture rules

- **Decision**: This feature adds only `internal/redact`. The component already exists in
  `.go-arch-lint.yml` as a leaf with no project dependencies. No arch-lint change is necessary.
- **Note for later features**: `collector` already may depend on `redact` (feature 004). The
  `logging` component is a common component, and it has no `redact` dependency. If feature 004 or
  005 needs to redact inside the logger (PRD FR-15), that feature changes `.go-arch-lint.yml`, or
  the caller redacts the text before it logs it. This feature does not decide it.
- The existing `logging.Secret` type (feature 002) masks configuration values with `***`. It stays
  as it is. It is a different mechanism (typed values, not free text).
