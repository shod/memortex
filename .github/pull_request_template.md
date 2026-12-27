# Pull request

## Summary

Describe what the change does and why.

## Related issue

Write `Closes #<number>`, or write `none`.

## Checklist

Read [CONTRIBUTING.md](https://github.com/shod/memortex/blob/main/CONTRIBUTING.md) before you open the pull request.

- [ ] The PR title follows [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:` ...).
- [ ] `mise run check` passes on my machine.
- [ ] Tests for the change are in the same pull request.
- [ ] Docs are updated (README, `docs/`, `CHANGELOG.md` `Unreleased` section) when behavior changes.
- [ ] No secrets, tokens, real session text or personal data are in code, tests, fixtures or docs.
- [ ] New collected text goes through `pkg/redact`.
