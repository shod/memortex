# Installation

memortex is four programs. You need only `memortex`. The other three are optional interfaces.

| Program | What it does |
|---|---|
| `memortex` | The background daemon, the CLI and the MCP server (`memortex mcp`). |
| `memortex-tui` | The terminal interface. |
| `memortex-panel` | The local web panel on `127.0.0.1`. |
| `memortex-tray` | The tray icon with a menu. Not on macOS yet. |

Release builds:

| System | CPU | Programs | Status |
|---|---|---|---|
| Windows 10/11 | amd64 (x64) | all four | supported |
| Linux | amd64 (x86_64) | all four | supported |
| macOS | arm64 (Apple Silicon) | `memortex`, `memortex-tui`, `memortex-panel` | preview |

For other systems and CPUs, [build from source](#build-from-source).

## Before you start

- The daemon reads the session history of Claude Code and Codex, and your Markdown folders.
- Prepare one of these three to make the search cards:
  - The `claude` command from [Claude Code](https://claude.com/claude-code), signed in with your
    Claude login. This is the default (`claude-cli`).
  - An Anthropic API key in the `ANTHROPIC_API_KEY` variable (`anthropic-api`).
  - The `codex` command, signed in with your Codex (ChatGPT) login (`codex-cli`).
- The provider decides where the masked text goes. To use another provider than the default, read
  the warning in [First start](#first-start) before you start the daemon. See also
  [LLM for cards](https://github.com/shod/memortex/blob/main/README.md#llm-for-cards).
- Use the latest stable release. A tag with `-rc` (for example `v0.2.0-rc1`) is a pre-release
  for tests. The install scripts and the package managers ignore pre-releases.

## Windows

Use one of the three ways. Option A is the easiest to upgrade.

### Option A: Scoop

[Scoop](https://scoop.sh) is a package manager for Windows. It needs no administrator rights.

1. Add the memortex bucket (a list of Scoop packages):

   ```powershell
   scoop bucket add shod https://github.com/shod/scoop-bucket
   ```

2. Install the package:

   ```powershell
   scoop install shod/memortex
   ```

### Option B: install script

The script downloads the release zip and checks its SHA-256 checksum. Then it puts the programs in
`%LOCALAPPDATA%\Programs\memortex` and adds this folder to the user PATH.

1. Open PowerShell. Administrator rights are not necessary.
2. Run the script:

   ```powershell
   irm https://raw.githubusercontent.com/shod/memortex/main/scripts/install.ps1 | iex
   ```

3. Open a new terminal, so it reads the new PATH.

To install a specific version, set `$env:MEMORTEX_VERSION = "v0.1.0"` before step 2.
To use another folder, set `$env:MEMORTEX_INSTALL_DIR`.

### Option C: zip archive

1. Open the [latest release](https://github.com/shod/memortex/releases/latest).
2. Download `memortex_<version>_windows_amd64.zip` and `checksums.txt`.
3. Check the checksum. The result must be the same as the line for the zip in `checksums.txt`:

   ```powershell
   Get-FileHash .\memortex_<version>_windows_amd64.zip -Algorithm SHA256
   ```

4. Extract the zip to a folder, for example `%LOCALAPPDATA%\Programs\memortex`.
5. Remove the "downloaded from the internet" mark from the programs:

   ```powershell
   Get-ChildItem "$env:LOCALAPPDATA\Programs\memortex\*.exe" | Unblock-File
   ```

6. Add the folder to the user PATH:

   ```powershell
   $dir = "$env:LOCALAPPDATA\Programs\memortex"
   [Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
   ```

7. Open a new terminal.

## macOS (preview)

macOS support is a preview. Feature 021 adds the full support. Until then:

- There is no `memortex-tray`. Use `memortex-tui` or `memortex-panel`.
- The config is in `~/.config/memortex/` and the data is in `~/.local/share/memortex/`.
  Feature 021 moves them to `~/Library/Application Support/memortex/`.
- `install-autostart` does not work yet.

The programs are not signed by Apple. Homebrew and the install script remove the quarantine
attribute, so Gatekeeper does not block the programs.

### Option A: Homebrew

1. Install the cask (a Homebrew package with ready programs):

   ```bash
   brew install --cask shod/tap/memortex
   ```

### Option B: install script

The script downloads the release archive and checks its SHA-256 checksum. Then it puts the
programs in `~/.local/bin`.

1. Run the script:

   ```bash
   curl -fsSL https://raw.githubusercontent.com/shod/memortex/main/scripts/install.sh | sh
   ```

2. If the script says that `~/.local/bin` is not in PATH, add this line to `~/.zshrc`:

   ```bash
   export PATH="$HOME/.local/bin:$PATH"
   ```

3. Open a new terminal.

To install a specific version, run `export MEMORTEX_VERSION=v0.1.0` before step 1.
To use another folder, set `MEMORTEX_INSTALL_DIR`.

### Option C: archive

1. Download `memortex_<version>_darwin_arm64.tar.gz` and `checksums.txt` from the
   [latest release](https://github.com/shod/memortex/releases/latest).
2. Check the checksum: `shasum -a 256 memortex_<version>_darwin_arm64.tar.gz`.
3. Extract the archive: `tar -xzf memortex_<version>_darwin_arm64.tar.gz`.
4. Move `memortex`, `memortex-tui` and `memortex-panel` to a folder in PATH, for example `~/.local/bin`.
5. Remove the quarantine attribute:

   ```bash
   xattr -d com.apple.quarantine ~/.local/bin/memortex*
   ```

## Linux

### Option A: install script

1. Run the script:

   ```bash
   curl -fsSL https://raw.githubusercontent.com/shod/memortex/main/scripts/install.sh | sh
   ```

2. If the script says that `~/.local/bin` is not in PATH, add this line to `~/.bashrc`:

   ```bash
   export PATH="$HOME/.local/bin:$PATH"
   ```

3. Open a new terminal.

The same `MEMORTEX_VERSION` and `MEMORTEX_INSTALL_DIR` variables work here.

### Option B: archive

1. Download `memortex_<version>_linux_amd64.tar.gz` and `checksums.txt` from the
   [latest release](https://github.com/shod/memortex/releases/latest).
2. Check the checksum: `sha256sum --ignore-missing -c checksums.txt`.
3. Extract the archive: `tar -xzf memortex_<version>_linux_amd64.tar.gz`.
4. Move the four `memortex*` programs to a folder in PATH, for example `~/.local/bin`.

`memortex-tray` needs a desktop with a system tray (StatusNotifierItem). On a server, use only
`memortex` and `memortex-tui`.

## Build from source

Use this way for other systems and CPUs, or to change the code. You need
[mise](https://mise.jdx.dev) and git. mise installs the pinned Go version.

1. Clone the repository:

   ```bash
   git clone https://github.com/shod/memortex.git
   cd memortex
   ```

2. Install the tools: `mise install`.
3. Build the programs: `mise run build`. The programs are in `bin/`.

Windows developer setup (git hooks, Spec Kit, checks): [`setup.md`](https://github.com/shod/memortex/blob/main/docs/setup.md).

## Check the install

1. Run `memortex version`. The output shows the version, for example
   `memortex 0.1.0 (abc1234, 2026-11-19T10:00:00Z)`.
2. If the command is not found, open a new terminal. Then check PATH.

## First start

> **Warning:** to use another provider than `claude-cli`, set it before the first start. Without the
> `[llm] provider` key, a new daemon uses `claude-cli`. If the `claude` command is installed, the
> daemon then sends text to Anthropic.
>
> The config file does not exist before the first start. Create it at the path in the table below,
> with these lines. Replace `codex-cli` with your provider (`anthropic-api` or `codex-cli`):
>
> ```toml
> [llm]
> provider = "codex-cli"
> ```
>
> The first card call then goes to this provider. To change the provider later, read
> [LLM for cards](https://github.com/shod/memortex/blob/main/README.md#llm-for-cards).

1. Start the daemon: `memortex run`. On the first start, the daemon creates the database. It also
   creates the config file with comments, if the file does not exist. With the default config, it
   then reads the Claude Code and Codex history and makes cards with the selected provider. The
   default is `claude-cli`.
2. In a second terminal, check the state: `memortex status`.
3. Connect the MCP server to your agent: [`mcp-setup.md`](https://github.com/shod/memortex/blob/main/docs/mcp-setup.md).
4. Optional, Windows only: turn on autostart at login with `memortex install-autostart`.
5. Optional: open an interface: `memortex-tui`, `memortex-panel` or `memortex-tray`.

Default paths:

| What | Windows | Linux and macOS (preview) |
|---|---|---|
| Config | `%APPDATA%\memortex\config.toml` | `~/.config/memortex/config.toml` |
| Data (`memortex.db`, `logs/`) | `%LOCALAPPDATA%\memortex\` | `~/.local/share/memortex/` |

`MEMORTEX_CONFIG` and `MEMORTEX_DATA_DIR` override these paths. On Linux and macOS,
`XDG_CONFIG_HOME` and `XDG_DATA_HOME` also change them.

## Upgrade

Warning: a new binary on disk does not change a running daemon. A running process keeps the old
code until it restarts. Restart the daemon after the upgrade.

Warning: on Windows, a running program cannot be replaced. Stop the daemon and the interfaces
before an upgrade.

Warning: closing `memortex-tray` does not stop the daemon. The tray "Exit" item closes only the
tray.

Warning: each agent session (Claude Code, Codex, Claude Desktop) starts its own
`memortex mcp` process. On Windows, this process also keeps `memortex.exe` locked.
`memortex stop` does not stop these processes, so the agents keep the memortex tools.
`taskkill` and `pkill` also end these processes, and the agents lose the memortex tools.

`memortex stop` asks the running daemon to stop through the local API. Then it waits until the
daemon stops. The longest wait is 3 x `shutdown_timeout` + 25 s. Release 0.1.0 does not have
this command. If your installed version is 0.1.0, use another way in step 1.

| Exit code | Meaning |
|---|---|
| 0 | The daemon stopped. The command prints `memortex stopped`. |
| 5 | No daemon runs. The command prints `memortex is not running`. |
| 1 | The daemon still runs, or its state is unknown. |
| 2 | The command line has wrong arguments. |

Exit code 1 has these causes: the API is off, the API rejects the token, the time limit ends, or
you cancel the command. The command does not work with `api_port = 0`, because this value turns
off the API.

1. Stop the daemon: run `memortex stop`. If the command cannot stop the daemon, use one of these
   ways:
   - Press `Ctrl+C` in the terminal where the daemon runs.
   - Windows: end the process in Task Manager, or run `taskkill /IM memortex.exe /F`.
   - Linux and macOS: run `pkill -x memortex`.
2. Close `memortex-tray`, `memortex-tui` and `memortex-panel`.
3. Close the agent sessions that use the memortex MCP server.
4. Run `memortex status`. Check that the `running` line shows `false`.
5. Copy `memortex.db` from the data folder to a safe place. Also copy `memortex.db-wal` and
   `memortex.db-shm`, if they exist. These files are your backup. The folder paths are in the
   [Default paths](#first-start) table.
6. Upgrade with the same way that you used to install:
   - Scoop: `scoop update memortex`
   - Homebrew: `brew upgrade --cask memortex`
   - Install script: run the same command again.
   - Archive: replace the programs with the new ones.
7. Run `memortex version`. Check the new version. This is the binary on disk.
8. Start the daemon again: `memortex run`, the tray, or autostart at login.
9. Run `memortex status`. Check that `version` shows the new version. This is the running daemon.
   If it shows the old version, the old daemon still runs. Stop it and start it again.
10. Start the agent sessions again. They start the new MCP server.

The daemon updates the database schema on start. Your data and config stay.

An older version cannot open the upgraded database when the new version changed the database
schema. To go back to the previous version, follow
the rollback steps in
[`release-policy.md`](https://github.com/shod/memortex/blob/main/docs/release-policy.md).

## Uninstall

1. Stop the daemon: run `memortex stop`. If the command cannot stop the daemon, use another way
   from step 1 of [Upgrade](#upgrade).
2. Close `memortex-tray`, `memortex-tui` and `memortex-panel`.
3. Close the agent sessions that use the memortex MCP server.
4. On Windows, turn off autostart: `memortex uninstall-autostart`.
5. Remove the programs:
   - Scoop: `scoop uninstall memortex`
   - Homebrew: `brew uninstall --cask memortex`
   - Install script on Windows: delete `%LOCALAPPDATA%\Programs\memortex` and remove it from
     the user PATH.
   - Install script on Linux and macOS: delete `~/.local/bin/memortex*`.
6. Optional: delete the config and data folders from [the table above](#first-start).

Warning: step 6 deletes all cards. Do it only if you do not need them.

## Troubleshooting

### Windows: "Windows protected your PC" (SmartScreen)

The programs are not signed with a code certificate. Click "More info", then "Run anyway".
The install script and Scoop remove the "downloaded from the internet" mark, so this window
usually does not show.

### Windows: antivirus blocks or deletes the program

Some antivirus programs block new unsigned Go programs. Do not turn off the antivirus. Check the
file against `checksums.txt`. Then add an exception for the install folder only, or
[build from source](#build-from-source).

### macOS: "cannot be opened because the developer cannot be verified"

Remove the quarantine attribute: `xattr -d com.apple.quarantine "$(command -v memortex)"`.
Do the same for `memortex-tui` and `memortex-panel`.

### `memortex run` says that the daemon already runs

Only one daemon runs for one data folder. Exit code `4` means that another daemon already
runs. Check it with `memortex status`.

### No cards appear

1. Run `memortex status`. Check the `provider:` line, the `carder:` line, the queue and the
   `Quality:` line.
2. For `claude-cli`, run `claude --version`. The command must work in the same terminal as the
   daemon. For `codex-cli`, run `codex --version` there.
3. Run `memortex doctor --llm`. It tests the provider that the next daemon start will use. It makes one small call. The call uses
   the limits of your plan or costs a small amount of money.
4. Read the log in the `logs/` folder of the data folder.

These states are specific to `codex-cli`:

| State | What to do |
|---|---|
| `not_ready — codex command not found` | Install Codex, or select another provider. |
| `not_ready — sign in to Codex: run codex login` | Run `codex login`. |
| Paused after a usage limit | Wait, or select another provider. The pause belongs to the provider that reported the limit. |

In the two `not_ready` states, the text segments wait. memortex does not mark them as failed.
