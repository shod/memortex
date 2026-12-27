# Quickstart: Secret Redaction

**Feature**: [spec.md](spec.md) · **Contract**: [contracts/redact-api.md](contracts/redact-api.md)

This guide shows how to check that the feature works. The feature is a library, so all checks
are Go tests.

## Prerequisites

1. Run `mise install` once.
2. Switch to the branch `003-secret-redaction`.

## Validation scenarios

1. Run all redaction tests:

   ```sh
   mise exec -- go test ./internal/redact/... -count=1
   ```

   Expected: all tests pass. They cover:
   - US-1, US-2, US-3: table tests with at least 3 positive and 3 negative cases per type
     (SC-001, SC-003).
   - The meta test: every type in `Default().Types()` has its cases (FR-014, research R10).
   - Overlap, idempotency, existing markers, CRLF, Unicode, empty input (FR-008…FR-010).
   - A custom test-only rule through `New` (US-4, SC-006).

2. Check the false-positive rate on normal text:

   ```sh
   mise exec -- go test ./internal/redact/ -run TestCleanCorpus -v -count=1
   ```

   Expected: the test reports the changed-line rate, and the rate is 1% or less (SC-002).

3. Check the speed on your machine (the test is skipped when `CI` is set):

   ```sh
   mise exec -- go test ./internal/redact/ -run TestRedact1MBUnderOneSecond -v -count=1
   mise exec -- go test ./internal/redact/ -bench BenchmarkRedact1MB -run '^$'
   ```

   Expected: 1 MB takes less than 1 s (SC-004).

4. Check the coverage:

   ```sh
   mise exec -- go test ./internal/redact/ -cover
   ```

   Expected: `coverage:` is 80.0% or more (SC-005, NFR-08).

5. Run all quality gates:

   ```sh
   mise run check
   ```

   Expected: all gates pass. The `betterleaks` step finds no secrets, because tests build
   synthetic secrets at run time (research R9).

## Results

Run date: 2026-11-05.
OS: Windows 11.
Go: `go version go1.27.3 windows/amd64`.
Branch: `phase/7-003-secret-redaction`. It has the phase 7 tests.
`CI` was not set, so the speed test ran.

| # | Scenario | Result | Key numbers |
|---|----------|--------|-------------|
| 1 | All redaction tests | PASS | `ok  github.com/shod/memortex/internal/redact  1.317s`. 243 `--- PASS` lines in verbose mode. |
| 2 | Clean corpus false positives | PASS | `changed 1 of 218 lines, rate 0.0046`. The limit is 1%. The changed line 71 has type `high_entropy`. |
| 3 | Speed on 1 MB | PASS | `redacted 1048598 bytes in 384.4329ms (142 replacements)`. Benchmark: `3  382630367 ns/op  2.74 MB/s` on `Intel(R) Core(TM) Ultra 5 125U`. The limit is 1 s. |
| 4 | Coverage | PASS | `coverage: 96.6% of statements`. The limit is 80.0%. |
| 5 | `mise run check` | FAIL (environment) | See below. |

### Scenario 5 failure

The `typos` hook step failed before any other gate ran. The other gates show `aborted`.
The cause is a shell quoting error in the hook command on this Windows machine.
The same failure happened in Git Bash and in PowerShell.
No code in this feature caused the failure. No production code or test was changed.

```text
[check]   typos – sh: -c: line 3: unexpected EOF while looking for matching `)'
[check] ✗ typos
[check] ✗ typos – ERROR
[check] hk ERROR To fix, run: hk fix -S typos
[check] ERROR task failed
```

Scenario 5 needs a re-run in an environment where the `typos` hook works, for example CI.
