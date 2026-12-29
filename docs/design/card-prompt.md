# Second-brain card: format v1

A document for the AI agent that writes the daemon. It describes:

1. what the daemon sends to the model as input;
2. the system prompt of the card model;
3. the JSON answer (schema: `card.schema.json`);
4. how the answer maps to the `schema.sql` tables;
5. an example.

The prompt is in English. The records are mostly Russian, so the prompt keeps a few Russian
examples and tells the model to write `title`, `summary` and `questions` in the language of the
record, and `keywords` in Russian and English. The cards are searched with BM25, so this
language behavior must stay the same.

---

## 1. Model input

The daemon builds one user message from a header and the body of the record (`items`).

```text
<meta>
source: claude_code            # sources.kind
kind: session                  # items.kind
date: 2026-11-01T14:20:00Z     # items.occurred_at
project: tripbot               # projects.slug, if the daemon already found it (by path/repo), else "unknown"
known_projects: scribe, lumen, tripbot, terra, grove, apex   # slug + aliases, so the model can choose project_hint
title: Fix webhook timeout     # items.title, if present
</meta>
<content>
...record text, secrets already replaced with [REDACTED:api_key] and similar...
</content>
```

The header also has the batch fields:

```text
mode: dialog                   # dialog | run | doc - by the "heaviest" segment of the batch
segments: 3                    # how many segments are in the batch
previous_card: TripBOT webhook timeout…   # title + summary of the last card of this record, if any
```

### Preprocessing (done by the daemon, not by the model)

- **The model sees a batch of segments, not the whole record** (table `segments`). A session is cut at user messages. Short neighbor segments are joined into a batch up to `llm.max_card_chars` (12,000 characters). The cutting and compression rules are in `spec-collector-claude-code.md`.
- **dialog**: user messages and assistant text. Tool calls are one line each. Tool outputs are dropped, except the tails of errors.
- **run** (a long autonomous agent run): a digest instead of steps: the task, the plan/todo at the start and at the end, commits, a summary of changed files, errors with the number of attempts, the final message of the agent.
- **doc** (email, issue, page): subject/title, author, body without quotes and signatures.
- **Secret masking** happens before the write to `segments`, so the model never sees secrets.

---

## 2. System prompt

```text
You are the archivist of a developer's personal knowledge base. From one record (an AI agent
session, an email, an issue, a note) you make search cards. Another AI agent will later search
the cards with BM25 full-text search, with no vectors and no understanding of meaning.
So the most important thing is the right words in the card.

Return ONLY JSON that matches the schema, with no markdown and no explanations.

WHEN TO SKIP (skip=true, cards=[]):
- greetings, connection tests, empty or interrupted sessions;
- newsletters, notifications, ads, automatic emails without decisions;
- a record with no decision, no fact, no task, no error and no useful instruction.

HOW MANY CARDS:
- one topic, one card; if the batch has several independent topics, make up to 5 cards;
- do not split one task into steps;
- if the batch continues the topic of previous_card and adds no new decision or fact,
  return skip=true, not a duplicate.

RUN MODE (mode: run - the agent worked alone for a long time, for example it generated code
from a specification):
- exactly one card with card_type="run": what the task was (spec/ticket), how it ended
  (done / partly / failed), how many commits and files, what stays open;
- plus up to 3 separate cards ONLY for significant things: an error that took >=3 attempts
  to fix (error_fix), a decision that goes around the specification or plan (decision),
  a blocker that was found (task);
- routine steps (created a file, ran tests, tests passed) do NOT go into cards -
  they are in git and tasks.md;
- importance for run: 2 if the work is finished or there are decisions; 1 if it is routine.

FIELDS:
- card_type:
  decision  - a decision was made / an option was chosen (and why);
  error_fix - there was an error and a fix was found;
  howto     - how to do something (a recipe, a command, a setting);
  task      - something to do / an open task;
  idea      - an idea, a hypothesis, a plan without a decision;
  person    - information about a person and agreements with them;
  run       - the result of an autonomous agent run (only in run mode);
  note      - anything else that is useful.
- title: specific, up to 90 characters. Bad: «Обсуждение бота». Good: «Таймаут вебхука TripBOT: увеличили до 30 с».
- summary: 2-4 sentences - what happened, what was decided, how it ended. No filler.
- keywords: 8-20 words and short phrases. You MUST include:
  * Russian words in 2-3 forms (ошибка, ошибки, ошибок; бот, бота, ботом), because the
    search cannot handle word inflection;
  * English terms and their Russian variants (webhook, вебхук; деплой, deploy);
  * names of technologies, libraries, services, files and commands exactly as in the original;
  * the project name.
- questions: 2-6 questions that a person or an agent would ask to find this card, in their
  own words («почему падал бот на вебхуке?», «как настроен таймаут в tripbot?»).
- atoms: verbatim facts that must not be lost - the decision, the error text, the fix,
  a command, a setting value, a link, a todo. Copy them VERBATIM from the record, do not
  retell them. Leave [REDACTED:...] placeholders as they are. Never restore secrets.
- entities: technologies, people, topics, organizations, files. name is lower case and
  normalized («postgresql», not «Postgres DB»); for people, as written in the text.
- importance:
  3 - an architecture decision, the cause of a serious error, an agreement with a person,
      a fact about the user (preferences, goals);
  2 - a working solution or a recipe that the user will probably need again;
  1 - a small thing, context.
- project_hint: a slug from known_projects if the record is clearly about that project;
  otherwise null.

LANGUAGE: summary, title and questions are in the language of the record (usually Russian).
Do not translate them into English because these instructions are in English: if the
record is in Russian, write them in Russian. Keywords are Russian + English.
Do not invent anything: if the record has no reason or result, do not write them.
```

---

## Profile block

A profile of the [settings bundle](settings-bundle.md) (feature 032) adds one block to the system
prompt of a batch. The base prompt of section 2 stays the same, byte for byte. The profile
`default` adds nothing.

The system prompt of a bundle profile is `SystemPrompt`, then an empty line, then this block:

```text
PROFILE meeting-notes v3 (from the settings bundle; it adds rules to the text above):
<redacted instructions>

ALLOWED card_type VALUES (use only these):
- decision - a decision was made / an option was chosen (and why)
- task - something to do / an open task
- incident - <redacted description from card-types/incident.yaml>
```

- The header line has the profile id and `v` plus the `profile_version`.
- The instructions go through `pkg/redact` before they enter the prompt.
- Each type line is `- <id> - <description>`. The list order is the order of `card_types` in the
  profile file.
- A built-in type uses its description from section 2. A layer can declare the same id with its
  own description, and then that text is used.
- In run mode the schema enum and `Validate` also allow `run`; the block text does not list it.
- The schema is `card.schema.json` with `$defs.card.properties.card_type.enum` replaced by the
  allowed list. All other parts stay the same.
- `Validate` rejects a card whose `card_type` is not in the allowed list. The error text names
  the type and the list, so the retry prompt can fix it.
- Each card and each `llm_calls` row records `profile_id` and `profile_version` next to `model`
  and `prompt_version`. The reuse of an old answer needs the same profile id and version.

Only a markdown segment whose path matches a rule gets a bundle profile. Every other batch uses
`default`.

---

## 3. Model answer

JSON that matches `card.schema.json`:

```json
{
  "skip": false,
  "skip_reason": null,
  "cards": [
    {
      "card_type": "error_fix",
      "title": "...",
      "summary": "...",
      "keywords": ["..."],
      "questions": ["..."],
      "atoms": [{ "type": "fix", "text": "..." }],
      "entities": [{ "kind": "tech", "name": "..." }],
      "importance": 2,
      "project_hint": "tripbot"
    }
  ]
}
```

### How to call

- **Through Claude Code (`claude -p`)** (`claude-cli`): works on a subscription, with no separate key. The daemon runs the `claude` command from `PATH`:

  ```text
  claude -p --output-format json --model <llm.model> --system-prompt <prompt> --json-schema <schema>
         --tools "" --no-session-persistence --setting-sources "" --strict-mcp-config --disable-slash-commands
  ```

  - The input goes through stdin. The working folder is a separate LLM folder in the data directory, and it is in `exclude_cwd`. The time limit is `llm.timeout_s`.
  - The daemon uses `--system-prompt`, not `--append-system-prompt`, so the large Claude Code system prompt stays out of the request.
  - The flags remove tools, MCP servers, user settings, hooks, slash commands and the session file. Claude Code writes no transcript, so the collector does not index the daemon's own calls.
  - The answer is JSON. If `--json-schema` is set, the answer is in the `structured_output` field, otherwise in the `result` field. Cost and tokens: `total_cost_usd`, `usage.input_tokens`, `usage.output_tokens`.
  - `is_error: true` with text about the subscription limit is a limit, not an answer error. If the reset time is not found, the pause is 1 hour.
- **Through the API (Haiku or another cheap model)** (`anthropic-api`): structured output with the `card.schema.json` schema, in the `output_config.format` field of type `json_schema`. Tool use is not needed.
  - SDK: `github.com/anthropics/anthropic-sdk-go/v2`, method `Messages.New`, `max_tokens` 4096, `output_config.effort` = `low`.
  - The model is `llm.model`. The alias `haiku` becomes `claude-haiku-5-5`. Other values go as they are.
  - The key comes only from the `ANTHROPIC_API_KEY` variable, in the `X-Api-Key` header. The key is never written anywhere.
  - A 429 or 529 answer is a limit: pause until `Retry-After` (1 hour if there is no header). The SDK does not retry 429 by itself.
  - The API does not return the price. The cost is computed from the tokens and the settings `llm.price_in_usd_per_mtok` and `llm.price_out_usd_per_mtok`.
- **Through Codex (`codex exec`)** (`codex-cli`): works with the user's Codex login. The daemon runs the `codex` command from `PATH` in the LLM folder:

  ```text
  codex exec --json --ephemeral --skip-git-repo-check --ignore-user-config --ignore-rules
    --sandbox read-only --web-search disabled --no-read-memories --no-subagents
    [--output-schema <schema file>] [-m <model>] <prompt>
  ```

  - The input goes through stdin. The prompt is the last argument: a fixed guard text, an empty line and the system prompt. The time limit is `llm.timeout_s`.
  - Codex still loads the global `AGENTS.md` of the user; the tested version has no option to turn this off. The guard text tells the model to ignore such files. This lowers the risk. It is not reliable: 1 of 2 calls in the manual check. Only `codex-cli` adds the text; the shared card prompt and `prompt_version` do not change.
  - For a `.cmd` or `.bat` command on Windows, there is no prompt argument. The prompt goes on stdin, before a `<stdin>` block with the input.
  - The schema file holds a strict copy of the schema: each optional key becomes required and can be `null`. The daemon removes these `null` keys from the answer.
  - The answer is JSON event lines. The answer text is in the last `agent_message` item, and the tokens are in the `usage` of `turn.completed`. An `error` or `turn.failed` event fails the call: it can be a limit, a missing login or another error.
  - The command gets a reduced environment: the daemon removes the variables of Claude and memortex and the variables that look like secrets. The full rule is in the [command contract](../../specs/043-codex-cli-provider/contracts/codex-command.md).
  - `-m` is present only for a Codex model. `haiku`, `sonnet`, `opus` and names that start with `claude` mean the default model of the login, recorded as `codex-default`. An invalid model name fails the call, and no command starts.
  - Codex does not report money. The cost is an estimate from the tokens and the settings `llm.price_in_usd_per_mtok` and `llm.price_out_usd_per_mtok`.
- In all cases the daemon **validates** the answer against the schema. Invalid: 1 retry with the validation error text. Invalid again: all segments of the batch get `status='failed'`, `last_error`, `attempts+1` and `next_attempt_at` with backoff (15 min, 1 h, 6 h after the 1st, 2nd and 3rd attempt; after the 4th, `NULL` and no retry).

---

## 4. Mapping to the database

| JSON | Table / column | Transformation |
|---|---|---|
| `skip=true` | `segments.status='skipped'`, `skip_reason` for all segments of the batch | no cards are created |
| `cards[i]` | `cards`: `item_id`, `segment_id` = first segment of the batch, `batch_id`, `seq` = max(seq per item) + 1 + i | segments of the batch get `status='carded'`. When the batch is rebuilt, delete the cards of this `batch_id` and insert the new ones in one transaction |
| `card_type`, `title`, `summary`, `importance` | columns with the same names | as is |
| `keywords[]` | `cards.keywords` | `strings.Join(keywords, ", ")` |
| `questions[]` | `cards.questions` | `strings.Join(questions, "\n")` |
| `atoms[]` | `cards.atoms_json` + `cards.atoms_text` | JSON as is; text is `type: text` line by line |
| `entities[]` | `entities` + `card_entities` | upsert by `(kind, lower(trim(name)))` |
| `project_hint` | `cards.project_id` | if the record has no `project_id`, find it by `projects.slug`/`aliases` |
| — | `cards.occurred_at`, `namespace` | `ended_at` of the last segment of the batch / `sources.namespace` |
| — | `model`, `prompt_version`, `tokens_*`, `cost_usd` | from the provider answer |

**`card_links` relations (no LLM)**: after a card is inserted, find cards with >=2 shared entities (or in the same project within +-7 days with >=1 shared entity) and write `relation='related'`, `weight = number of shared entities`. The graph in the panel is built from this.

---

## 5. Example

**Input (a fragment of a Claude Code session):**

```text
<meta>
source: claude_code
kind: session
date: 2026-11-01T14:20:00Z
project: tripbot
known_projects: scribe, lumen, tripbot, terra, grove, apex
title: unknown
</meta>
<content>
USER: the bot stopped replying in Telegram, the logs say the webhook failed
ASSISTANT: I will check the logs. [tool: Bash tail -n 50 storage/logs/bot.log]
ERROR: context deadline exceeded (Client.Timeout exceeded while awaiting headers) POST https://api.openai.com/...
ASSISTANT: The webhook handler waits for the LLM answer synchronously, and Telegram drops the request after ~10 seconds,
then retries the update. I suggest answering Telegram with 200 OK at once and moving the processing to a queue.
USER: yes, let's use a queue, we already have Redis
ASSISTANT: [tool: Edit internal/bot/webhook.go] [tool: Edit internal/queue/worker.go]
Done: the webhook answers 200 at once, the update goes to the Redis queue updates, a worker processes it.
Raised the LLM HTTP client timeout to 60s. Bot token: [REDACTED:telegram_token]
USER: great, I will deploy it and check later
</content>
```

**Answer:** see `card.example.json`.
