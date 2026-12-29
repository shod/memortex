# Code Review: Phase 2

**Date**: 2026-12-28
**Feature**: specs/043-codex-cli-provider
**Scope**: git diff 043-codex-cli-provider...HEAD (branch `phase/2-043-codex-cli-provider`, tasks T003…T006)
**Files reviewed**: 4
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 3 | 3 |
| Security | 0 | 1 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **5** | **7** |

## How the review was done

- The full diff and the four files were read, with `spec.md`, `research.md` (R4, R5, R7),
  `contracts/codex-command.md`, `data-model.md`, `tasks.md` and `internal/carder/cliproc.go`.
- `go test ./internal/carder/codexcli/ -count=1` passes.
- `internal/carder/schema/card.schema.json` is byte-equal to `docs/design/card.schema.json`.
- Probe tests ran through `go test -overlay` from a scratch folder. No project file was changed.
  Findings that a probe confirmed say "confirmed by a probe".
- Nothing calls the new functions yet. This is the plan of the phase (checkpoint in `tasks.md`), so
  the wiring checks of `memortex-review` apply to Phase 3 and give no finding here.

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] On Windows a parallel schema write breaks a reader of the schema file

- **Category**: Correctness
- **File**: `internal/carder/codexcli/schema.go:337`
- **Problem**: `writeAtomic` always renames the temp file over `path`, also when a parallel call
  wrote the file a moment before. On Windows the replace makes a parallel open of `path` fail with
  "The process cannot access the file because it is being used by another process". Confirmed by a
  probe: 64 goroutines call `schemaFile` with the same bytes and then read the file; `schemaFile`
  returns no error, but one `os.ReadFile` fails. In the provider the reader is the `codex` command
  of the first call. A second daemon call or `doctor --llm` (another process) can be the second
  writer. The window exists only for the first write of a schema, so the failure is rare, but it
  gives a failed card call with an unclear cause.
- **Recommendation**: Do not replace an existing file. Publish the temp file with an operation that
  fails when the target exists (for example `os.Link(temp, path)` and then remove the temp file),
  and treat "exists" as success. A mutex in the package is not enough: two processes can write.

### [WARNING] `schemaFile` accepts any existing path without a check of its content

- **Category**: Correctness
- **File**: `internal/carder/codexcli/schema.go:305`
- **Problem**: When `os.Stat` finds the path, the function returns it. Confirmed by a probe: an
  empty file with the schema name is returned with no error, and a folder with that name too.
  `writeAtomic` does not sync the file, so a power loss after the rename can leave an empty file.
  The LLM working folder is also the folder where the agent commands run. After that, each Codex
  call uses a bad schema file and fails, and the daemon does not repair the file.
  `TestSchemaFileExists` (`schema_test.go:423`) fixes this behavior with a `marker` file.
- **Recommendation**: Accept the existing file only when it is a regular file with the same
  content (or at least the same size). Otherwise write it again. The file is small, so a compare
  for each call costs little. Change the `marker` test to expect the repair.

### [WARNING] Short words classify unrelated messages as `auth` or as a limit

- **Category**: Correctness
- **File**: `internal/carder/codexcli/events.go:118`
- **Problem**: The checks at lines 118 and 120 match plain substrings. Confirmed by a probe:
  "model produced 14010 tokens" and "request id 7f4012ab" give kind `auth` (they hold `401`);
  "…the login page of demo-app" gives kind `auth`; "unexpected status 503, please try again in a
  few seconds" gives a `LimitError` and pauses the queue for 1 hour. For `auth` the real message is
  replaced by "sign in to Codex", so the user gets a wrong fix and cannot see the cause. The code
  follows the word table of research R7, so the table has the same problem.
- **Recommendation**: Match `401` as a separate word or as "status 401" / "401 unauthorized".
  Replace the bare `login` with phrases such as "codex login" or "please log in". Accept
  "try again in" as a limit only together with a limit word, or use a shorter retry for it.
  Add negative test rows for these messages and update the table in R7.

### [WARNING] The `provider` message can carry session text into status and logs (possible)

- **Category**: Security
- **File**: `internal/carder/codexcli/events.go:125`
- **Problem**: For kind `provider` the message of the event goes into `SafeMsg` after
  `carder.SafeText` (secret masking and a 500 character cut). Secrets are masked, and the test
  proves it. But the spec says in "Edge Cases" that the error text of the Codex command can hold
  parts of the input and that no message may hold session text (FR-014), and
  `contracts/codex-command.md:36` promises a message "without stdin, stdout or the answer text".
  The event message is stdout text. If Codex quotes a part of the prompt in an error, up to 500
  characters of session text reach `carder_state`, `status` and the log. Research R7 chose this
  rule on purpose (the same rule as for the stderr of `claude-cli`), so the code matches the
  design and conflicts with the spec text and the contract line.
- **Recommendation**: A human decision is necessary. Option 1: keep the rule and change the
  contract line and the edge case text to "secret-masked and cut". Option 2: return the message
  only when it matches a known safe shape (one line, no `<stdin>`, `<meta>` or `<content>` marker,
  shorter limit) and return `noDetailText` otherwise. Add a test with a message that quotes the
  input block.

### [WARNING] No test covers parallel calls of `schemaFile` or the rename fallback

- **Category**: Test quality
- **File**: `internal/carder/codexcli/schema_test.go:385`
- **Problem**: The branch at `schema.go:338-342` ("Windows refuses to replace a file that a
  parallel call wrote and holds") has no test, and no test calls `schemaFile` from two goroutines.
  The code can lose the whole fallback and all tests still pass. A parallel test finds the first
  finding of this report on Windows.
- **Recommendation**: Add a test that starts many goroutines with the same bytes; each one calls
  `schemaFile` and reads the file at once; expect no error, the right content and one file in the
  folder. Add a test that holds the target open and calls `writeAtomic`.

### [INFO] An event with a changed field type is dropped, also an error event (possible)

- **Category**: Correctness
- **File**: `internal/carder/codexcli/events.go:74`
- **Problem**: `json.Unmarshal` returns an error when one known field has another type, and the
  line is skipped. Confirmed by a probe: `{"type":"error","message":{"text":"boom"}}` and
  `{"type":"turn.failed","error":"plain text"}` give `failed = false`; a `turn.completed` line
  with a float or string token count gives 0 tokens. A later Codex version with such a change
  makes a failed call look like an empty answer, and 0 tokens give a cost estimate of 0 for the
  daily money limit.
- **Recommendation**: Keep the decoded event when the error is a `*json.UnmarshalTypeError`
  (the other fields are filled), or decode `type` first and mark `error` / `turn.failed` as failed
  in any case. Add fixtures for these shapes.

### [INFO] Optional keys below a recursive `$ref` are not found

- **Category**: Correctness
- **File**: `internal/carder/codexcli/schema.go:129`
- **Problem**: The loop guard stops at the second use of a definition, so the key set holds only
  the first level. Confirmed by a probe: with keys `a.next` and `a.v`, the answer
  `{"a":{"v":null,"next":{"v":null,"next":null}}}` keeps the nulls of the second level. The card
  schema has no recursion, and each request schema comes from the card schema
  (`internal/carder/profile.go:65`), so there is no effect today.
- **Recommendation**: Write the limit in the comment of `optionalKeys`, or return an error for a
  recursive schema.

### [INFO] A property name with "." or "[]" can collide with a path

- **Category**: Correctness
- **File**: `internal/carder/codexcli/schema.go:218`
- **Problem**: `joinPath` does not escape names. Confirmed by a probe: an optional root property
  named `a.b` makes `dropNulls` remove the null of the required property `b` of the object `a`.
  The card schema has no such name.
- **Recommendation**: Use a separator that a JSON name cannot produce after an escape (for example
  JSON Pointer escapes), or keep the key set as a tree.

### [INFO] Some schema keywords are not made strict

- **Category**: Spec compliance
- **File**: `internal/carder/codexcli/schema.go:149`
- **Problem**: `makeStrict` and `keyFinder` walk only `properties`, `items` and `$defs`. Confirmed
  by a probe: objects under `anyOf` and `definitions` keep their optional properties, a missing
  `additionalProperties: false` is not added, and an optional property with `const` gets
  `"type": ["string","null"]` but still cannot be null (`schema.go:192`). The card schema uses none
  of these, and the Codex command rejects such a schema with a clear error, so the failure is loud.
- **Recommendation**: No change is necessary for this feature. Name the supported keywords in the
  comment of `strictSchema`, so a later schema change does not expect more.

### [INFO] The limit test does not check which limit stopped the call

- **Category**: Test quality
- **File**: `internal/carder/codexcli/schema_test.go:355`
- **Problem**: Both cases only check `err != nil`. A wrong error (for example the depth error for
  the wide schema) passes. The depth check of `makeStrict` (`schema.go:146`) is reached only by a
  deep definition that no property uses, and no test has such an input.
- **Recommendation**: Check `errors.Is(err, errSchemaDepth)` and `errors.Is(err, errSchemaSize)`.
  Add a case with a deep schema inside an unused `$defs` entry.

### [INFO] `assertJSON` compares by value, so two promises of the code have no test

- **Category**: Test quality
- **File**: `internal/carder/codexcli/schema_test.go:58`
- **Problem**: `decodeJSON` reads numbers as `float64` and decodes escapes. So the tests pass when
  `UseNumber` (`schema.go:273`) or `SetEscapeHTML(false)` (`schema.go:290`) is removed. Also
  `TestStrictSchemaRefLoop` (`schema_test.go:330`) checks only that the output is JSON, not its
  content.
- **Recommendation**: Add one `dropNulls` row that compares the output text for an answer with
  the number `12345678901234567890` and the text `<a&b>`. Compare the output schema in the loop
  test.

### [INFO] `readEvents` has a line limit but no limit for the whole output

- **Category**: Performance
- **File**: `internal/carder/codexcli/events.go:67`
- **Problem**: The function takes the whole stdout as one slice. `maxLineSize` (16 MiB) limits one
  decoded line only. The caller of Phase 3 holds the full output in memory, so a broken command
  that prints without end can use all memory before the time limit.
- **Recommendation**: In T009 read stdout through a writer with a fixed total limit and add a test
  that fails without the limit (rule "a new limit has a test that fails when the caller does not
  use it").

## Positives

- The strict copy of the real card schema is correct: only `skip_reason` and
  `cards[].project_hint` are added to `required`, both are already nullable, and
  `TestStrictSchemaCardSchema` builds the expected value from the embedded schema, so it follows
  a later schema change.
- The key paths follow the answer, not the schema. The test "same key is required in one object
  and optional in another" proves that a required null stays.
- The search has a depth limit, a node limit and a ref loop guard; the "too many nodes" input
  really needs the node limit (the loop guard alone does not bound it).
- `strictSchema` returns the original bytes on each error, and its output is deterministic
  (sorted additions, sorted map keys), so the file name from the hash is stable.
- `dropNulls` changes the text only when it removes a key, and it rejects trailing text after the
  JSON value.
- Limit, `auth` and `schema` errors return fixed texts; `LimitError` holds no provider text; the
  test "masks a secret at the cut" fails when the cut runs before the masking.
- Each fixture of T002 has a test, tests use a short temp folder, start no external program and
  use no port.
- Tests were committed before the implementation (T003 → T004, T005 → T006).

REVIEW_RESULT: critical=0 warning=5 info=7 report=specs/043-codex-cli-provider/reviews/phase-2-workflow-kit-review.md
