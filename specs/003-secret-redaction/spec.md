# Feature Specification: Secret Redaction

**Feature Branch**: `003-secret-redaction`

**Created**: 2026-11-05

**Status**: Draft

**Input**: User description: "Secret masking library: types and patterns from
docs/design/spec-collector-claude-code.md §9, entropy check, replacement counter, table tests
for each type. Covers FR-20, FR-21."

## Clarifications

### Session 2026-11-05

- Q: Should the `env_secret` rule also mask secret values in JSON/YAML keys, CLI flags and URL
  query parameters, not only in `NAME=value` lines? → A: Yes (option B): `NAME=value` lines plus
  JSON/YAML keys, long CLI flags (`--name value`, `--name=value`) and URL query parameters; short
  flags such as `-p` are excluded; HTTP headers are not added as a separate type.
- Q: When a secret word is in the name but the value is clearly not a secret, should the rule
  leave the value visible? → A: Yes (option B): values that are only a number, `true`/`false`,
  `null` or empty stay visible; placeholders are masked like other values.

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). The user pastes tokens, keys and
passwords into AI agent sessions. The product collects these sessions. This feature gives one
shared redaction step: every collector, the card generator, the logs and the exports pass text
through it before the text goes anywhere. The direct consumers are other product features (first:
the Claude Code collector, feature 004); the user sees the result as "no secret ever appears in the
store, in the LLM requests or in the logs" (G-5).

### User Story 1 - Known secrets are masked before storage (Priority: P1)

A session text contains a known secret: an Anthropic or OpenAI key, a GitHub or GitLab token, an
AWS access key, a Telegram bot token, a JWT or a private key block. The redaction step replaces
each secret with a marker that names its type, for example `[REDACTED:github_token]`. The text
around the secret stays the same, so the card still makes sense.

**Why this priority**: These are the most frequent and the most dangerous secrets in agent
sessions. Without this step, feature 004 cannot write anything to the store (constitution II).

**Independent Test**: Give the redaction step a table of texts. Each text holds one synthetic
secret of one supported type, plus normal words around it. Check the output text, the marker type
and the count for each row.

**Acceptance Scenarios**:

1. **Given** a text with one secret of a supported fixed-format type, **When** the text passes the
   redaction step, **Then** the secret is replaced by `[REDACTED:<type>]` with the correct type
   name, and all other characters of the text stay unchanged.
2. **Given** a text with several secrets of different types, **When** the text passes the
   redaction step, **Then** every secret is replaced, and the result reports the total number of
   replacements and the number per type.
3. **Given** a text with a private key block over many lines, **When** the text passes the
   redaction step, **Then** the full block, from the begin line to the end line, becomes one
   marker `[REDACTED:private_key]`.
4. **Given** a text with no secrets, **When** the text passes the redaction step, **Then** the
   output is identical to the input and the count is 0.

---

### User Story 2 - Secrets in configuration lines and connection strings (Priority: P1)

A session shows the content of a `.env` file or a database connection string. The redaction step
masks the value of a variable whose name marks it as secret, and the password part of a connection
string. The variable name, the user name, the host and the database name stay visible, because
they are useful context and not secret.

**Why this priority**: Agents read `.env` files and configuration very often. These secrets have
no fixed format, so the fixed-format rules of Story 1 do not find them.

**Independent Test**: Give the redaction step lines like `DB_PASSWORD=...`, `export API_KEY=...`,
`GITHUB_TOKEN: "..."`, `{"password": "..."}`, `mysql --password ...`, `https://host/?api_key=...`
and `postgres://app:<pw>@localhost:5432/db`. Check the output of each line.

**Acceptance Scenarios**:

1. **Given** a line `NAME=value` where the name contains `SECRET`, `TOKEN`, `PASSWORD`, `PASS`,
   `API_KEY` or `PRIVATE` (any letter case), **When** the line passes the redaction step, **Then**
   the name and the separator stay, and only the value becomes `[REDACTED:env_secret]`.
2. **Given** a line `NAME=value` where the name does not contain these words (for example
   `PORT=8080`, `LOG_LEVEL=debug`), **When** the line passes the redaction step, **Then** the line
   stays unchanged.
3. **Given** a secret name in another key-value form — a JSON key (`"password": "x"`), a YAML key
   (`password: x`), a long CLI flag (`--password x`, `--api-key=x`) or a URL query parameter
   (`?token=x&page=2`), **When** the text passes the redaction step, **Then** only the value becomes
   `[REDACTED:env_secret]`; the key, the quotes, the flag and the other URL parameters stay.
4. **Given** a short CLI flag (`mkdir -p dir`, `claude -p "prompt"`), **When** the text passes the
   redaction step, **Then** it stays unchanged.
5. **Given** a connection string `scheme://user:password@host/...`, **When** it passes the
   redaction step, **Then** the result is `scheme://user:[REDACTED:password]@host/...` and the
   count for type `db_url` grows by 1.
6. **Given** a URL without a password (`https://user@host`, `https://host/path`), **When** it
   passes the redaction step, **Then** it stays unchanged.

---

### User Story 3 - Unknown random-looking secrets are caught by entropy (Priority: P2)

A session contains a secret of a type that no rule knows: a long random string from a new service.
The redaction step measures how random the string is (Shannon entropy: the average number of bits
of information per character). A long string with no spaces and high entropy becomes
`[REDACTED:high_entropy]`. Normal long strings that are not secret, such as file paths, URLs
without credentials, git commit hashes, UUIDs and long names without digits, stay visible.

**Why this priority**: This is the safety net for secret types that are not in the list. It comes
after Stories 1 and 2 because it can give false positives, and it needs careful negative tests.

**Independent Test**: Give the redaction step a table of long strings: random tokens (must be
masked) and paths, commit hashes, UUIDs, long words and identifiers (must stay). Check each row.

**Acceptance Scenarios**:

1. **Given** a token of 32 or more characters, with at least one letter and at least one digit,
   with entropy above 4.0 bits per character, that no other rule matched, **When** it passes the
   redaction step, **Then** it becomes `[REDACTED:high_entropy]`.
2. **Given** a file path (Windows or Unix) or a URL without credentials, where every part between
   `/`, `\` or `:` is a normal name, **When** it passes the redaction step, **Then** it stays
   unchanged, even when it is long.
3. **Given** a path or a URL with one random part that matches scenario 1 (for example
   `/api/keys/<random token>`), **When** it passes the redaction step, **Then** only that part
   becomes `[REDACTED:high_entropy]`; the rest of the path stays.
4. **Given** a git commit hash, another hexadecimal hash or a UUID, **When** it passes the
   redaction step, **Then** it stays unchanged.
5. **Given** a token shorter than 32 characters, a token without a digit or without a letter, or a
   token with entropy of 4.0 bits per character or less, **When** it passes the redaction step,
   **Then** it stays unchanged.

---

### User Story 4 - A new secret type is easy to add (Priority: P3)

The developer finds a new kind of secret in real sessions (for example, a Stripe key). The
developer adds one rule with its type name and its table tests. No caller of the redaction step
changes.

**Why this priority**: FR-21 requires an extensible set. The value comes later, when real data
shows new secret types.

**Independent Test**: Add a test-only rule. Check that the redaction step uses it, that the marker
shows its type name and that the count per type includes it.

**Acceptance Scenarios**:

1. **Given** a new rule with a unique type name, **When** the rule is added to the rule set,
   **Then** texts with matching secrets are masked with `[REDACTED:<new type>]` and no caller code
   changes.
2. **Given** a rule set where a type has no positive and negative test cases, **When** the tests
   run, **Then** the tests fail and name the type without tests.

---

### Edge Cases

- **Overlap of rules**: one string matches several rules (an Anthropic key also looks like an
  OpenAI key and has high entropy). The most specific rule wins: `anthropic_key` before
  `openai_key`, all named types before `high_entropy`. The secret is counted once.
- **Already masked text**: the redaction step runs on its own output. The output stays the same and
  the count is 0 (idempotent: running it twice gives the same result as once).
- **Markers in source text**: the text already holds the string `[REDACTED:...]`. The step does
  not count it and does not change it.
- **Secret glued to punctuation**: a secret in quotes, brackets, after the word `Bearer` or at the end of a
  sentence. The step masks only the secret and keeps the punctuation.
- **`#` inside a value**: `PASSWORD=abc#def123` is one value; the full value is masked. Only `#`
  after whitespace starts a comment (`PASSWORD=abc #comment`), as in dotenv files.
- **`@` inside a connection-string password**: `scheme://user:p@ss@host` has the password `p@ss`;
  the full password is masked, up to the last `@` before the host.
- **Line endings**: the text uses CRLF or LF. Both work; private key blocks with CRLF are masked in
  full (constitution X).
- **Non-ASCII text**: Russian and other Unicode text around a secret stays unchanged and valid.
- **Empty and very large input**: empty text gives empty output and count 0. A text of several
  megabytes is processed without failure.
- **Truncated private key**: a begin line without an end line. The step masks from the begin line
  to the end of the text, because a partial key is still a secret.
- **Telegram token versus time or numbers**: `12345678:` followed by a short word is not a token;
  only the full format matches.
- **env_secret with a non-secret value**: `PASSWORD=` (empty), `"max_tokens": 4096`,
  `"bypass": true`, `password: null` stay unchanged. A value that is already a marker stays
  unchanged. Placeholders such as `${API_KEY}` or `<your-token>` are masked like any other value.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The redaction step MUST take a text and return the masked text plus a result with
  the total number of replacements and the number per type.
- **FR-002**: The redaction step MUST replace each found secret with `[REDACTED:<type>]`, where
  `<type>` is the type name from the rule set. The only exception is `db_url` (FR-006).
- **FR-003**: The redaction step MUST support these types, with the formats from
  `docs/design/spec-collector-claude-code.md` §9: `anthropic_key`, `openai_key`, `github_token`,
  `gitlab_token`, `aws_key`, `telegram_token`, `jwt`, `private_key`, `env_secret`, `db_url`,
  `high_entropy`.
- **FR-004**: The `private_key` rule MUST replace the full block from the `BEGIN ... PRIVATE KEY`
  line to the matching `END ... PRIVATE KEY` line with one marker, for any key kind (RSA, EC,
  OPENSSH, plain) and for LF and CRLF line endings.
- **FR-005**: The `env_secret` rule MUST mask only the value when a name contains `SECRET`,
  `TOKEN`, `PASSWORD`, `PASS`, `API_KEY` or `PRIVATE` in any letter case (`-`, `_` and `.` in the
  name are ignored, so `api-key`, `Api.Key` and `apiKey` match `API_KEY`). It MUST cover these forms:
  - an assignment line `NAME=value` or `NAME: value`, with an optional `export` prefix and optional
    quotes;
  - a JSON or YAML key with a string or scalar value (`"password": "x"`, `password: x`);
  - a long CLI flag `--name value` or `--name=value`;
  - a URL query parameter `?name=value` or `&name=value`.
  The name, the quotes, the flag and other URL parameters MUST stay visible. Short flags (one
  dash, one letter, such as `-p`) MUST NOT be treated as secrets. HTTP headers are not a separate
  type in this feature. A value that is only a number, `true`, `false`, `null` (any letter case)
  or empty MUST stay visible and MUST NOT be counted.
- **FR-006**: The `db_url` rule MUST replace only the password part of `scheme://user:password@host`
  with `[REDACTED:password]`; the scheme, user, host, port, path and query MUST stay. The count
  MUST go to type `db_url`.
- **FR-007**: The `high_entropy` rule MUST mask a token of 32 or more characters that has at
  least one letter, at least one digit and Shannon entropy above 4.0 bits per character. A token is
  a run of letters, digits and `_ + ~ . -`; all other characters (whitespace, quotes, brackets,
  `/`, `\`, `:`, `=`, `?`, `&`, `#`, `@`, `,`, `;`, non-ASCII) end it. So a random part inside a
  path or a URL is masked alone. The rule MUST NOT mask normal file paths, URLs without
  credentials, hexadecimal hashes (including git commit hashes), UUIDs or strings already masked.
- **FR-008**: When rules overlap, the redaction step MUST apply named types before `high_entropy`,
  and a more specific named type before a more general one (`anthropic_key` before `openai_key`).
  Each secret MUST be counted exactly once.
- **FR-009**: The redaction step MUST be idempotent: redacting already redacted text MUST return
  the same text and a count of 0.
- **FR-010**: The redaction step MUST NOT change any character outside the masked secrets,
  including line endings and Unicode text.
- **FR-011**: The redaction step MUST be deterministic: the same input always gives the same output
  and the same counts. It MUST NOT use the network, files or an LLM.
- **FR-012**: The redaction step MUST be safe to call from many parallel workers at the same time.
- **FR-013**: The rule set MUST be extensible: a new type is one new rule with a unique type name;
  callers do not change. Type names MUST be unique and MUST use only lower-case letters, digits
  and `_`.
- **FR-014**: Every type in the rule set MUST have table tests with at least 3 positive cases
  (must be masked) and at least 3 negative cases (must stay). A test MUST fail when a type in the
  rule set has no such cases.
- **FR-015**: The redaction step MUST NOT write the found secrets anywhere: not to logs, not to
  errors, not to the result. The result holds only type names and counts.
- **FR-016**: All test secrets MUST be synthetic. Test data MUST NOT contain real credentials.

### Key Entities

- **Rule**: one secret type. Attributes: type name (for example `github_token`), the way to find
  the secret in text, the replacement marker, and the priority among other rules.
- **Rule set**: the ordered list of all rules. It is fixed in the code and shared by all callers.
- **Redaction result**: the masked text, the total number of replacements and the number of
  replacements per type name. The total goes to the `redactions` counter of a segment in the store
  (feature 004 writes it).

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On the control set with at least 3 synthetic secrets of every supported type, 0
  secrets remain in the output (supports intent SC-5).
- **SC-002**: On the control set of normal developer text without secrets (code, paths, commit
  hashes, UUIDs, logs, Russian and English prose; at least 200 lines), at most 1% of lines change.
- **SC-003**: Each supported type has at least 3 positive and 3 negative test cases, and all pass.
- **SC-004**: A text of 1 MB is redacted in under 1 second on the user's machine, so redaction does
  not delay new sessions (supports intent SC-2).
- **SC-005**: Line coverage of the redaction library is at least 80% (NFR-08).
- **SC-006**: A new secret type is added by changing only the rule set and its tests: 0 changes in
  callers.

## Assumptions

- The redaction step is a library inside the daemon, not a separate program or service. Callers
  are collectors (feature 004), the card generator (005), logs and exports (010).
- Connecting the library to the collector, to the store counter and to the logs is the work of the
  caller features. This feature delivers the library and its tests only.
- False positives (a normal string masked by mistake) are acceptable in small numbers; a missed
  secret is not. When in doubt, the rule masks.
- `high_entropy` uses only the string itself. "Commit hash in git context" from §9 is implemented
  as "hexadecimal strings are not masked": their entropy cannot be above 4.0 bits per character, so
  this rule is safe without context.
- UUIDs and similar identifiers with separators stay unmasked; they are not credentials.
- Rules are fixed in the code. A user configuration file for custom rules is out of scope for this
  feature.
- The replacement keeps no part of the secret (no prefix, no last characters, no hash).

## Traceability *(shod-speckit)*

- **Intent**: G-5, SC-5; constitution II, VI
- **PRD**: US-5; FR-20, FR-21; NFR-08 (coverage of `redact`); design `spec-collector-claude-code.md` §9
- **Deferred**: writing the counter to `segments.redactions` and redaction of collected text before
  storage → feature 004 (FR-30, §12 item 8); redaction before LLM calls → feature 005; redaction of
  log output (FR-15) → callers of the logger in features 004/005; redaction in Obsidian export
  (FR-80) → feature 010
