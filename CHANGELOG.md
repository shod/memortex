# Changelog

All notable changes to this project are in this file.

The format follows [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/).
This project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- The MCP server sends usage instructions to each client at the start of a session. They say when
  to read the memory, how to use a card and when to write. The block for `CLAUDE.md` or
  `AGENTS.md` is now optional.

## [0.2.0] - 2026-12-29

### Added

- The `codex-cli` provider: cards through the `codex` command with your own Codex login. Select it
  with the setting `llm.provider`.
- The config key `[llm] provider` selects the provider in `config.toml`, also before the first
  start. The daemon applies each new value one time at the start (#11).
- A new `memortex doctor` check, `codex instructions`. With `codex-cli`, it warns when the global
  instruction file of Codex is not empty (#10).

### Changed

- `memortex doctor --llm` tests the provider that the next daemon start will use. When the database
  file exists but cannot be opened or read, the check now fails and tests no provider. Before, it
  tested `claude-cli` without a message.
- A change of an `llm.*` or `budget.*` setting applies at once, not after a wait of up to one
  minute.
- A usage limit pause belongs to the provider that reported it. It does not hold after a change of
  `llm.provider`.
- A provider that reports "not ready" during a call (for example, not signed in) keeps the text
  segments waiting. memortex does not mark them as failed.
- On Linux and macOS, memortex also stops the child processes of the `claude` and `codex` commands.
- A failed call of `codex-cli` records the model name of that provider, for example
  `codex-default`.

### Fixed

- The timer now starts the full sync of a source on time, also when its files change all the time.
  Before, each run of the file watcher moved the next full sync.

### Known issues

- With `codex-cli`, Codex loads your global `AGENTS.md` file in card calls. Instructions in that
  file can change the cards. A guard text lowers this risk, but it is not reliable.
  `memortex doctor` warns about the file.

## [0.1.0] - 2026-12-27

### Added

- A background daemon that collects Claude Code sessions, Codex sessions and Markdown folders.
- Search cards that a cheap LLM makes from the collected text (`claude -p` or the Anthropic API).
- Local search in SQLite FTS5 with BM25, card importance and freshness.
- An MCP server (stdio) with the tools `search`, `search_context`, `get_card`, `recent`,
  `about_me`, `list_due`, `get_project_summary`, `get_decisions`, `find_similar_features`,
  `explain_scope`, `list_sources`, `record_outcome`, `record_note` and `rate_card`.
- A command line: `run`, `status`, `doctor`, `search`, `recent`, `decisions`, `card`, `note`,
  `rate`, `export`, `exchange` and more.
- `memortex doctor`, which checks why the agent does not see the memory and gives a fix.
- The programs `memortex-tui` (terminal UI), `memortex-panel` (web panel) and
  `memortex-tray` (tray icon).
- Secret masking (`pkg/redact`) before the text goes to the database, the LLM, a log or an export.
- A local API on `127.0.0.1` with a token check and SSE events.
- The module extension API `ext`.
- Install with Scoop, Homebrew, install scripts and release archives for Windows amd64,
  Linux amd64 and macOS arm64 (preview).
- The daemon now logs a warning when saving a card, linking a card to an entity or importing synced
  data holds the database for more than 2 seconds. The line names the operation and the time (#119).
- `memortex stop` stops the running daemon through the local API and waits until it stops. Exit
  codes: 0 stopped, 5 not running, 1 still running or state unknown, 2 wrong arguments (#47).

### Changed

- A new card gets at most 30 automatic related links. The upgrade to schema version 17 removes
  the extra links. The first start after the upgrade can take a few minutes on a large database.

### Fixed

- Markdown sources no longer mask normal file names as secrets, so files with long names are not skipped as a path conflict (#73).
- The status and the project list answer fast on a large database (#115). The upgrade to schema
  version 18 adds two indexes. The first start after the upgrade can take some seconds more.
- The daemon now exits when its stop sequence does not end in time, so it does not keep the run lock (#107).
- "Restart daemon" in the tray now waits until the stop limit of the daemon ends, so a slow stop
  does not leave the daemon off (#107).
- "Start daemon" and "Restart daemon" in the tray now show a message when the daemon stops right
  after the start (#50).

[Unreleased]: https://github.com/shod/memortex/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/shod/memortex/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/shod/memortex/releases/tag/v0.1.0
