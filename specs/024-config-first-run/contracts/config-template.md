# Contract: Config Template

Requirements: [spec.md](../spec.md) FR-001…FR-010. Decisions: [research.md](../research.md) R1, R4, R5.

## API (package `config`)

```go
// Template returns the config template text with the line ending for goos.
func Template(goos string) string

// EnsureFile creates the config file at path from the template when no file
// exists. It returns created=false and a nil error when a file exists.
func EnsureFile(path, goos string) (created bool, err error)
```

## Text shape (sample, not the full text)

```toml
# memortex configuration file.
# Lines that start with "#" are comments. The daemon reads this file at start.
# To change a setting, remove "# " at the start of its line and set the value.
# Restart the daemon after a change. Guide: docs/setup.md

# Data folder: database, logs, lock. Default: %LOCALAPPDATA%\memortex (Windows),
# $XDG_DATA_HOME/memortex or ~/.local/share/memortex (Linux).
# data_dir = 'C:\memortex-data'

# Local API port. 0 turns the API off. Default: 47821.
# api_port = 47821

# [instance]
# Display name of this machine in the card exchange. Default: the host name.
# name = "home-pc"

# [sync]
# Shared folder for the card exchange (for example a OneDrive folder). Not set: exchange off.
# dir = 'C:\Users\me\OneDrive\memortex-sync'
# Project slugs to import. Empty: all projects.
# import_projects = []
# Namespaces to import. Empty: all namespaces.
# import_namespaces = []
# Project slugs that this machine writes to the folder. Empty: all projects.
# export_projects = []
```

## Rules

1. Every `toml` key of `rawFile` and its table structs has exactly one `# key = value` line.
2. A table key line comes after its `# [table]` line and before the next `# [table]` line.
3. Uncommenting one key line (plus its table header line when it is in a table) gives a file that
   `config.Load` accepts and `config.Resolve` accepts on Windows and Linux.
4. The text holds no user name, no host name and no value from the environment.
5. Path examples use TOML literal strings (`'...'`), so backslashes need no escape.
