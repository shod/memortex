# Code Review: Phase 5

**Date**: 2026-11-28
**Feature**: specs/031-markdown-source
**Scope**: git diff 031-markdown-source...HEAD (branch `phase/5-031-markdown-source`, tasks T033–T038)
**Files reviewed**: 17
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: spec.md (US3, FR-022…FR-025, FR-029, FR-034, edge cases), tasks.md (Phase 5),
research.md (R6, R7, R16), data-model.md (markdown file, card), contracts/status-search-mcp.md,
constitution (II, IX), CLAUDE.md, AGENTS.md, the Phase 4 review. The full test suite was not run
(another run was in progress). The findings below were proven with throwaway code outside the
repository: a copy of the parser in a scratch module, and one test added to the package only through
`go test -overlay` (no file was written to the repository).

Decisions taken by the orchestrator are not reported as defects: `go.yaml.in/yaml/v3`; case-insensitive
tag dedupe, also against the LLM keywords; the `md_frontmatter` state derived from
`Store.FrontmatterErrors` on the first pass and on a pass that read, moved or dropped a file; the
`Frontmatter:` text block with sorted `key: value` lines. Their implementation was checked and is
correct, with the side effects listed below (I1, I2).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 3 | 0 |
| Correctness | 0 | 2 | 3 |
| Security | 2 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **2** | **6** | **5** |

## Must fix (CRITICAL)

### [CRITICAL] A frontmatter value under a secret-named key is stored in clear text

- **Category**: Security (constitution II, NON-NEGOTIABLE; FR-029; US3 scenario 5)
- **File**: `internal/collector/markdown/frontmatter.go:190`, `internal/collector/markdown/frontmatter.go:193`,
  `internal/collector/markdown/frontmatter.go:230`
- **Problem**: `maskValue` masks each string value alone. The `env_secret` rule of `internal/redact`
  (`internal/redact/envsecret.go`, form 2) needs the key: it masks `password: x` because the name holds
  `PASSWORD`. A bare value such as `hunter2pass` matches no rule (it is not a fixed token and its
  entropy is low). The body goes through `c.mask` as whole text, so the same line in the body is
  masked. The frontmatter value is not.
- **Failure scenario**: Proven with an overlay test on the real collector and `redact.Default()`. The
  file `creds.md` holds `password: hunter2pass` and `db_token: plainTok3n`, both in the frontmatter and
  in the body. Result:
  `meta_json` holds both values in clear text under `frontmatter`, while the segment holds
  `[REDACTED:env_secret]` for both lines. The clear value
  is in the database. `CardDetail` returns it, so MCP `get_card` sends it to an agent (another LLM),
  and the API `/cards/{id}` and CLI `memortex card` print it. `TestFrontmatterSyncSecretIsMasked`
  passes because it uses only a fixed-format token (`AKIA…`).
- **Recommendation**: Mask a value in its key context. For example, for a map entry with a string
  value, mask `key + ": " + value` and keep the masked value part; for a list under a secret-named key,
  mask each item with the same key. A cleaner way is a small `redact` API such as
  `RedactField(name, value string)` that applies the name rules of `env_secret` and then the normal
  rules. Add table tests (constitution II): `password`, `api_token`, `db_token`, `client_secret` at the
  top level, in a nested map and in a list; and negative cases (`status: active`, `tokens: 5`).
- **Resolution**: fixed before the phase merge. `maskField(key, value)` masks the line
  `<key>: <value>` and keeps the masked value part; when the line changes in any other way, the value
  becomes `[REDACTED]` (fail closed). List items use their parent key, nested maps the nearest key.
  `frontmatter_mask_test.go` covers top-level, nested and list secrets, a provider token under a
  neutral key, the title, a body comparison and the negative cases, with `redact.Default()`.

### [CRITICAL] A YAML alias bomb of a few hundred bytes makes the daemon run out of memory

- **Category**: Security (NFR-06, FR-030 "the daemon MUST NOT crash", constitution IX)
- **File**: `internal/collector/markdown/frontmatter.go:141`, `internal/collector/markdown/frontmatter.go:146`,
  `internal/collector/markdown/frontmatter.go:20`
- **Problem**: `nodeValue` expands every alias into a full copy of its target. The only limit is the
  depth (64). A "billion laughs" block needs only about 10 levels: each level is a list of 9 aliases
  of the level before it. `yaml.Unmarshal` into a `yaml.Node` does not expand aliases, so the alias
  ratio check of yaml.v3 (it exists only in the Go value decoder) never runs. The 64 KB limit does not
  help: the block is tiny. The comment on line 20 says the depth limit covers alias expansion; it does
  not cover the width.
- **Failure scenario**: Measured with a copy of `SplitFrontmatter`: 6 levels (296 bytes) take 0.3 s and
  121 MB of allocations; 7 levels (342 bytes) take 2.2 s, 1.1 GB of allocations and a 319 MB heap,
  and return no problem. Each level costs 9 times more, so 9 levels (about 430 bytes) need about 3
  minutes and about 90 GB. `maskValue` and `json.Marshal` then copy the tree again. A note with this
  block in any indexed folder (for example, a cloned team repository) makes the daemon crash with an
  out-of-memory error. The file is never stored, so the first full pass after the restart reads it
  again: a crash loop. At 7 levels the daemon survives but stores a meta_json of about 30 MB, which
  every `get_card` of that file decodes again.
- **Recommendation**: Give `nodeValue` a node budget: count every produced value (also through
  aliases) and return a `Problem` ("frontmatter is too large after alias expansion") above a fixed
  limit, for example 10,000 values. Alternatively, reject alias nodes in frontmatter. Add a test with
  a 10-level bomb below 1 KB that must return a problem in well under one second.
- **Resolution**: fixed before the phase merge. `nodeValue` has a node budget
  (`maxFrontmatterNodes = 10000`) that counts every produced value, also through aliases. Above it,
  the file gets a frontmatter `Problem` and is indexed as a body. The bomb test (9 levels, under 1 KB)
  asserts a problem in under 1 s and under 50 MB of allocations.

## Findings

### [WARNING] The error line is wrong for several yaml.v3 error kinds

- **Category**: Correctness (FR-025)
- **File**: `internal/collector/markdown/frontmatter.go:113`, `internal/collector/markdown/frontmatter.go:121`,
  `internal/collector/markdown/frontmatter.go:136`
- **Problem**: yaml.v3 prints a 0-based line for every *parser* error and a 1-based line for every
  *scanner* error. It prints the context mark (the start of the open collection) when that mark is not
  on line 0, else the problem mark, and it prints no line at all when both are on line 0. The code
  adds 1 only for messages with "did not find expected". Other parser errors (for example "found
  undefined tag handle") are one line too early. An error with no line falls back to block line 1, and
  the "did not find expected" rule then adds one more line. Errors from `nodeValue` (`unknown anchor`,
  `n.Decode` type errors) carry no line either.
- **Failure scenario**: Measured (block on file lines 2+; expected → reported):
  - `tags: [a, b}` on file line 2 → `3:1`, the closing `---` line, outside the block.
  - `key: [a` as the only line → `3:1` (the closing `---`).
  - `tags: [a, b` on line 2, then `title: x` → `3:1` (the next key, not the open list).
  - `b: !e!x y` on line 3 → `2:1`.
  - `b: *nope` (unknown anchor) on line 3 → `2:1`; `b: !!int abc` on line 3 → `2:1`.
  - a tab on line 4 inside a block map → `3:1`; a bad entry on line 6 of a block list → `4:1`.
  The broken first line `tags: [a, b` is a common mistake, and the warning then points at the closing
  line. The column is always 1, because yaml.v3 errors carry no column; the contract example shows
  `3:7`.
- **Recommendation**: Never report a line outside the block: clamp the result to
  `[2, last block line + 1]`. Treat every known parser message as 0-based ("did not find expected",
  "found undefined tag handle", "found duplicate %YAML directive", "found incompatible YAML document",
  "found duplicate %TAG directive"), not only the first one. Give `nodeValue` errors the line of the
  node (`n.Line`) for the alias and decode cases. Add a table test with the cases above. Write in the
  contract that the column is 1 when the parser gives none.

### [WARNING] A broken frontmatter is not logged, and the warning has no reason

- **Category**: Spec compliance (contracts/status-search-mcp.md lines 13 and 51, research R16)
- **File**: `internal/collector/markdown/frontmatter.go:219`, `internal/collector/markdown/frontmatter.go:282`,
  `internal/collector/markdown/collector.go:331`
- **Problem**: `Problem.Message` is computed and then dropped: `frontmatterMeta` keeps only
  `line:col`. `syncFile` writes no log line for a frontmatter problem. The warning row holds only the
  first file by path plus `(+N more)`. The contract shows
  `md_frontmatter: guides/setup.md:3:7: mapping values are not allowed here` and says "the log has one
  line per file"; R16 says "the full list goes to the log".
- **Failure scenario**: Three notes have broken frontmatter. `status` shows
  `md_frontmatter: a.md:3:1 (+2 more)`. The log has nothing, so the user cannot find the two other
  files or the reason, short of a SQL query on `meta_json`.
- **Recommendation**: Log one line per file (`level=WARN`, kind `md_frontmatter`, masked path, line,
  column, message). The message is parser text with quoted parts cut, so it holds no file text. Store
  the message next to the position (for example `frontmatter_error_message` in meta_json) and add it
  to the warning: `<path>:<line>:<col>: <message>`.

### [WARNING] A block that is not a key-value map drops its text from the index

- **Category**: Spec compliance (FR-025)
- **File**: `internal/collector/markdown/frontmatter.go:97`
- **Problem**: When the block parses as a scalar or a list, the function returns the body after the
  block, so the lines inside the block are not indexed. Markdown uses `---` as a thematic break too.
  Pandoc and most tools treat such a block as text when it is not a YAML map.
- **Failure scenario**: A note starts with a `---` rule, then the paragraph
  `We decided to move the queue to Postgres.`, then another `---` rule and more text. The paragraph is a
  valid YAML scalar, so the note gets an `md_frontmatter` warning, and the decision paragraph never
  reaches a segment or a card. Search does not find it.
- **Recommendation**: When the root is not a mapping, treat the file as a file without frontmatter:
  return a nil map, the whole file as the body, and no problem. Keep the current rule for invalid YAML
  (task T033). Add a test with a scalar block and a list block.

### [WARNING] Frontmatter tags on existing cards do not follow an edit of the tags

- **Category**: Correctness (FR-023)
- **File**: `internal/store/cardresult.go:75`, `internal/store/docs.go:160`
- **Problem**: The tags join the keywords only when `ApplyCardResult` writes a card. A frontmatter-only
  edit changes `meta_json` and the file hash, but the segment text and hash stay the same, so
  `ApplyDocUpdate` keeps the segments and their cards, and no card is written again. This is correct
  for the LLM budget (SC-008), but the keywords keep the old tags.
- **Failure scenario**: The user adds the tag `adr` to an indexed note. `get_card` shows
  `tags: …, adr` in the `Frontmatter:` block (it reads meta_json now), but the card keywords do not
  have `adr`, so a keyword search for `adr` does not find the card. A removed tag (for example
  `client-x`) stays in the keywords for ever.
- **Recommendation**: In `ApplyDocUpdate`, when the frontmatter tags change, rewrite the keywords of
  the cards of the kept segments in the same transaction: remove the old tags (case ignored) and add
  the new ones with `withFileTags`. The old tags are in the old meta_json, which the transaction can
  read before the update. Add a store test: edit the tags only, then check the keywords and that no
  segment became `pending`.

### [WARNING] A file with only frontmatter makes no card; the spec asks for one

- **Category**: Spec compliance (spec edge case, spec.md line 194)
- **File**: `internal/collector/markdown/collector.go:312`
- **Problem**: The spec says: "A file holds only frontmatter and no text: it makes a card from the
  frontmatter fields only, or no card if the frontmatter is also empty." Task T034 says "`only-fm.md`
  makes an item with no segment", and the code follows the task. An item without a segment never gets a
  card. The spec and the task conflict; CLAUDE.md says to stop and ask in that case.
- **Failure scenario**: A task note holds only `title`, `status`, `owner` and `next_action_date`. It has
  an item with meta_json, but no card, so `search`, `recent` and `get_card` never show it. Only feature
  033 (a direct meta_json query) can see it.
- **Recommendation**: Get a human decision. Either make one segment from the masked frontmatter lines
  (`key: value`, one LLM call) or a card without an LLM, or change the spec edge case to match T034.

### [WARNING] Test gaps around masking, bombs, error lines and edits

- **Category**: Test quality (AGENTS.md "Write tests in the same change"; constitution II and VI)
- **File**: `internal/collector/markdown/frontmatter_sync_test.go:157`,
  `internal/collector/markdown/frontmatter_test.go:74`, `internal/collector/markdown/testdata/frontmatter/tags-string.md:1`
- **Problem**: The tests miss the cases where the code is weak:
  - masking: only one fixed-format token in a top-level value. No secret-named key (CRITICAL 1), no
    secret in a nested map, a list or a key, no secret in the title;
  - no alias bomb and no alias cycle test (CRITICAL 2);
  - one error kind only (`[unclosed` on line 3), so the line math is not checked (W1);
  - `tags-string.md` (task T003) is used by no test; no test goes from raw `tags: a, b` in a file to
    the card keywords;
  - no test for a frontmatter-only edit (no new segment, new meta_json and title, warning cleared on
    a dirty pass), and none for a non-map block (W3).
- **Recommendation**: Add the cases above. Most are table rows in the existing tests.

### [INFO] The `md_frontmatter` warning of a source can stay after another source takes the file

- **Category**: Correctness
- **File**: `internal/collector/markdown/frontmatter.go:268`, `internal/collector/markdown/collector.go:183`
- **Problem**: When `broken.md` moves from source A to source B and B runs first, B finds the active
  row of A (`findVanished`) and moves it with `MoveDoc`. The next passes of A read, move and drop
  nothing, so `fmDirty` stays false and A never queries the store again.
- **Failure scenario**: `status` shows `md_frontmatter: broken.md:3:1` for A until the daemon restarts
  or another file of A changes.
- **Recommendation**: Run `syncFrontmatterWarning` on every `SyncFull` pass (one cheap indexed query
  every 120 s), and keep the dirty rule for watcher passes.

### [INFO] The `Frontmatter:` text block breaks on multi-line values and big numbers

- **Category**: Correctness
- **File**: `internal/mcpserver/format.go:264`, `internal/mcpserver/format.go:282`,
  `internal/store/cardresult.go:109`
- **Problem**: A block scalar (`description: |`) keeps its line ends, so one value prints as several
  lines, and a value line can look like a `Source:` line of the card text. `frontmatterOf` decodes
  meta_json without `UseNumber`, so every number is a `float64`: `fmt.Sprint` prints
  `budget: 1000000` as `1e+06`, and `12345678901234567890` loses digits in the text and in the JSON.
- **Recommendation**: Replace line ends in a text value (for example with `\n` or a space). Decode
  meta_json with `json.Decoder.UseNumber()` in `frontmatterOf`.

### [INFO] Frontmatter tags have no count or length limit, and number tags are dropped

- **Category**: Correctness
- **File**: `internal/store/cardresult.go:127`, `internal/store/cardresult.go:154`
- **Problem**: The carder caps the LLM keywords to 25 words of at most 40 characters
  (`internal/carder/validate.go:24`). Tags skip that check, so a block with 2,000 tags puts all of them
  into each card of the file. A YAML number in the list (`tags: [2024, q4]`) is not a string and is
  dropped without a word.
- **Recommendation**: Cap the tags (for example 25, at most 40 characters each) and turn numbers and
  booleans into text.

### [INFO] YAML key rules differ from normal yaml.v3 decoding

- **Category**: Maintainability
- **File**: `internal/collector/markdown/frontmatter.go:155`, `internal/collector/markdown/frontmatter.go:204`
- **Problem**: A duplicate key (`status: draft` then `status: done`) is accepted and the last value
  wins; yaml.v3 decoding into a map rejects it. A merge key (`<<: *base`) is stored as a literal key
  `<<`. Two keys that mask to the same text keep only one value. A file that is only `---` (a new note)
  gets an "is not closed" warning and a segment with the text `---`.
- **Recommendation**: Report a duplicate key as a problem with its line, resolve `<<` or reject it, and
  skip the warning for a file that has no line after the opening `---`.

### [INFO] `@spec` tags point at the wrong requirements

- **Category**: Maintainability
- **File**: `internal/collector/markdown/frontmatter.go:189`, `internal/collector/markdown/frontmatter.go:218`,
  `internal/collector/markdown/frontmatter.go:267`, `internal/store/docs.go:551`,
  `internal/store/cardresult.go:108`, `internal/apiproto/types.go:304`
- **Problem**: In this feature, FR-034 is "blank files make no card" and FR-022 is only "parse the
  block". Masking is FR-029, the warning is FR-025, the tags and the card field are FR-023, and the
  segment without the block is FR-024. The new tests have the same tags.
- **Recommendation**: Change the tags to the IDs above.

## Positives

- The block search is linear, accepts a BOM, `\r\n` line ends and both closers (`---`, `...`); the
  64 KB limit is checked before the YAML parse.
- Timestamps stay text: the check on the resolved `!!timestamp` tag comes before `Decode`, and
  `json_extract(meta_json, '$.frontmatter.next_action_date')` returns `2026-12-01` (tested).
- An alias cycle (`a: &x [1, *x]`) stops at the depth limit with a problem, with no hang (checked).
- The segment text holds only the masked body; the body is masked once before the split. An unclosed
  block keeps the whole file as the body, and the whole text goes through the redactor.
- Blank files keep FR-034: an empty or space-only file without a block makes no item and no error.
- The tags rule runs inside the `ApplyCardResult` transaction, after the "segment gone" check, and
  reads meta_json in the same transaction, so a concurrent edit gives the current tags. The rule
  applies to `kind = 'file'` items only and copies the cards.
- The warning state comes from the store, so it survives a restart and clears after a fix (tested);
  a failed pass keeps `fmDirty` and checks again on the next pass. The message holds only the masked
  path and the position.
- The card field follows the contract: `frontmatter` with `omitempty` in API, MCP and CLI JSON, only for
  file items; CLI `card` reuses `mcpserver.Card`, so all three surfaces get the same object.

REVIEW_RESULT: critical=2 warning=6 info=5 report=specs/031-markdown-source/reviews/phase-5-workflow-kit-review.md
