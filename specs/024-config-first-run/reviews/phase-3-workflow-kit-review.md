# Code Review: Phase 3 (User Story 1 — config file on first run)

**Date**: 2026-11-16
**Feature**: specs/024-config-first-run
**Scope**: git diff 024-config-first-run...HEAD (commits T004–T010)
**Files reviewed**: 6 (`.gitattributes`, `internal/app/run.go`, `internal/app/run_config_test.go`, `internal/config/template.go`, `internal/config/template.toml`, `internal/config/template_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: `spec.md`, `tasks.md`, `research.md` (R1–R5), `contracts/config-template.md`, `AGENTS.md`, `CLAUDE.md`. No `.specify/memory/constitution.md` was checked beyond the tasks.md reference to constitution VI (test-first), which the commit order (T004–T006 red tests before T007–T010) follows.

The template has 14 keys, including `sync.export_projects` (added on main by feature 025). This is intentional: the golden list `internal/config/testdata/template_keys.txt` and the `rawSync` struct both hold it, and the contract sample shows it.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `@spec` traceability tags name the wrong requirements

- **Category**: Spec compliance
- **File**: `internal/config/template_test.go:335`, `internal/config/template_test.go:360`, `internal/config/template_test.go:391`, `internal/config/template_test.go:412`, `internal/config/template_test.go:444`, `internal/config/template.go:16`, `internal/app/run.go:354`, `internal/app/run_config_test.go:81`, `internal/app/run_config_test.go:107`, `internal/app/run_config_test.go:162`
- **Problem**: In spec.md, FR-005 is "never change an existing file", FR-006 is "no half-written file", FR-007 is the warning and FR-008 is the info line. Several tags swap or misuse these IDs:
  - `TestEnsureFileKeepsExisting` (keeps an existing file) is tagged FR-006; it tests FR-005.
  - `TestEnsureFileReadOnlyFolder` and `TestEnsureFileLinkFailure` (no file and no temp file after a failure) are tagged FR-005; they test FR-006.
  - `TestEnsureFileCreates` is tagged FR-005; it tests FR-001 (and FR-006 for no temp file). `TestEnsureFileTargetIsFolder` is tagged FR-006; it is closer to FR-005.
  - `var link` (`template.go:16`) is tagged FR-005; the hard link exists for FR-006 (and FR-005).
  - The `run.go:354` comment says "The first run writes the config template (FR-005, FR-006)"; creation is FR-001, and the `@spec` line omits FR-001.
  - `TestRunDaemonCreatesMissingConfig` is tagged FR-007; it tests FR-001 and FR-008 (the info line). `TestRunDaemonKeepsExistingConfig` is tagged FR-007; it tests FR-005. `TestClientsDoNotCreateConfig` is tagged FR-007; it tests the spec edge case for `status`/`search` (FR-001 "at the start of `run`").
  The code behavior is correct, but the tags break the trace from requirement to test that the project relies on.
- **Recommendation**: Re-tag: FR-001 for creation, FR-005 for "existing file unchanged", FR-006 for "no half file / no temp file", FR-007 for the warning, FR-008 for the info line. Fix the `run.go` comment to "(FR-001, FR-005, FR-006)" and add FR-001 to its `@spec` line.

### [INFO] Header text claims every line shows the default, but some lines show an example

- **Category**: Spec compliance
- **File**: `internal/config/template.toml:5`, `internal/config/template.toml:9`
- **Problem**: Line 5 says "Every line below shows the default value, or an example when there is no default." `data_dir` and `instance.name` have defaults (OS folder, host name) but show example values (`'C:\memortex-data'`, `"home-pc"`). This follows research R4 (no machine values, FR-010), but the header sentence is not exact. Also all path examples are Windows paths, so a Linux user who uncomments `data_dir` gets a path that loads but is not useful on Linux (possible usability issue; the contract allows it).
- **Recommendation**: Change line 5 to say that a line shows the default value or an example value, and that the explanation line names the default. Optionally add a Linux example in the explanation lines of the path keys.

### [INFO] A crash between the temp write and the cleanup leaves a `.config-*.tmp` file

- **Category**: Correctness
- **File**: `internal/config/template.go:73`
- **Problem**: Possible: when the process stops after `os.CreateTemp` and before the deferred `os.Remove`, a hidden `.config-*.tmp` file stays in the config folder. FR-006 holds (the config path never gets a half file), but the leftover file is never cleaned up on a later start.
- **Recommendation**: Optional. Accept it (rare, harmless), or remove stale `.config-*.tmp` files in the folder before the next create.

### [INFO] The `ErrExist` branch of the link (another writer created the file first) has no test

- **Category**: Test quality
- **File**: `internal/config/template.go:90`
- **Problem**: `link` returning `fs.ErrExist` must give `created=false, err=nil` and leave the other file unchanged. This is the race path that research R1 depends on. The `link` variable makes it easy to inject, but no test does it.
- **Recommendation**: Add a test that sets `link` to write a file at `path` and return `os.ErrExist` (or `&os.LinkError{Err: os.ErrExist}`), then check `created=false`, `err=nil`, the file content unchanged and no `*.tmp` file.

### [INFO] No test checks the header content (FR-009)

- **Category**: Test quality
- **File**: `internal/config/template_test.go:108`
- **Problem**: FR-009 requires a header that says what the file is, that `#` lines are comments, and that the daemon reads the file at start. The template has it (`template.toml:1-4`), but no test guards it, so a later edit can drop it silently.
- **Recommendation**: Add a small test that the first lines of `Template("linux")` contain "configuration file", "comments" and "reads this file at start" (or match a short golden header).

### [INFO] Host name check can give a false failure

- **Category**: Test quality
- **File**: `internal/config/template_test.go:308`
- **Problem**: Possible flaky test: the test fails when the host name (4+ characters) is a substring of the template text. A machine named, for example, `shod`, `home`, `sync` or `data` fails the test, though the template holds no machine value.
- **Recommendation**: Match the host name as a whole word, or only check for host names that do not appear in the static template text (for example compare with the embedded `templateText`, which cannot hold runtime values anyway).

### [INFO] Dead check and misleading comment in `TestTemplateKeysMatchStructs`

- **Category**: Maintainability
- **File**: `internal/config/template_test.go:191`, `internal/config/template_test.go:195`
- **Problem**: `scanTemplate` sets `table` only from a found header, so the "key %q is not inside a table block" check (line 191) can never fail. The comment on line 195 says the loop checks that a table key comes after its header and not after a later header, but the loop only checks that the header exists. The ordering rule (contract rule 2) is in fact enforced by the full-key match (a key under the wrong header becomes an unknown key), so the coverage is fine, but the code says something else.
- **Recommendation**: Remove the dead check, and change the comment to say that the ordering rule is enforced by the full-key match.

## Positives

- `EnsureFile` follows research R1 exactly: temp file in the same folder, `Sync`, close, then `os.Link`, so an existing file is never touched and a crash never leaves a half file at the config path. There is no fallback write.
- The file mode is `0o600` and the folder mode is `0o700`; the template holds no user or machine values (FR-010).
- The call in `runDaemonWith` is under the single-instance lock and after the log opens (R2), it never stops the daemon on failure (FR-007), and it does not reload the config (R3).
- The `link` package variable gives a clean, narrow seam for the link failure test.
- The template tests are strong: reflection over the `toml` tags plus a golden list, a per-key uncomment-and-load test on Windows and Linux (SC-002), and a field-by-field "template equals defaults" test (SC-003).
- The app tests check the real log records (level, message, `path`, `reason`) and that `status`, `search` and `config.Resolve` never create the file or its folder.
- Test-first order holds: T004–T006 red tests come before T007–T010.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/024-config-first-run/reviews/phase-3-workflow-kit-review.md
