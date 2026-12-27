# Quickstart: validate the Claude Code collector

## Prerequisites

1. Run `mise install`.
2. Run `mise run build`.

## Automated validation

1. Run `mise run test`. The collector tests use the fixtures in
   `internal/collector/claudecode/testdata/` (research R19).
2. Run `mise run check`. All gates must pass.

Map of spec items to tests:

| Spec item | Fixture or test |
|---|---|
| US1, FR-011…FR-014 | `dialog_bugfix.jsonl`, normalization table tests |
| US1 scenario 5 | `dialog_short.jsonl` → `skipped/too_short` |
| US2 scenarios 3, 4; SC-003, SC-004 | `resume.jsonl` + `resume_appended.jsonl`, second sync without change |
| US2 scenario 5 | `partial_line.jsonl` |
| US2 scenario 6 | truncate test (file rewritten shorter) |
| US2 scenario 1; SC-001 | watcher test with a temp folder and a fake clock |
| US3; SC-005 | `run_night.jsonl` → 1 run segment ≤ 12 000 chars |
| US4 scenario 1; SC-006 | in-memory `secrets` fixture (all types of feature 003) |
| US4 scenario 2; SC-007 | delete test → `gone`, data kept |
| US4 scenario 3; SC-008 | session with cwd in `<DataDir>\llm-workdir` |
| US5; SC-009 | `garbage_5pct.jsonl`, `garbage_25pct.jsonl` |
| US5 scenario 4 | retention test with temp `settings.json` |

## Manual validation on a real machine

1. Run `memortex run` in a terminal.
2. Run `memortex status` in a second terminal.
3. Check that the source `claude-code` is in the list and that `backfill` shows "N of M sessions
   processed" during the first sync.
4. Open a Claude Code session and write one message.
5. Wait 10 seconds.
6. Open the database read-only and run:

   ```sql
   SELECT seq, kind, status, text_chars FROM segments
   WHERE item_id = (SELECT id FROM items ORDER BY updated_at DESC LIMIT 1);
   ```

7. Check that the last segment has the status `open`.
8. Write a second message in the session.
9. Check that the first segment now has the status `pending` or `skipped`.
10. Stop and start the daemon.
11. Run `memortex status`. Check that the last sync run has `segments_new = 0` when no session
    changed.

## Expected warnings

- When `%USERPROFILE%\.claude\settings.json` has no `cleanupPeriodDays` ≥ 365, `status` shows the
  `retention` warning. Set the value to `3650` and wait for the next timer run: the warning goes away.
- The daemon never writes to the Claude Code settings file.

## Change the source configuration

No UI exists before feature 009. To add a WSL root, update the row with SQL while the daemon is
stopped:

```sql
UPDATE sources SET config_json = json_set(config_json, '$.roots[#]',
  '\\wsl$\Ubuntu\home\me\.claude\projects') WHERE kind = 'claude_code';
```
