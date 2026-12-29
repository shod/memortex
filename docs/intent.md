# Intent: memortex — a second brain for AI agents

> Version: 0.7 · Updated: 2026-12-29 · Owner: Oleg Shmyk
> Layer: constitution → **intent** → PRD → specs. Specs reference the IDs below.

## Why

Every day I work in several AI agents (Claude Code, Claude Desktop, Codex) on about ten
projects. Each new session starts from zero: the agent does not know who I am, what I work on, what
is already decided and which bugs were already fixed. I have to explain the context again, and the
session history is lost: Claude Code deletes transcripts after 30 days, an account can be blocked,
and the model or the vendor can change. Manual "second brains" (Notion, Obsidian) work, but they
need constant time to maintain, and I do not have that time.

Part of my work is shared with other people: a small team keeps its knowledge (leads, clients,
decisions, playbooks) in files. Agents of each team member need this shared context too, but my
personal history must never leak into it.

## For whom

- **First: one user** — a developer and architect on Windows 11, Linux and macOS, who works with AI
  agents all day, including long autonomous runs from specifications. The use is constant and in the
  background: the system works on its own, and the user reaches it through agents and sometimes
  through the panel. This mode needs no team setup and stays the default.
- **Second: a small team (2–5 people)** that shares knowledge as files, for example in a git
  repository. Each member runs an own local instance. There is no shared server in this intent.

## What we want to get

- **G-1**: Any AI agent that I connect to the system knows my context at once — who I am, my projects, past decisions and fixed bugs — without explanations from me.
- **G-2**: The history of my work with AI agents belongs to me and is not lost when files are deleted, an account is blocked, or the model and the vendor change.
- **G-3**: The system lives on its own: after installation it needs no manual note keeping.
- **G-4**: I see what is collected, what is in the queue, what went wrong and how much it costs.
- **G-5**: Secrets (tokens, keys, passwords) from my sessions never get into the knowledge base or to an LLM.
- **G-6**: Personal knowledge never appears in answers of the team level. Everything is personal by default; team knowledge is only what an explicit allowlist names.
- **G-7**: What is specific to a team or an industry (which sources are shared, card types, parsing profiles) lives in a settings bundle outside the core. The core stays general and does not depend on any one team's repository layout.

## Success criteria

- **SC-1**: The answer to an agent search query (top 8 cards) comes in 100 ms or less on a database of 10,000 cards, without an LLM call and without the network.
- **SC-2**: A finished Claude Code session is found by search 45 minutes or less after the last message.
- **SC-3**: Indexing costs no more than $1 per day and $10 per month under my usual load.
- **SC-4**: An agent in a new account or a new tool, after it connects, answers at least 4 of 5 control questions about my work correctly ("what did I decide about X", "what did I work on last week in project Y") on the first query.
- **SC-5**: On a control set with secrets of all supported types, 0 secrets are found in the database and in LLM requests.
- **SC-6**: After installation, the system works for a week without my action (except adding new sources).
- **SC-7**: The idle daemon uses no more than 100 MB of memory and less than 1% CPU, and does not disturb my work.
- **SC-8**: On a control set of personal and team sources with shared words, 0 personal items are returned by queries of the team level.
- **SC-9**: A personal instance with default settings and no bundle behaves as before version 0.4: the same search results and no new setup step.

## Open source and Enterprise

memortex is an open-source project first. The first public goal is a release that one person can
install and use alone.

- **In the open-source core:** everything in this intent — collectors, cards, search, MCP, the
  panel, scope (personal / team), settings bundles, parsing profiles and custom card types. A
  feature belongs in the core when a single user or a small team with local instances can use it.
- **Outside the core (Enterprise):** process workflows and cases are the first Enterprise module.
  Enterprise parts plug into the core through the extension API (the public packages `ext/*`); the
  core does not import them. Later Enterprise work, each under its own intent: a shared server with
  users, roles and audit; industry packs and connector packs as products; integration and support
  services.
- **Rule:** the core never requires an Enterprise part to work, and no team's or client's specifics
  (names, folder layouts, industry card types) are built into the core. They come only from bundles.

## Boundaries

### Out of scope

- **OOS-1**: A cloud service, a shared server with user accounts, and a shared live database.
  A team contour through shared files (G-6, G-7) with a local instance per person is in scope.
- **OOS-2**: Vector search, embeddings, RAG infrastructure.
- **OOS-3**: A shared live database in a cloud folder and network access between machines. Card
  exchange between my own machines through files in a cloud folder (FR-84) is in scope.
- **OOS-4**: Replacing Obsidian/Notion as a note editor: the system creates the cards, not a person.
- **OOS-5**: A mobile app.
- ~~**OOS-6**: macOS support as a target platform (Linux is for CI only).~~ Removed in 0.2:
  macOS is the second target platform (see Constraints). Linux became a target platform in 0.3.
- **OOS-7**: Taking actions in outside systems (sending mail, writing to a CRM). They need their
  own intent change. Process workflows and cases are not part of the core: they are the first
  Enterprise module (see "Open source and Enterprise").

### Constraints

- Windows 11 is the main platform: one executable file, with no runtime to install.
- macOS (Apple Silicon, arm64) is the second platform: the same features as on Windows; binaries
  are not signed by Apple and are for personal use.
- Linux is the third target platform: the daemon, the TUI, the panel and the tray build with
  `CGO_ENABLED=0`; the data folder follows XDG. Autostart on Linux is not supported yet.
- Data is stored locally. Only requests to the chosen LLM provider and to the connected sources leave the machine.
- AI-first development: agents write the code from Spec Kit specifications; the human is the architect and the reviewer.
- Personal budget: cards use a cheap model through an API, or a subscription that the user already
  has (Claude through `claude -p`, or Codex through `codex exec`).
- Personal mode is first-class: every team feature is optional and off until a bundle is configured.

## Related documents

- PRD: [`docs/prd.md`](prd.md)
- Architecture: [`docs/design/architecture.md`](design/architecture.md)
- Constitution: `.specify/memory/constitution.md`

## Changelog

- 2026-11-03 0.1 — initial version
- 2026-11-13 0.2 — OOS-6 removed: macOS (arm64) is the second target platform; new constraint
- 2026-11-18 0.3 — Linux is a target platform (it was for CI only); new constraint. macOS stays the second target platform. The whole document is translated to English
- 2026-11-27 0.5 — OOS-7 narrowed to actions in outside systems; process workflows and cases get their own intent (moved to the Enterprise area in 0.6)
- 2026-11-26 0.4 — team contour: second audience (a small team with shared files); G-6 (personal never leaks to the team level), G-7 (team specifics live in a settings bundle); SC-8, SC-9; OOS-1 narrowed to a cloud service, a shared server and a shared live database; OOS-7 (actions and workflows); new section "Open source and Enterprise"; new constraint (personal mode is first-class)
- 2026-12-10 0.6 — section "Open source and Enterprise": process workflows and cases are the first Enterprise module, and Enterprise parts plug in through the extension API; OOS-7 and the related documents no longer point to a separate workflows intent
- 2026-12-29 0.7 — the budget constraint also allows a Codex subscription for cards (feature 043)
