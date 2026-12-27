# Research: Config File on First Run and Locations Info

## R1. Write without overwrite and without a half file

- **Decision**: Write the template to a temp file in the target folder (`os.CreateTemp`), `Sync`
  and close it, then `os.Link(tmp, path)`. `os.Link` fails with `ErrExist` when the target exists,
  so an existing file is never touched. Remove the temp file in every case. When `os.Link` fails
  with an error other than `ErrExist` (for example a file system without hard links), return the
  error. The daemon logs the warning of FR-007 and runs with the defaults. There is no fallback
  write.
- **Rationale**: `os.Rename` replaces an existing file on Windows (`MoveFileEx` with
  `MOVEFILE_REPLACE_EXISTING`) and on Linux, so it breaks FR-005. `O_EXCL` can leave a half file
  after a crash (FR-006). A hard link is atomic on NTFS, ext4 and APFS. The config folder is in the
  user profile, so a file system without hard links is rare; the warning names the path, so the
  user can create the file by hand.
- **Alternatives considered**: `O_EXCL` only or as a fallback (half file risk, breaks FR-006);
  rename with a check before it (race); a lock file (more code, the single-instance lock already
  blocks two daemons).

## R2. When and where the daemon creates the file

- **Decision**: In `runDaemonWith`, after the single-instance lock and the log file are ready, and
  only for `run`. The resolved `cfg.ConfigPath` is used, so `--config` and `MEMORTEX_CONFIG` work.
- **Rationale**: The lock prevents two writers. The log must exist for the info line (FR-008) and
  the warning (FR-007). Commands like `status` and `search` must not create files (spec edge case).
- **Alternatives considered**: in `config.Resolve` (every command and every client would write a
  file); in `runCommand` before the lock (two daemons could race, no log yet).

## R3. No reload after the write

- **Decision**: The daemon keeps the `Config` it resolved before the write.
- **Rationale**: The template has no active setting, so it loads to the same `Config` as no file
  (FR-003). A test guards this.

## R4. Template content and key coverage

- **Decision**: A static file `internal/config/template.toml`, embedded with `//go:embed`. Every key
  is a comment line `# key = value` with the default (or an example when there is no default),
  after one or more explanation lines that start with `#` and a space. Tables (`[projects]`, `[export]`, `[instance]`,
  `[sync]`) are also commented (`# [sync]`), so the file has no active table. A reflection test walks
  the `toml` tags of `rawFile` and its table structs and fails when a key has no example line. A
  second test removes the `#` and the space from one key line (and its table header) at a time and loads the result.
- **Rationale**: A static file is easy to read and review. The tests keep it in step with the code.
  Default values like `%LOCALAPPDATA%\memortex` stay as text in an explanation line; the example
  line for `data_dir` shows a sample path, so the file has no machine values (FR-010).
- **Alternatives considered**: generate the text from struct tags (less readable, needs doc strings
  in code); write the real default paths of the machine (leaks the user name into a file that the
  user may share).

## R5. Line endings

- **Decision**: Write the template with `\n`. On Windows write `\r\n`.
- **Rationale**: Notepad and other Windows editors show CRLF files best; the TOML parser accepts
  both (constitution X).

## R6. Info values in GET /status

- **Decision**: A new object `info` in `apiproto.Status` (type `DaemonInfo`). The exchange block stays
  as it is; `info.sync_dir` adds the folder, and `info.instance_name` is set also when the exchange
  is off.
- **Rationale**: The TUI and the panel already fetch `GET /status`, so no new endpoint and no new
  client call are needed (PRD FR-76). The existing `log_dir` stays for old clients.
- **Alternatives considered**: a new endpoint `GET /info` (one more call and route); reading the
  config in the clients (breaks FR-014 and PRD FR-76).

## R7. Where the clients show the block

- **Decision**: TUI: a toggle key `i` on the status screen shows the info block in place of the
  warnings area. Panel: a "Files and locations" block on the settings page.
- **Rationale**: The status screen has little free height; a toggle keeps the main view the same.
  The settings page is where a user goes to change the configuration.
- **Alternatives considered**: a new TUI screen (more navigation code); the panel summary page (it is
  already full).
