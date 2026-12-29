# Code Review: Phase 1

**Date**: 2026-12-29
**Feature**: specs/tiny/261229-doctor-codex-agents-warning
**Scope**: git diff feat/doctor-codex-agents-warning...HEAD
**Files reviewed**: 9
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The stat error branch has no test and is not in the spec

- **Category**: Test quality
- **File**: `internal/app/doctor_deps.go:255`
- **Problem**: A stat error that is not "not exist" gives the state `CodexInstructionsFound`
  (`case err != nil, ...`). `docs/setup.md` describes this behavior ("or when memortex cannot check
  the file"). No test reaches this branch. If someone removes `err != nil`, all tests still pass,
  and the check then shows a silent `OK`. Spec requirement 3 also does not name this case: it says
  that a file counts only when it is a regular file with a size above 0. In this case the `WARN`
  message states "Codex loads the global instruction file" as a fact, but memortex does not know it.
- **Recommendation**: Add a test for the branch. Move the file test into a small function that
  takes the stat function, or use a `CODEX_HOME` value that points at a regular file. Note that the
  second way works only on Unix (`ENOTDIR`); Windows returns "path not found", which is
  `fs.ErrNotExist`. Add the case to spec requirement 3 or 4.

### [INFO] An empty home folder gives a relative `.codex` path

- **Category**: Correctness
- **File**: `internal/app/doctor_deps.go:247`
- **Problem**: Possible wrong state. `doctorHome` returns `""` when no home variable is set and
  `os.UserHomeDir` fails. Then `filepath.Join("", ".codex")` is `.codex`, relative to the current
  folder of the `doctor` process. The check can show `OK` (or `WARN`) for a folder that is not the
  Codex home folder. The case is rare, and Codex itself needs a home folder.
- **Recommendation**: When `CODEX_HOME` is empty and the home folder is empty, return
  `CodexInstructionsUnknown`. Add a test with a `Getenv` that returns `""` for all keys only if
  `doctorHome` can be faked; else keep this as a known limit in a code comment.

### [INFO] The check uses the environment and the current folder of the `doctor` process

- **Category**: Correctness
- **File**: `internal/app/doctor_deps.go:244`
- **Problem**: Possible wrong state. The check reads `CODEX_HOME` from the environment of the
  `doctor` command. The daemon can run with another environment (tray start, service), so its
  `codex` command can use another folder. A relative `CODEX_HOME` is also resolved against the
  current folder of `doctor`, but the `codex` command runs in the work folder of the provider
  (`internal/carder/codexcli/codexcli.go:167`). In both cases the check can show `OK` when Codex
  loads a file. `docs/setup.md` does not state this limit.
- **Recommendation**: Add one sentence to `docs/setup.md`: the check uses `CODEX_HOME` of the
  terminal where `doctor` runs. Optionally return `CodexInstructionsUnknown` (or `Found`) for a
  relative `CODEX_HOME`.

### [INFO] `docs/setup.md` has no entry for the check in the section intro

- **Category**: Spec compliance
- **File**: `docs/setup.md:374`
- **Problem**: Spec requirement 7 asks for the sample output and "the list of checks" in
  `docs/setup.md`. The sample output and a new subsection exist, and the result counts are correct
  (6 ok, 1 warn, 1 fail, 2 skipped). But the intro of section 12 still says that the command checks
  "the daemon, the database, the agent setup and the collector". Section 12 has no list of checks,
  so the new check is not in a list.
- **Recommendation**: Add the LLM provider and the Codex instruction file to the intro sentence,
  or change the spec text to match the document.

## Positives

- All report texts are constants. The check uses only `os.Stat`; it does not read the file, write
  to the database or start a program. No path or file text goes to the report or to a log.
- The end-to-end test asserts that the text report and the JSON report contain neither the file
  text, the file name nor the folder name. It also proves exit code 0 against a real daemon.
- The zero value of `CodexInstructionsState` is `Unknown`, so a state that nobody set gives `SKIP`,
  not `OK`. A test covers a state out of range.
- The tests fail when `buildDoctorDeps` does not set the function: a nil function gives
  `the check is not available`, and each end-to-end case expects another message.
- The tests do not read the real home folder: the command gets a fake `Getenv`. The one test that
  changes the process environment uses `t.Setenv` and restores the memory limit. The embedded
  daemon uses missing provider commands.
- Edge cases have tests: empty files, a folder with the file name, only the override file,
  `CODEX_HOME` wins over the home folder, another provider, another schema version.
- `os.Stat` follows a symlink, so a link to a non-empty file counts and a broken link does not.
  This matches what Codex can load.
- The new unit tests pass (`go test ./internal/doctor/ -run CodexInstructions`). The full test
  suite did not run in this review.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/tiny/261229-doctor-codex-agents-warning/reviews/phase-1-workflow-kit-review.md
