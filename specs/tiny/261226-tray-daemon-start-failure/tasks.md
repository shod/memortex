# Tasks: Tray reports a daemon that stops right after start

**Spec**: [spec.md](spec.md)

## Phase 1: Tray reports a daemon that stops right after start

- [x] T001 Add red regression tests in `internal/tray/restart_test.go` with the existing fakes and the fake clock: (a) "Start daemon" with a free lock and no `Status` answer shows one message after 10 s that names `memortex.log`; (b) the lock is held after the start and then free again: one message before the 10 s end; (c) the lock stays held and `Status` does not answer for more than 10 s: no message and the daemon item works again; (d) `Status` answers: no message; (e) "Restart daemon" where the new daemon stops at once: one message; (f) the controller stops during the check: no message. Check with `noToken`. Do not fix the behavior
- [x] T002 Implement the check after `StartDaemon` in `internal/tray/restart.go` as requirements 1-7 of the spec say: poll every `restartPoll` for at most 10 s with `c.clock`, end on a `Status` answer, on a lock that was held and is free again, on the time limit or on `ctx.Done()`; use a fixed message and log a warning when the daemon stopped
- [x] T003 Document the message in the troubleshooting part of `docs/setup.md` (what it means, where the log is, `memortex run` in a terminal) and add an entry for #50 under `[Unreleased]`, Fixed in `CHANGELOG.md`
