# Feature Specification: Codex CLI provider for cards

**Feature Branch**: `043-codex-cli-provider`
**Created**: 2026-12-28
**Status**: Draft
**Input**: User description: "Add a codex-cli LLM provider for cards (shod/memortex issue #7). The provider runs the `codex` command in non-interactive mode with the user's own login, in the same way as the claude-cli provider runs `claude -p`. Masking, queue, daily limits and the card schema do not change. The Codex collector must skip the sessions that the daemon starts to make cards. `memortex doctor --llm` and `memortex status` name the provider and report a missing `codex` command. Record tokens for each card. The provider is selectable in the panel settings and through the local API /settings. Update README (\"What leaves your machine\", \"LLM for cards\", \"Limitations\") and docs/agent-install.md."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Make cards with the Codex login (Priority: P1)

A user works in Codex and has no Claude subscription and no Anthropic API key. The user selects
the provider `codex-cli`. The daemon then makes cards with the `codex` command and the user's own
Codex login. The masked text goes only to the provider that already had the Codex sessions.

**Why this priority**: Without this story a Codex user cannot make cards unless the session text
goes to a second company. People who reviewed memortex before an install named this as a reason
not to install it.

**Independent Test**: Set the provider to `codex-cli` on a machine where the Codex command is
installed and signed in. Add one finished session. Check that a card appears, that search finds
it, and that the card records the provider, the model and the tokens.

**Acceptance Scenarios**:

1. **Given** the provider is `codex-cli` and the Codex command works, **When** a segment waits in
   the queue, **Then** the daemon makes a valid card from it and the card records the provider
   name, the model and the input and output tokens.
2. **Given** the provider is `codex-cli`, **When** the daemon makes a card, **Then** the text that
   the Codex command receives is the masked text, the same text that the other providers receive.
3. **Given** the provider is `codex-cli`, **When** the Codex command reports a usage limit,
   **Then** the daemon pauses card generation and tries again later, as it does for the other
   providers, and no segment is lost.
4. **Given** the provider is `codex-cli`, **When** the answer is not a valid card, **Then** the
   daemon applies the same validation and retry rules as for the other providers.
5. **Given** the daily card limit or the daily money limit is reached, **When** the provider is
   `codex-cli`, **Then** the daemon makes no more cards that day.

---

### User Story 2 - Select the provider and see its state (Priority: P1)

The user selects `codex-cli` in the panel settings or through the local API. The user then sees
in `status` and `doctor` which provider is active and whether it can work.

**Why this priority**: A provider that the user cannot select or diagnose is not usable. A silent
"no cards" state is the most common install problem.

**Independent Test**: Select `codex-cli` in the settings on a machine without the Codex command.
Check that `status` and `doctor --llm` name the provider and tell the user what to do.

**Acceptance Scenarios**:

1. **Given** the settings list of providers, **When** the user opens it in the panel or reads it
   through the local API, **Then** `codex-cli` is one of the allowed values.
2. **Given** the user selects `codex-cli`, **When** the next card is due, **Then** the daemon uses
   the Codex command without a restart, in the same way as a change between the other providers.
3. **Given** the provider is `codex-cli` and the Codex command is not installed, **When** the user
   runs `memortex status`, **Then** the output names the provider `codex-cli` and says that the
   Codex command was not found, and no segment is marked as failed because of it.
4. **Given** the provider is `codex-cli`, **When** the user runs `memortex doctor --llm`, **Then**
   the report names the provider, checks that the command exists, makes one small test call and
   gives a fix for each failed check.
5. **Given** the Codex command exists but the user is not signed in, **When** the daemon or
   `doctor --llm` calls it, **Then** the user gets a message that says to sign in to Codex, and the
   message holds no session text.

---

### User Story 3 - The card call cannot change the machine and makes no new history (Priority: P1)

The Codex command is an agent that can run commands and write files. A card call gives it text
from past sessions, and this text is not trusted. The card call must only return an answer. It
must also leave no session that the daemon collects again.

**Why this priority**: Without this story a hostile text in an old session could make the agent
act on the user's machine, and each card call could create a new session that makes a new card
without end.

**Independent Test**: Make a card from a segment whose text tells the model to create a file and
to run a command. Check that no file appears and no command runs. Then check that the number of
Codex sessions that the collector sees does not grow after card calls.

**Acceptance Scenarios**:

1. **Given** a segment whose text asks the model to write a file or to run a command, **When** the
   daemon makes a card from it with `codex-cli`, **Then** no file is written outside the LLM
   working folder, no command changes the machine, and the result is a card or a normal failure.
2. **Given** the provider is `codex-cli` and the Codex collector is on, **When** the daemon makes
   cards, **Then** the collector creates no segment from the card calls.
3. **Given** a Codex session file whose working folder is the LLM working folder of the daemon,
   **When** the Codex collector reads the session folder, **Then** it skips this session.
4. **Given** the user has personal Codex settings, instructions and connected tools, **When** the
   daemon makes a card, **Then** the card call does not use them and does not change them.

---

### User Story 4 - The documents tell the truth about the providers (Priority: P2)

A person or an AI agent reads the README before an install. The documents say which providers
exist, what each one needs and where the text goes for each one.

**Why this priority**: The documents now say that cards always go to Anthropic. After this
feature that statement is false for a Codex user, and it is the statement that reviewers act on.

**Independent Test**: Read the README and the install guide for AI agents. Check that each
provider is listed with its requirement and its data destination, and that the guide has a
profile or a step for a Codex user.

**Acceptance Scenarios**:

1. **Given** the README section "What leaves your machine", **When** a reader looks for the data
   destination, **Then** the section names the destination for each provider.
2. **Given** the install guide for AI agents, **When** an agent reads the question about the LLM,
   **Then** the guide lists `codex-cli` as a choice and says how to select it.
3. **Given** the README section "Limitations", **When** a reader looks for the LLM limits,
   **Then** the section still says that there is no local provider.

---

### Edge Cases

- The model setting holds a model name of another provider (for example the default `haiku`).
  The provider must not fail every call because of a default that the user did not choose.
- The Codex command does not report the cost in money. The daily money limit still must work.
- The Codex command prints progress text or event lines around the answer. The provider must
  read only the final answer.
- The Codex command exits with an error, hangs past the time limit or is killed. The provider
  must stop it and its child processes and report a failure with a safe message.
- The Codex command asks for an approval or for input. A card call must never wait for a person.
- The error text of the Codex command can hold parts of the input. No error message or log line
  may hold session text or a secret.
- The LLM working folder is not a git repository. The card call must still run.
- The user changes the provider while segments wait in the queue. The waiting segments are
  processed by the new provider and are not lost or duplicated.
- An old version of the Codex command does not have a feature that the provider needs. The user
  must get a clear message, not a stream of failed segments.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The system MUST offer a third card provider with the setting value `codex-cli`,
  next to `claude-cli` and `anthropic-api`. The default provider MUST stay `claude-cli`.
- **FR-002**: With `codex-cli`, the system MUST make cards by running the Codex command in a mode
  that needs no person, with the Codex login of the user. The system MUST NOT ask for or store an
  API key for this provider.
- **FR-003**: The text that `codex-cli` receives MUST be the masked text. Masking, the queue, the
  batches, the prompt, the card schema, the validation, the retries and the daily limits MUST be
  the same as for the other providers.
- **FR-004**: The system MUST record for each `codex-cli` call the provider name, the model that
  answered (or the requested model when the command does not report it), the input tokens and the
  output tokens.
- **FR-005**: When the Codex command reports no cost in money, the system MUST estimate the cost
  from the tokens with the existing price settings, as it does for any provider that reports no
  cost. The daily money limit MUST use this estimate.
- **FR-006**: The system MUST treat a usage or rate limit of the Codex command as a pause with a
  later retry, not as a failed segment.
- **FR-007**: A card call MUST NOT let the model change the machine: no file write outside the
  LLM working folder, no command that changes the system, no network tool, no approval prompt.
- **FR-008**: A card call MUST NOT load the personal Codex settings, instructions, saved memories
  or connected tools of the user, and MUST NOT change them.
- **FR-009**: A card call MUST NOT leave a session that a collector turns into a segment. The
  Codex collector MUST also skip each session whose working folder is the LLM working folder of
  the daemon, as the Claude Code collector does.
- **FR-010**: The settings (the panel and the local API `/settings`) MUST list `codex-cli` as an
  allowed provider value and MUST reject an unknown value as before. A change of the provider
  MUST apply to the next card with no daemon restart.
- **FR-011**: The model setting MUST work with `codex-cli`. When the user did not set a model for
  this provider, the system MUST use the default model of the Codex login and MUST NOT pass a
  model name that belongs to another provider.
- **FR-012**: When the Codex command is missing, `memortex status` and the card generator state
  MUST name the provider and say that the Codex command was not found. Waiting segments MUST stay
  in the queue.
- **FR-013**: `memortex doctor --llm` MUST check the `codex-cli` provider: the command exists, a
  small test call works, and each failed check has a fix. Without `--llm` the check MUST make no
  paid call.
- **FR-014**: Each error message, log line and status text of this provider MUST be safe: no
  session text, no secret, a limited length. Text from the Codex command MUST pass through the
  secret masking before it is stored or shown.
- **FR-015**: The provider MUST stop the Codex command and its child processes when the time
  limit passes or when the daemon stops.
- **FR-016**: The README ("What leaves your machine", "LLM for cards", "Limitations"), the install
  guide for AI agents and the product requirements document MUST describe the three providers,
  what each one needs and where the masked text goes for each one.
- **FR-017**: The existing providers `claude-cli` and `anthropic-api` MUST work as before. An
  install that does not select `codex-cli` MUST see no change in behavior.

### Known gaps

- FR-008 (and User Story 3, acceptance scenario 4) is met for `config.toml`, rules files, memories
  and saved sessions. It is NOT met for the global `AGENTS.md` of Codex, which a card call loads.
  See [research R2](research.md#global-agentsmd-checked-2026-12-29).
  - Status: documented limit; not yet accepted by the product owner.
  - Mitigation: guard text; in the manual check it worked in 1 of 2 calls (research R2).
  - Follow-up: issue: to be opened with the pull request.

### Key Entities

- **Card provider**: The way the daemon calls an LLM to make a card. It has a setting value, a
  ready state with a safe reason, and one call that returns the answer text, the model, the
  tokens and the cost when it is known.
- **LLM call record**: The stored facts of one call: provider, model, tokens, cost and whether the
  cost is reported or estimated. This feature adds no field to it.
- **LLM working folder**: The folder inside the data folder where the LLM command runs. Sessions
  that run in this folder are never collected.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A user with only a Codex login gets the first card in 10 minutes or less after the
  user selects the provider, with no Claude subscription and no API key.
- **SC-002**: With `codex-cli` selected, 0 requests of the card generator go to a provider other
  than the one behind the Codex login.
- **SC-003**: On a control set of segments that try to make the model write a file or run a
  command, 0 files are written outside the LLM working folder and 0 commands change the machine.
- **SC-004**: After 100 card calls with `codex-cli`, the Codex collector creates 0 segments from
  these calls.
- **SC-005**: On the control set with secrets of all supported types, 0 secrets are found in the
  requests of this provider, in its error messages and in the logs.
- **SC-006**: On a machine without the Codex command, the user learns the cause and the fix from
  one command (`status` or `doctor`) in 1 minute or less.
- **SC-007**: All tests of the existing providers pass with no change of their expected results.

## Assumptions

- The Codex command has a non-interactive mode, a way to request an answer in a given structure,
  a read-only mode and a way to run without saved session files. The plan stage checks the exact
  options against the installed version and sets the oldest supported version.
- The provider uses the Codex command that is on the PATH of the daemon. A setting for another
  command path is out of scope, as it is for `claude-cli`.
- The login of the Codex command is the user's own. The system does not manage this login.
- A subscription login reports tokens but no money. The existing estimate from the price settings
  is good enough for the daily money limit. A price table for Codex models is out of scope; the
  user can change the price settings.
- The provider setting stays one value for all sources. A provider for each source (for example
  Claude Code sessions to one provider and Codex sessions to another) is out of scope.
- A fully local provider is out of scope. It is a separate piece of work.
- Tests do not start the real Codex command. They use a fake command, as the tests of
  `claude-cli` do.
- No database migration is necessary: the stored call record already holds the provider name.

## Traceability *(shod-speckit)*

- **Intent**: G-2, G-3, G-4, G-5; SC-3, SC-5
- **PRD**: FR-41 (providers; this feature extends the list), FR-40…FR-46 (card generation rules
  that stay the same), FR-83 (Codex collector: sessions of the daemon are not collected), FR-10
  (`status`, `doctor --llm`), NFR-02, NFR-06
- **Deferred**: a local LLM provider → a separate feature; a provider for each source → not
  planned; a filter by project at collection → a separate feature
