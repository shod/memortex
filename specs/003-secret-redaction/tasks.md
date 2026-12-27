---

description: "Task list for feature 003 Secret Redaction"
---

# Tasks: Secret Redaction

**Input**: Design documents from `specs/003-secret-redaction/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/redact-api.md

**Tests**: Required. Constitution II and VI make redaction test-first, with positive and negative
table cases for every type. Write each test task first and make sure it fails before the
implementation task. When a test task needs exported API that does not exist yet, add a compiling
stub in the same task (bodies return zero values), so the pre-commit lint passes with red tests.

**Secret scanner rule (research R9)**: Never write a synthetic secret, or an expected output like
`user:[REDACTED:password]@host`, as one string literal in a Go or Markdown file. Build it at run
time from parts (`"sk-" + "ant-" + ...`) or with the seeded generator from T002. `betterleaks` runs
in the pre-commit hook and in CI. A scanner exception needs a human decision (AGENTS.md).

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US4)

## Path Conventions

- Package: `internal/redact/` (leaf component, already in `.go-arch-lint.yml`)
- Tests: `internal/redact/*_test.go` (package `redact_test`; `*_internal_test.go` for unexported
  helpers)
- Fixtures: `internal/redact/testdata/`

---

## Phase 1: Setup

**Purpose**: Package skeleton and shared test helpers

- [x] T001 Create `internal/redact/doc.go`: package comment with the marker format `[REDACTED:<name>]` (`<name>` matches `^[a-z0-9_]+$`), "no I/O, no logging, safe for concurrent use", and links to `specs/003-secret-redaction/contracts/redact-api.md` and `docs/design/spec-collector-claude-code.md` §9
- [x] T002 Create test helpers in `internal/redact/cases_test.go` (package `redact_test`): type `posCase{in, want string; types map[string]int}`, type `typeCases{pos []posCase; neg []string}`, a package map `cases map[string]typeCases` with `register(typeName string, c typeCases)` (called from `init()` in later case files), `token(seed uint64, n int, alphabet string) string` built on `math/rand/v2` `rand.NewChaCha8` with a fixed seed, and `marker(name string) string` that returns `"[REDACTED:" + name + "]"`; add a generic table runner `runTypeCases(t, typeName)` that checks `Result.Text`, `Result.ByType` and `Result.Total` for positive cases and "text unchanged, Total 0" for negative cases (research R9, R10)

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: The redaction engine without built-in rules: types, rule validation, span selection,
marker protection. All stories need it.

**⚠️ CRITICAL**: No user story work starts before this phase is complete.

- [x] T003 Write tests `internal/redact/redact_test.go` for the engine, using only test-only rules built with `redact.RegexpRule` and `redact.New`, and add a compiling stub `internal/redact/redact.go` with the exact API from `contracts/redact-api.md` (`Result`, `Rule`, `RegexpRule`, `Redactor`, `New`, `Default`, `(*Redactor).Redact`, `(*Redactor).Types`, `Redact`). Cover:
  - C7: `New` returns an error for an empty name, a name that does not match `^[a-z0-9_]+$`, a duplicate name, a marker that is not empty and does not match `^[a-z0-9_]+$`, and a nil `Find`.
  - C1: each match becomes `[REDACTED:<Marker or Name>]`; `ByType` counts by `Name`, also when `Marker` differs.
  - C3: an overlap between two rules goes to the earlier rule; within one rule, the earlier start wins, then the longer span; each secret counts once; `Total == sum(ByType)`.
  - C8: spans out of range, or with `start >= end`, are ignored without a panic.
  - C4 and FR-009: an existing `[REDACTED:x]` in the input stays and is not counted; `Redact(Redact(x).Text)` returns the same text and `Total == 0`.
  - C2 and FR-010: CRLF, Russian text, emoji and invalid UTF-8 bytes outside spans stay byte for byte.
  - C9: empty input → `Text ""`, `Total 0`, `ByType nil`; no match → `ByType nil`.
  - C5 and FR-012: the same input gives the same result 100 times; 16 goroutines call `Redact` at the same time with the same `Redactor` and get equal results.
- [x] T004 Implement `internal/redact/redact.go` until T003 passes: `New` validation; `Redact` collects spans from all rules on the original text, adds protected spans for `\[REDACTED:[a-z0-9_]+\]` (priority above all rules, not counted), sorts by priority, start, then length (longer first), accepts spans that do not overlap, and builds the output in one left-to-right pass; `ByType` is nil when `Total == 0` (research R2, R3, R4 rule 0; data-model.md Span, Result)
- [x] T005 Create `internal/redact/rules.go`: `RegexpRule(name string, re *regexp.Regexp, group int) Rule` (returns the byte span of capture group `group` for every match; restarts the search one byte after the end of the group, so adjacent secrets that share a boundary character are all found, research R5 note); `Default()` built once with `sync.OnceValue` from an ordered `builtinRules()` list that is empty for now; package `Redact(text)` calls `Default().Redact(text)`; add a test in `internal/redact/rules_test.go` for `RegexpRule` with two adjacent matches split by one comma

**Checkpoint**: The engine works with test-only rules. The built-in rule list is empty.

---

## Phase 3: User Story 1 - Known secrets are masked before storage (Priority: P1) 🎯 MVP

**Goal**: The 8 fixed-format types are masked with their type marker; text around them stays.

**Independent Test**: `mise exec -- go test ./internal/redact/ -run 'TestFixed' -count=1` — the
table rows for `private_key`, `jwt`, `anthropic_key`, `openai_key`, `github_token`, `gitlab_token`,
`aws_key` and `telegram_token` pass.

### Tests for User Story 1

- [x] T006 [US1] Write table cases in `internal/redact/cases_fixed_test.go` (an `init()` that calls `register` for each of the 8 types, plus `TestFixed` that runs `runTypeCases` for each type). Each type gets at least 3 positive and 3 negative cases, built at run time (research R9). Cover:
  - The patterns from research R5: secrets in quotes, in brackets, after the word `Bearer`, and at the end of a sentence.
  - `aws_key`: exactly 16 characters after `AKIA`; 15 or 17 characters do not match.
  - `telegram_token`: exactly 35 characters after the colon; `12345678:word` does not match.
  - `private_key`: RSA, EC, OPENSSH and plain `PRIVATE KEY` blocks with LF and with CRLF. A truncated block (no END line) is masked to the end of the text. A `PUBLIC KEY` block stays.
  - Overlap (FR-008): an `sk-ant-…` key counts as `anthropic_key` only, never as `openai_key`.
  - US1 scenario 2: one text with 4 different types gives the correct `ByType` and `Total`.

### Implementation for User Story 1

- [x] T007 [US1] Implement `internal/redact/fixed.go` with the 8 patterns from research R5 (each built with `RegexpRule`, secret = group 1) and add them to `builtinRules()` in `internal/redact/rules.go` in priority order: `private_key`, `jwt`, `anthropic_key`, `openai_key`, `github_token`, `gitlab_token`, `aws_key`, `telegram_token` (research R4); make T006 pass

**Checkpoint**: US1 is complete. Feature 004 can already use `redact.Redact` for the most frequent
secret types.

---

## Phase 4: User Story 2 - Secrets in configuration lines and connection strings (Priority: P1)

**Goal**: `env_secret` masks values next to secret names in 4 forms; `db_url` masks only the
password of `scheme://user:password@host`.

**Independent Test**: `mise exec -- go test ./internal/redact/ -run 'TestEnvSecret|TestDBURL' -count=1`.

### Tests for User Story 2

- [x] T008 [P] [US2] Write table cases in `internal/redact/cases_dburl_test.go` (`register("db_url", ...)` plus `TestDBURL`), built from parts (research R9):
  - Positive: `postgres`, `mysql`, `redis` and `amqp` URLs with a port, a path and a query. Expected output is `scheme://user:` + `marker("password")` + `@host...`, and `ByType` is `{"db_url": 1}`.
  - Positive: a password with a raw `@` (`user:p@ss@host`): the full password `p@ss` is masked, and no part of it stays (research R7).
  - Negative: `https://user@host`, `https://host/path`, `user:@host` (empty password), and an already masked password.
  - All characters outside the password stay (FR-006).
- [x] T009 [P] [US2] Write table cases in `internal/redact/cases_env_test.go` (`register("env_secret", ...)` plus `TestEnvSecret`). Each value becomes `[REDACTED:env_secret]`, and the name, the quotes, the `export` prefix, the flag and the other query parameters stay. Cover the 4 forms from research R6:
  - (1) `DB_PASSWORD=x`, `export API_KEY="x"`, `SECRET='x'`, inline `TOKEN=x cmd`.
  - `#` in values (research R6): `PASSWORD=abc#def123` masks `abc#def123` in full; a value followed by a space and `# old` is masked up to the space, and the comment `# old` stays; YAML `password: abc#def` masks `abc#def`. After redaction, no part of the value stays.
  - (2) `GITHUB_TOKEN: x` and YAML `password: x` (an unquoted value runs to the end of the line, with an optional `# comment`).
  - (3) JSON `"password": "x"` and `"apiKey": "x"`.
  - (4) `--password x`, `--api-key=x` and `?token=x&page=2`.
  - Name normalization: `api-key`, `Api.Key`, `apiKey`, `client_secret`.
  - Negative cases:
    - `PORT=8080` and `LOG_LEVEL=debug`.
    - `"max_tokens": 4096`, `"bypass": true`, `password: null`, `PASSWORD=` (clarification Q2).
    - `mkdir -p dir` and `claude -p "prompt"`.
    - The prose line `Token: we need to fix it`.
    - A value that is already a marker.
  - A placeholder `${API_KEY}` is masked (positive).
  - Overlap: `ANTHROPIC_API_KEY=sk-ant-…` counts as `anthropic_key` and not as `env_secret` (needs US1 rules; FR-008).

### Implementation for User Story 2

- [x] T010 [US2] Implement `internal/redact/dburl.go` with the pattern from research R7 (`Name` `db_url`, `Marker` `password`, secret = greedy group 1 up to the last `@` before the host) and add it to `builtinRules()` after `telegram_token`; make T008 pass
- [x] T011 [US2] Implement `internal/redact/envsecret.go` (research R6). Make T009 pass.
  - The rule is one `Rule` named `env_secret`. Its `Find` runs the 4 regexps.
  - A match counts only when the normalized name contains `SECRET`, `TOKEN`, `PASSWORD`, `PASS`, `APIKEY` or `PRIVATE`. To normalize, make the name upper-case and remove `_`, `-` and `.`.
  - An unquoted value runs to the next whitespace; `#` starts a comment only after whitespace.
  - Skip a value that is empty, a number (`^-?[0-9]+(\.[0-9]+)?$`), `true`, `false` or `null` (any case), or that starts with `[REDACTED:`.
  - For a quoted value, return the span inside the quotes.
  - Add the rule to `builtinRules()` after `db_url`.

**Checkpoint**: US1 and US2 work together. `.env` files, configs and commands are safe.

---

## Phase 5: User Story 3 - Unknown random-looking secrets are caught by entropy (Priority: P2)

**Goal**: `high_entropy` masks long random tokens. It does not mask paths, URLs, hashes, UUIDs or
long identifiers. The false-positive rate on normal text is 1% or less.

**Independent Test**: `mise exec -- go test ./internal/redact/ -run 'TestHighEntropy|TestCleanCorpus|TestShannon' -v -count=1`.

### Tests for User Story 3

- [x] T012 [P] [US3] Create `internal/redact/testdata/clean_corpus.txt` with at least 200 lines of normal developer text and no secrets. Include:
  - Go code; Windows paths with spaces (`C:\Users\...\AppData\Local\memortex\memortex.db`); Unix paths; URLs with long paths and queries.
  - `git log` output with 40-character hashes; SHA-256 checksums; UUIDs; long Go identifiers without digits.
  - Russian and English prose; JSON with `"max_tokens": 4096`; `mise`/`go` commands; log lines.
  - The file must pass `typos` and `betterleaks` without config changes; rewrite a line if a tool flags it.
- [x] T013 [P] [US3] Write `internal/redact/entropy_internal_test.go` (package `redact`) for the unexported `shannon(s string) float64` and `isCandidate(tok string) bool`. Add a stub of both in `internal/redact/entropy.go` if they do not exist. Cover:
  - `shannon("")` = 0 and `shannon("aaaa")` = 0.
  - `shannon` of the 16 hex digits = 4.0 (tolerance 1e-9).
  - `isCandidate` is false for a UUID, for a token without a digit, for a token without a letter, and for a token of 31 bytes after the trim of `.`, `-`, `_` at both ends (research R8 steps 2–4).
- [x] T014 [P] [US3] Write table cases in `internal/redact/cases_entropy_test.go` (`register("high_entropy", ...)` plus `TestHighEntropy`), with tokens from the seeded `token(...)` helper. Cover:
  - Positive: a 40-character base62 token alone, in quotes, as a path segment `/api/keys/<token>`, and as a URL query value without a secret name (`?sig=<token>`).
  - Negative: a 40-character git hash, a 64-character SHA-256, a UUID, a Windows path, a long URL, a 44-character identifier without digits, a 31-character random token, and a 40-character low-entropy token (`ab12` repeated).
- [x] T015 [US3] Write `internal/redact/corpus_test.go` `TestCleanCorpus`. It reads `testdata/clean_corpus.txt` with CRLF and LF support. It redacts each line and fails when more than 1% of lines change (SC-002). It logs the rate and, for each changed line, the line number and the types (not the line text).

### Implementation for User Story 3

- [x] T016 [US3] Implement `internal/redact/entropy.go` (research R8). Make T013–T015 pass.
  - Write `shannon` over bytes.
  - Write the candidate token scan: maximal runs of `[A-Za-z0-9_+~.-]` with 32 bytes or more.
  - Trim `.`, `-` and `_` at both ends, then check the length again.
  - Require at least one letter and one digit. Exclude UUIDs. Require entropy `> 4.0`.
  - Add the `high_entropy` rule last in `builtinRules()`.
  - If `TestCleanCorpus` fails, change only `clean_corpus.txt` lines that are really secrets. Never relax the threshold without a spec change.

**Checkpoint**: All 11 built-in types work.

---

## Phase 6: User Story 4 - A new secret type is easy to add (Priority: P3)

**Goal**: A new type is one rule plus its cases; a type without cases breaks the tests.

**Independent Test**: `mise exec -- go test ./internal/redact/ -run 'TestExtend|TestTypeCoverage' -v -count=1`.

### Tests for User Story 4

- [x] T017 [P] [US4] Write `internal/redact/extend_test.go` `TestExtend` (SC-006): build `redact.New(redact.RegexpRule("test_token", regexp.MustCompile(...), 1))`; check that a matching text gets `[REDACTED:test_token]`, `ByType{"test_token": 1}`, and that `Types()` returns `["test_token"]`; a second redactor built with the same name twice returns an error
- [x] T018 [US4] Add the meta test to `internal/redact/cases_test.go` (research R10, FR-014).
  - Write a pure helper `coverageProblems(types []string, cases map[string]typeCases) []string`. It returns one message for each type with fewer than 3 positive or 3 negative cases, and one message for each case-map type that is not in `types`.
  - Write `TestTypeCoverage`. It calls the helper with `redact.Default().Types()` and fails on each message.
  - Write `TestCoverageProblems`. It checks the helper itself with a fake type list and a fake case map. This proves that a type without cases is reported (US4 scenario 2).

### Implementation for User Story 4

- [x] T019 [US4] Add a section "Add a secret type" to `internal/redact/doc.go`, written as numbered steps:
  1. Write the cases file with `register`.
  2. Add the rule to `builtinRules()` at the right priority.
  3. Use `RegexpRule`, or a custom `Find` for checks after the match.
  4. Run the tests.

  Callers do not change.

**Checkpoint**: All user stories are complete.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [x] T020 [P] Write `internal/redact/order_test.go` `TestDefaultOrder`: `redact.Default().Types()` equals exactly `private_key, jwt, anthropic_key, openai_key, github_token, gitlab_token, aws_key, telegram_token, db_url, env_secret, high_entropy` (research R4), and two `Default()` calls return the same pointer
- [x] T021 [P] Write `internal/redact/perf_test.go` (research R11, SC-004).
  - Add a generator of 1 MB mixed text: code, prose, paths, and about 1% lines with secrets built from parts.
  - Add `BenchmarkRedact1MB`.
  - Add `TestRedact1MBUnderOneSecond`. It calls `t.Skip` when `os.Getenv("CI") != ""`, the same pattern as commit b57c960.
- [x] T022 [P] Write `internal/redact/fuzz_test.go` `FuzzRedact`. Seeds: empty text, CRLF text, invalid UTF-8, nested markers. Properties:
  - no panic;
  - `Redact(out.Text).Total == 0` and the text is unchanged (FR-009);
  - `Total == sum(ByType)`.

  `go test` runs only the seed corpus, so CI time stays short.
- [x] T023 [P] Write `internal/redact/guard_test.go` `TestNoIOImports` (research R12a, FR-011, FR-015): parse every non-test `.go` file in `internal/redact/` with `go/parser`; fail when a file imports `os`, `os/exec`, `io/fs`, `log`, `log/slog`, `net` or `net/...`, or calls `fmt.Print*` or `fmt.Fprint*`; also check that each error from `redact.New` with a bad rule contains only the rule name and the reason
- [x] T024 Check coverage with `mise exec -- go test ./internal/redact/ -cover`. It must be 80.0% or more (SC-005, NFR-08). Add cases for uncovered branches if it is lower.
- [x] T025 [P] Update `docs/design/architecture.md` "State": feature 003 `internal/redact` is ready. Callers connect it in 004, 005 and 010. Logger redaction is open (research R12).
- [x] T026 Run quickstart.md scenarios 1–5. Record the results (rates, timings, coverage) in a new "Results" section in `specs/003-secret-redaction/quickstart.md`.
- [x] T027 Run `graphify update .` and `mise run check`. Fix every finding.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories.
- **US1 (Phase 3)**: depends on Foundational. MVP.
- **US2 (Phase 4)**: depends on Foundational. The overlap case `ANTHROPIC_API_KEY=sk-ant-…` in
  T009 also needs US1 (T007).
- **US3 (Phase 5)**: depends on Foundational. The corpus test (T015) is most useful after US1 and
  US2, because it measures all rules together.
- **US4 (Phase 6)**: T017 depends only on Foundational; T018 needs the case files of US1–US3.
- **Polish (Phase 7)**: depends on all stories.

### Within Each Story

- Tests first, and they fail; then implementation.
- Each new rule goes into `builtinRules()` at its R4 position, never at the end by default.

### Parallel Opportunities

- T008 and T009 (US2 tests) are in different files.
- T012, T013 and T014 (US3 fixtures and tests) are in different files.
- T017 can run any time after Phase 2.
- T020, T021, T022, T023 and T025 in Polish.
- Note: T007, T010, T011 and T016 all edit `builtinRules()` in `rules.go`. Run them one after
  another.

## Parallel Example: User Story 3

```text
Task: "T012 testdata/clean_corpus.txt (≥ 200 clean lines)"
Task: "T013 entropy_internal_test.go (shannon, isCandidate)"
Task: "T014 cases_entropy_test.go (positive and negative tokens)"
```

## Implementation Strategy

### MVP First

1. Phase 1 Setup, Phase 2 Foundational.
2. Phase 3 (US1): the fixed-format types work.
3. Stop and check with `go test ./internal/redact/ -run TestFixed`.

### Incremental Delivery

1. US2: `.env`, configs, CLI flags, URL queries and connection strings.
2. US3: the entropy safety net and the clean-text false-positive check.
3. US4: the coverage meta test and the "add a type" guide.
4. Polish: order test, performance, fuzz, coverage, docs.
