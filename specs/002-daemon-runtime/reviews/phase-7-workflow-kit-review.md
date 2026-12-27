# Code Review: Phase 7

**Date**: 2026-11-05
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (T038–T041, User Story 5 — autostart at Windows login)
**Files reviewed**: 10
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 2 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A non-default data folder from the config file gets the plain value name `memortex`

- **Category**: Correctness
- **File**: `internal/app/autostart.go:68`
- **Problem**: `autostartTarget` passes `isDefault = o.DataDir == ""`. `o.DataDir` holds only the flag or the `MEMORTEX_DATA_DIR` value. When the data folder comes from `data_dir` in a config file (for example `install-autostart --config test.toml`), the value name is `memortex`. That is the same name as the real default install, so the test copy overwrites the real record. Research R5 adds the hash exactly to stop this ("so a test copy does not overwrite the real one"). data-model.md says the plain name is only for "the default data folder". `status` and `uninstall-autostart` use the same rule, so they also look at the wrong record.
- **Recommendation**: Decide "default" by comparing the resolved `Config.DataDir` with the default data folder from `config.DefaultPaths` (cleaned, case-insensitive). Add a test with `data_dir` set in a config file and no flag or env.

### [WARNING] The value-name hash uses the data folder as given, not the absolute path

- **Category**: Correctness
- **File**: `internal/app/autostart.go:68`
- **Problem**: `ValueName` hashes `e.Config.DataDir`. `config.Resolve` does not make this path absolute (`internal/config/config.go:262`). `install-autostart --data-dir data` and `uninstall-autostart --data-dir D:\x\data` point to the same folder but get different value names, so the uninstall reports "not installed" and the record stays. Also, `--data-dir data` from two different working folders gives the same name for two different folders. The command line itself uses `absPath` (line 108), so the name and the command do not agree.
- **Recommendation**: Hash the absolute path: `platform.ValueName(absPath(e.Config.DataDir), ...)`. Add a test where a relative and an absolute form of one folder give the same name.

### [INFO] Possible broken argument when a path ends with a backslash

- **Category**: Correctness
- **File**: `internal/platform/autostart.go:83`
- **Problem**: Possible: `Command` wraps each path in quotes with no escaping. `filepath.Abs` keeps the trailing backslash of a drive root, so `--data-dir D:\` gives `--data-dir "D:\"`. Under Windows command-line parsing rules, `\"` is an escaped quote, so the `run` process can get a wrong `--data-dir` value.
- **Recommendation**: Double a trailing backslash before the closing quote (as `syscall.EscapeArg` does), or reject a drive root. Add a `Command` test case for `D:\`.

### [INFO] `install-autostart` fails when the Run key does not exist

- **Category**: Correctness
- **File**: `internal/platform/autostart_windows.go:35`
- **Problem**: Possible: `Install` uses `registry.OpenKey`. On a fresh or cleaned profile the `HKCU\...\Run` key can be missing, and the command then fails with a raw registry error.
- **Recommendation**: Use `registry.CreateKey` in `Install` (it opens the key when it exists). Keep `OpenKey` in `Uninstall` and `Status`, and map a missing key to "not installed".

### [INFO] `uninstall-autostart` needs a valid config file

- **Category**: Correctness
- **File**: `internal/app/cli.go:146`
- **Problem**: `uninstall-autostart` has `needsConfig: true`. A config file with an error stops the command with exit 3, so the user cannot remove the autostart record until the config is fixed. The contract table says the command has no store access, and it does not mention a config dependency.
- **Recommendation**: Accept this as a known limit and write it in quickstart, or allow uninstall when only the default value name is needed (no flag, no env).

### [INFO] A Windows test writes a real, existing exe to the Run key

- **Category**: Test quality
- **File**: `internal/platform/autostart_windows_test.go:135`
- **Problem**: `missingCommand` says "nothing can start at login even if cleanup fails". `TestAutostartStatus` breaks that promise: it registers the test binary itself (`os.Executable()`) with `run`. If the test process is killed before `t.Cleanup`, the next login starts the test binary.
- **Recommendation**: Check `TargetExists` with a harmless existing file that is not an executable program (for example a temp file with an `.exe` name in `t.TempDir()`), or remove the value right after the check.

### [INFO] Some error paths of `installAutostartCommand` have no test

- **Category**: Test quality
- **File**: `internal/app/autostart.go:102`
- **Problem**: No test covers a failing `Executable()` (exit 1, `find program path` message). No test covers `uninstall-autostart` with a hashed value name or with a non-`ErrNotInstalled` registry error.
- **Recommendation**: Add table cases with a failing `Executable` fake, an `--data-dir` override for uninstall, and a generic uninstall error.

## Positives

- Outputs and exit codes match contracts/cli.md exactly ("autostart installed: <name>", "autostart removed: <name>", "autostart not installed", stderr "autostart: not supported on this platform", exit 1).
- Overrides go into the command only when the user gave them, as a flag or env value. Relative paths become absolute, because the logon start has another working folder.
- A clean split: pure `ValueName` / `Command` in `platform`, build-tagged registry and "unsupported" implementations, and a fake `Autostart` plus `Executable` injection in `cmdEnv`. So app tests never touch the registry.
- The Windows tests use random value names, `t.Cleanup` that deletes straight from the registry, and fake exe paths in most cases.
- The T021 `noAutostart` stub is removed, and `status` now reports the real record, with "unsupported" mapped to `supported=false` and no error.
- `ValueName` tests pin the hash, with case-insensitive and Cyrillic cases.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/002-daemon-runtime/reviews/phase-7-workflow-kit-review.md
