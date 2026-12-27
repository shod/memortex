# Phase 5 review (T024, T025)

Scope: docs only (`docs/session-start-hook.md`, links in `docs/setup.md` and `docs/mcp-setup.md`).
Reviewed by phase-runner directly; no code changed, so the code review providers did not run.

- The hook schema, the matchers and the exit-code behavior were confirmed against the Claude Code
  hooks docs (code.claude.com/docs/en/hooks) during T024.
- Fixed: "10 newest decisions" claimed an order that the page does not control; now "up to 10
  decisions, in the order of `get_decisions`".
- Fixed: the `note` step now says that the daemon must run.
- Open (manual check T028): the hook command runs in the session working folder, so the default
  project comes from it. Confirm this in the quickstart run on Windows.

Checks: `rumdl check docs/` and `typos docs/` pass. Go code is unchanged since Phase 4.

REVIEW_RESULT: critical=0 warning=0 info=1
