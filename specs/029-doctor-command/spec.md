# Feature Specification: Doctor command with end-to-end checks

**Feature Branch**: `029-doctor-command`

**Created**: 2026-11-20

**Status**: Draft

**Input**: User description: "Add a `memortex doctor [--json]` command that runs real end-to-end checks and prints one line per check (OK, WARN, FAIL) with a fix hint. Source: GitHub issue #51."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Find out why the agent does not see my memory (Priority: P1)

A user notices that their agent does not find old decisions. The user runs one command. The command
checks the whole path from the agent to the database and from the collector to the database. It prints
one line for each check with the result and, for a problem, a hint for the fix.

**Why this priority**: This is the whole point of the feature. Today the user must check many places by
hand. A check that looks only at config files can say "OK" while the memory does not work.

**Independent Test**: Break one part of the setup (for example, stop the daemon or change the binary path
in the agent entry) and run the command. The matching line shows FAIL with a hint, and the exit code is 1.
With a healthy setup, all lines show OK and the exit code is 0.

**Acceptance Scenarios**:

1. **Given** a healthy installation, **When** the user runs `memortex doctor`, **Then** every check prints
   OK and the exit code is 0.
2. **Given** the daemon is stopped, **When** the user runs `memortex doctor`, **Then** the daemon check
   prints FAIL with a hint to start it, the checks that need the daemon are not run as passed, and the
   exit code is 1.
3. **Given** the daemon runs but it refuses every write, **When** the user runs `memortex doctor`,
   **Then** the write check prints FAIL even though the config checks pass.
4. **Given** the agent entry points to a binary that does not exist, **When** the user runs
   `memortex doctor`, **Then** the agent check prints FAIL and names the missing path.

---

### User Story 2 - Read the result in a script (Priority: P2)

A user, a support person or another command (such as the future `init` command) needs to read the result
by machine. The `--json` flag prints the same checks as structured data.

**Why this priority**: The `init` command (issue #33) runs the doctor at its end and must read the result.
CI and bug reports also need a stable format.

**Independent Test**: Run `memortex doctor --json` and parse the output. Each check has a name, a status
and a hint. The exit code matches the text mode.

**Acceptance Scenarios**:

1. **Given** any installation, **When** the user runs `memortex doctor --json`, **Then** the output is
   valid JSON with one entry for each check and the exit code follows the same rule as in text mode.
2. **Given** a check output contains a token or a secret, **When** the output is printed in any mode,
   **Then** the secret is masked.

---

### User Story 3 - Check the LLM provider on request (Priority: P3)

A user wants to confirm that the card generation provider answers. The check costs one provider call, so
it runs only with the `--llm` flag.

**Why this priority**: A broken provider key is a common problem, but the check costs money and must
never run by surprise.

**Independent Test**: Run `memortex doctor` without the flag and confirm that no provider call happens
and the LLM line shows as skipped. Run it with `--llm` and confirm that one call happens.

**Acceptance Scenarios**:

1. **Given** no `--llm` flag, **When** the user runs `memortex doctor`, **Then** the provider is not
   called and the output says that the check was skipped.
2. **Given** the `--llm` flag and a wrong provider key, **When** the user runs `memortex doctor --llm`,
   **Then** the LLM check prints FAIL with a hint.

---

### Edge Cases

- The daemon is stopped: checks that need the daemon report FAIL or "not checked" and never OK.
- No supported agent is installed: the agent checks are reported as skipped, not as failed.
- The database file does not exist yet (first run): the check explains that and does not crash.
- The database schema is newer than the binary (after a downgrade): the check prints FAIL with a hint.
- The collector found no sessions in the last 7 days because the user did not work with the agent: the
  check prints WARN, not FAIL.
- A check hangs (for example, the MCP process does not answer): the check stops after a time limit and
  prints FAIL.
- The test write fails halfway: the doctor removes what it created or reports clearly what is left.
- Several agents are installed and only one is broken: the output shows each agent on its own line.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The system MUST provide the command `memortex doctor` that runs all checks and prints one
  line per check with a status (OK, WARN or FAIL) and a short fix hint for each WARN and FAIL.
- **FR-002**: The system MUST check that the daemon runs and that its local API answers a request that
  uses the token.
- **FR-003**: The system MUST check that the database opens and that its schema version equals the version
  that the installed binary expects.
- **FR-004**: The system MUST check, for each detected agent (Claude Code first), that an MCP entry for
  memortex exists and that the binary path in the entry points to an existing file.
- **FR-005**: The system MUST start the MCP server as an agent does and complete a real MCP handshake,
  and it MUST confirm that the tool list is not empty.
- **FR-006**: The system MUST make a test write through the daemon and MUST confirm that the write was
  accepted. The system MUST remove the test data after the check, and the test data MUST NOT appear in
  search results.
- **FR-007**: The system MUST check that the session-start hook exists for each detected agent and that
  the command in the hook runs and exits with success.
- **FR-008**: The system MUST check that the Claude Code setting `cleanupPeriodDays` is 365 or more, and
  MUST print WARN with a hint when the value is lower or when the setting is missing and the default
  would delete old session files.
- **FR-009**: The system MUST check the LLM provider only when the user passes `--llm`. Without the flag,
  the system MUST NOT call the provider and MUST show the check as skipped.
- **FR-010**: The system MUST check that the collector found at least one session in the last 7 days, and
  MUST print WARN when it found none.
- **FR-011**: The exit code MUST be 0 when no check has the status FAIL and 1 when at least one check has
  the status FAIL. WARN and skipped checks MUST NOT change the exit code.
- **FR-012**: The system MUST support the flag `--json` that prints the same checks as one JSON document
  with, for each check, a stable identifier, a status, a message and a hint.
- **FR-013**: All text that the command prints (messages, hints, JSON values) MUST pass through the secret
  masking, and the command MUST NOT print the API token.
- **FR-014**: Each check MUST have a time limit. A check that exceeds it MUST report FAIL and MUST NOT
  stop the other checks.
- **FR-015**: A failed or crashed check MUST NOT stop the run. The command MUST always run all the
  checks that it can run and print the full result.
- **FR-016**: The agent detection logic (which agents are installed, where their MCP and hook settings
  live) MUST be reusable by other commands, so that the future `init` command (issue #33) uses the same
  logic.
- **FR-017**: The command MUST NOT change the user's agent configuration, the user's config file or any
  stored card. The only write that it makes is the test write, and it removes it.
- **FR-018**: The product documents (`docs/prd.md` subcommand list in FR-10, and the feature table in §5)
  MUST list the new command.

### Key Entities

- **Check**: one test with a stable identifier, a name, a status (OK, WARN, FAIL, skipped), a message and
  a fix hint.
- **Doctor report**: the ordered list of checks and the overall result (the exit code).
- **Detected agent**: an agent found on the machine, with the place of its MCP entry and of its
  session-start hook.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: In a test for each seeded fault (daemon stopped, missing binary path, wrong hook command,
  write refused, old schema, low `cleanupPeriodDays`), the command reports the matching check as FAIL or
  WARN in 100% of the cases.
- **SC-002**: On a healthy installation, the command finishes in 10 seconds or less without `--llm`.
- **SC-003**: A user can name the broken part and the fix from the output alone, without reading logs, in
  at least 4 of 5 seeded fault cases in a manual test.
- **SC-004**: In a test with a known secret in a check message, 0 secrets appear in the text output and
  in the JSON output.
- **SC-005**: Without `--llm`, 0 provider calls are made in all runs.

## Assumptions

- The first supported agent is Claude Code. Codex and Cursor checks come with the `init` feature (#33)
  and reuse the detection logic from this feature.
- A stopped daemon is a FAIL, because the user expects the memory to work in the background.
- "No session in the last 7 days" is a WARN, because the user may simply not have worked with the agent.
- The test write must leave no trace for the user. If the existing write path has no removal operation,
  the plan decides how to mark and remove the test data. The user never sees it in search or in the
  panel.
- The command works on Windows, Linux and macOS, with the platform paths from PRD FR-11.
- The 10-second goal in SC-002 does not include the optional LLM check.
- The doctor reads the agent settings only. It does not repair anything. Repair is the job of `init`.

## Traceability *(shod-speckit)*

- **Intent**: G-3, G-4, G-5, SC-6
- **PRD**: FR-10, FR-13, FR-50, FR-60, FR-62, NFR-05, NFR-06, NFR-07; US-3
- **Deferred**: Agent setup and repair → issue #33 (`init`); config get/set → issue #52; Linux autostart
  check → issue #34
