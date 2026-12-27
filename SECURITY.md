# Security policy

memortex is a local Go daemon. Collected data stays on your machine. Two things leave it: the
masked text that goes to the LLM provider you configure, and the cards that card exchange writes
to the sync folder you configure (for example a cloud drive) for your other machines. This document explains how to report a vulnerability.

## Supported versions

Only the latest release gets security fixes. The project is before 1.0.
Update to the latest release before you report a problem.

## Report a vulnerability

Do **not** open a public issue for a vulnerability. A public issue shows the problem to everyone.

1. Open the [private report form](https://github.com/shod/memortex/security/advisories/new).
   You can also open the repository **Security** tab and select **Report a vulnerability**.
2. Describe the problem.
3. Submit the report.

Only you and the maintainer can see the report.

## What to include

- The memortex version. Run `memortex version`.
- Your operating system and version.
- The steps that reproduce the problem.
- The impact: what an attacker can do or read.

## What happens next

1. The maintainer acknowledges your report.
2. The maintainer confirms the problem and prepares a fix.
3. The maintainer publishes a new release with the fix.
4. The maintainer publishes a security advisory and credits you, if you agree.

One maintainer handles reports on a best-effort basis. The maintainer answers and fixes
problems as soon as possible. The project does not promise fixed response times.

## Scope

- The daemon keeps the data on your machine. The exceptions are the masked text that goes to the
  LLM provider you configure, and the cards that card exchange writes to the sync folder you configure (for example a
  cloud drive) for your other machines.
- The local API listens on `127.0.0.1` only and checks a token.
- Collected text passes through the `pkg/redact` package (secret masking) before it reaches
  the database, an LLM, a log or an export.

A secret that `pkg/redact` misses in collected text is a valid security report.
