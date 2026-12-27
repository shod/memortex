# Release policy

This page explains how memortex versions work, what a release candidate is, and how to
upgrade and roll back safely.

## Versions

memortex uses [Semantic Versioning](https://semver.org/).

- A stable release has the tag `vX.Y.Z`. Example: `v0.1.0`.
- A release candidate (RC) has the tag `vX.Y.Z-rcN`. Example: `v0.2.0-rc1`.

Before version 1.0:

- A minor version (`0.Y.0`) can have breaking changes.
- A patch version (`0.Y.Z`) has only fixes.

[`CHANGELOG.md`](../CHANGELOG.md) lists the breaking changes. Read it before you upgrade.

## Stable releases and release candidates

A release candidate is a test build before a stable release. GoReleaser (the release tool)
marks every tag with a suffix as a GitHub pre-release (`prerelease: auto` in `.goreleaser.yaml`).

For a pre-release, GoReleaser does not update the Scoop manifest or the Homebrew cask.
So Scoop and Homebrew users get only stable releases.

To test a release candidate, download the archive from its GitHub release page.

## Support

Only the latest stable release gets fixes. See [`SECURITY.md`](../SECURITY.md).

## Check the version

The binary on disk and the running daemon can have different versions.

- Run `memortex version` to see the version of the binary on disk.
  Example output: `memortex 0.1.0 (abc1234, 2026-11-19T10:00:00Z)`.
- Run `memortex status` to see the `version` of the running daemon.
  The local API `GET /status` returns the same `version` field.

If the two versions differ, the old daemon still runs.

A local build without a tag shows `dev`. The build sets the version with
`-ldflags -X github.com/shod/memortex/internal/version.Version=...`.
GoReleaser uses the tag. `mise run build` uses `git describe --tags --always --dirty`.

## Where the data is

| Item | Windows | Linux and macOS |
| --- | --- | --- |
| Database `memortex.db` | `%LOCALAPPDATA%\memortex\` | `~/.local/share/memortex/` |
| Config `config.toml` | `%APPDATA%\memortex\` | `~/.config/memortex/` |

`MEMORTEX_DATA_DIR` overrides the data folder.

## Upgrade

Warning: replacing the binary does not change a running daemon. A running process keeps the
old code until it restarts. On Windows, you cannot replace a running program at all.

The daemon updates the database schema when it starts. An older binary refuses a database
with a newer schema (error "schema version is newer than this build"). So make a backup first.

The steps for each install method are in [`installation.md`](installation.md) (section "Upgrade").
The short form is:

Warning: closing `memortex-tray` does not stop the daemon.

Warning: each agent session (Claude Code, Codex, Claude Desktop) starts its own
`memortex mcp` process. On Windows, this process also keeps `memortex.exe` locked.
`memortex stop` does not stop these processes, so the agents keep the memortex tools.
`taskkill` and `pkill` also end these processes, and the agents lose the memortex tools.

`memortex stop` exits with code 0 when the daemon stopped, and with code 5 when no daemon runs.
It exits with code 1 when the daemon still runs or its state is unknown. It exits with code 2
for wrong arguments. It uses the local API, so it does not work with `api_port = 0`. Release
0.1.0 does not have this command.

1. Stop the daemon: run `memortex stop`. If the command cannot stop the daemon, press `Ctrl+C`
   in its terminal, or end the process. On Windows, use Task Manager or
   `taskkill /IM memortex.exe /F`. On Linux and macOS, run `pkill -x memortex`.
2. Close the interfaces (`memortex-tray`, `memortex-tui`, `memortex-panel`).
3. Close the agent sessions that use the memortex MCP server.
4. Run `memortex status`. Check that the `running` line shows `false`.
5. Copy `memortex.db` to a safe place. Also copy `memortex.db-wal` and `memortex.db-shm`, if they
   exist. These files are your backup.
6. Upgrade the binary the same way you installed it.
7. Run `memortex version`.
8. Start the daemon with the process that owns it: a terminal, the tray, or autostart at login.
9. Run `memortex status`. Check that `version` is the new version.
10. Start the agent sessions again. They start the new MCP server.

## Roll back

Warning: an older binary cannot open a database that a newer version changed.
You need the database copy from before the upgrade.

Warning: with Scoop or Homebrew, the next `scoop update` or `brew upgrade` installs the new
version again. Skip those updates until you want the new version.

1. Stop the daemon: run `memortex stop`. If the command cannot stop the daemon, or your version
   does not have it, press `Ctrl+C` in its terminal, or end the process. On Windows, use Task
   Manager or `taskkill /IM memortex.exe /F`. On Linux and macOS, run `pkill -x memortex`.
2. Close the interfaces (`memortex-tray`, `memortex-tui`, `memortex-panel`).
3. Close the agent sessions that use the memortex MCP server.
4. Run `memortex status`. Check that the `running` line shows `false`.
5. Download the archive of the previous version from its GitHub release page.
6. Replace the programs with the files from the archive.
7. Replace the database files with the backup copies. Delete a `memortex.db-wal` or
   `memortex.db-shm` that is not in the backup.
8. Start the daemon.
9. Run `memortex status`. Check that `version` is the previous version.
10. Start the agent sessions again.

Cards made after the backup are lost. The daemon collects the sessions again from the source
files that still exist.
