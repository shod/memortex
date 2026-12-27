# Contributing

Thank you for your interest in memortex. This file tells you how to report a problem,
propose a change and send a pull request.

Everyone who takes part in this project follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## Report a bug or ask for a feature

Warning: do not report a security vulnerability in a public issue. Follow
[`SECURITY.md`](SECURITY.md) instead.

1. Search the open issues first. Your topic can already have an issue.
2. Open a new issue. For a bug, write the steps, the expected result and the actual result.
3. Add the output of `memortex version` and your operating system.

Warning: do not paste real session text, tokens or keys into an issue. Replace them with
example values.

## Set up the project

1. Install [mise](https://mise.jdx.dev/).
2. Run `mise install`. It installs Go and all check tools in the pinned versions.
3. Run `mise run setup`. It installs the git hooks and the Spec Kit CLI.
4. Run `mise run check`. All checks must pass before you change code.

Use the tools that `mise.toml` pins (`mise exec -- <tool>` or `mise run <task>`), not global installs.
Developer setup on Windows: [`docs/setup.md`](docs/setup.md).

## Work with the modules

The repository is a Go workspace (`go.work`) with these modules:

- the core, in the repository root;
- `examples/module/`, the reference module (see [`docs/modules.md`](docs/modules.md)).

Follow these rules:

- Run `go test ./...` in the root to test the core only. Run `mise run test` to test all modules.
- Run `mise run check:core-alone` to build and vet the core with `GOWORK=off` (no workspace).
- Run `mise run check:modules-alone` to build and vet the other modules with
  `GOWORK=off`. Each module needs its own `go.sum`.
- Run `mise run check` before you open a pull request. The gates include `go-arch`
  (layer rules of the core), `core-alone`, `modules-alone` and `public-clean`.

## Make a change

1. Create a branch from `main`.
2. Write the tests in the same change as the code. Core logic is test-first, with fixtures in
   `testdata/`.
3. Run `mise run fix` for safe automatic fixes.
4. Run `mise run check`. It must pass. CI runs the same command.
   Speed tests multiply their time limits by `MEMORTEX_PERF_SLACK`: 3 on your machine, 1 in CI.
   CI checks the real budgets of the success criteria.
5. Open a pull request to `main`. Tell what the change does and why.

A large feature follows the Spec Kit flow (`specs/<number>-<name>/`). Open an issue first and
agree on the scope before you write a spec.

## Rules

- **Secrets:** every collected text goes through `pkg/redact` before the database, an LLM,
  a log or an export. A new path without redaction is a defect.
- **No search-time LLM calls.** Search stays local and fast.
- **Only the daemon writes to the database.** Other programs read or go through the local API.
- **Package dependencies** follow `.go-arch-lint.yml`. Add a new package there first.
- **Do not turn off linters or checks** to make a change pass. An exception covers one path and
  one rule, and has a reason.
- **Do not edit generated files** by hand: `.specify/templates/`, `.specify/scripts/` and
  `.claude/skills/speckit-*`.
- **Write all project text in English:** code, comments, docs and commit messages.

Full principles: [`.specify/memory/constitution.md`](.specify/memory/constitution.md).

## Commit messages

Use [Conventional Commits](https://www.conventionalcommits.org/): `feat:`, `fix:`, `docs:`,
`chore:`, `test:`, `refactor:`, `ci:`, `build:`, `perf:`, `style:` or `revert:`.
The git hook and CI check the format with commitlint.

Example: `fix(api): start the SSE keep-alive ticker before the hello frame`.

## License

By contributing, you agree that your contribution uses the [MIT License](LICENSE) of this project.
