# Manual Check: Manual Notes and Memory CLI (T028)

Steps: [quickstart.md](../quickstart.md). Platform: Windows 11, PowerShell. Date: 2026-11-15.
Binary: `bin/memortex.exe` from branch `022-manual-notes-cli`.

Legend: ✅ pass · ❌ fail · ⏳ not run yet.

## 1. Record a decision (US1)

- ✅ 1.1–1.2 `note --decision --reason "out of scope" "We keep FTS5 only"` stored decision #4004
  in project `memortex` (source `manual`, reason `out of scope`).
- ✅ 1.3 The same command again prints `Already saved: decision #4004 in project memortex.`
  and exits with code 0.
- ✅ 1.4 `search FTS5 only` returns #4004 as the first result.

## 2. Secrets are masked (US1, SC-004)

- ✅ 2.1 `note --json "manual check T028: token ghp_<36 fake characters>"` stored note #4012.
- ✅ 2.2 `card 4012` shows `[REDACTED:github_token]` in the title, the summary and the source.
  The output has no token text.

## 3. Daemon stopped (US1)

- ✅ 3.2 `note` without the daemon prints
  `the brain daemon does not run; start it. The note was not saved` and exits with code 1.
- ✅ 3.3 `decisions` and `search` work without the daemon.

## 4. CLI equals MCP (US2, SC-002)

- ✅ `decisions --limit 10` and the MCP tool `get_decisions` (project `memortex`, limit 10) return
  the same card ids in the same order: #4004, #4002, #4001, #3992, #3992, #3986, #3986, #3985,
  #3984, #3983.

## 5. SessionStart hook (US3)

The hook came from a temporary settings file (`claude -p --settings <file>`), with the Windows
command form of `docs/session-start-hook.md`. The user settings did not change.

- ✅ A session in the project folder sees decisions #4004 … #3983 without `--project`.
  The hook runs in the working folder of the session, so the project comes from that folder.
- ✅ No project (home folder, `C:\`): `decisions: no project; use --project <slug>`, exit 2.
- ✅ No decisions (`--project english`): `no recorded decisions for english`, exit 0.
- ✅ No store (empty `--data-dir`): `store not found: <path>`, exit 1.
- ✅ A failed hook (exit 2) does not block the session. The session answers and has no hook text.
- ❌ → fixed. A folder that is not a known project (for example `noproj`) gives
  `unknown project "noproj"; known projects: ...` and exit 1. The guide did not name this case.
  The guide now has an "Unknown project" item.

## Result

All steps pass. One gap in `docs/session-start-hook.md` was found and fixed. T028 is done.
