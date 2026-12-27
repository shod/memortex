---

description: "Task list for feature 024: config file on first run and locations info"
---

# Tasks: Config File on First Run and Locations Info

**Input**: Design documents from `/specs/024-config-first-run/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (the template and
`EnsureFile`). SC-002 and SC-003 need template tests; SC-005 needs client tests.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1, US2)

## Path Conventions

Single Go module. Packages in `internal/`, binaries in `cmd/`, docs in `docs/`.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: API stubs and fixtures, so the red tests of the stories compile

- [x] T001 Add stubs in `internal/config/template.go`: `func Template(goos string) string` (returns "") and `func EnsureFile(path, goos string) (created bool, err error)` (returns false, nil), with doc comments from `contracts/config-template.md`. Add an empty `internal/config/template.toml` and the `//go:embed template.toml` variable.
- [x] T002 [P] Create `internal/config/testdata/template_keys.txt`: the expected key list, one per line as `table.key` or `key` (`data_dir`, `log_level`, `log_max_size_mb`, `log_max_files`, `shutdown_timeout`, `api_port`, `panel_port`, `projects.worktree_roots`, `export.obsidian_dir`, `instance.name`, `sync.dir`, `sync.import_projects`, `sync.import_namespaces`).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The shared wire type that the API and both clients use

- [x] T003 Add `type DaemonInfo struct` to `internal/apiproto/types.go` with the fields of `data-model.md` (`config_path` string, `config_exists` bool, `data_dir` string, `log_path` string, `token_path` string, `api_port` int, `instance_name` string, `sync_dir` string with `omitempty` — "omitted when empty (exchange off)"), and the field `Info *DaemonInfo \`json:"info,omitempty"\`` in `Status`. Extend the golden JSON test of `Status` in `internal/apiproto` if one exists.

**Checkpoint**: `go build ./...` passes; stories can start.

---

## Phase 3: User Story 1 - The config file exists after the first start (Priority: P1) 🎯 MVP

**Goal**: `run` creates a commented config file when none exists, and never changes an existing one.

**Independent Test**: Start the daemon with a config path that does not exist; the file exists, all
lines are comments, and the status is the same as with no file (quickstart §2).

### Tests for User Story 1 (write first, they must fail)

- [x] T004 [P] [US1] Write template tests in `internal/config/template_test.go`: (a) every non-empty line of `Template("linux")` starts with `#`; (b) `Template("windows")` uses `\r\n` and `Template("linux")` uses `\n` only (research R5); (c) a reflection walk of the `toml` tags of `rawFile`, `rawProjects`, `rawExport`, `rawInstance`, `rawSync` equals `testdata/template_keys.txt`, and each key has exactly one `# key = value` line, inside its `# [table]` block (contract rules 1–2); (d) for each key, uncomment only that line and its table header, write the file to `t.TempDir()`, and `Load` plus `Resolve` (goos `windows` and `linux`, fake env) return no error (FR-004, SC-002); (e) `Resolve` with the full template file equals `Resolve` with no file, field by field (FR-003, SC-003); (f) the text has no value from the test env (set `USERNAME`/`USER` to a marker and check it is absent) (FR-010).
- [x] T005 [P] [US1] Write `EnsureFile` tests in `internal/config/template_test.go`: missing folder and file → folder and file created, `created=true`, content equals `Template(runtime.GOOS)`; existing file with own text → unchanged, `created=false`; existing empty file → unchanged; target is a folder → error; read-only folder (skip on Windows when chmod has no effect) → error and no file; a link failure (inject it through a package-level `link = os.Link` variable) → error, no file at the path; in all cases no `*.tmp` file stays in the folder (FR-005, FR-006); path with spaces and non-Latin letters works.
- [x] T006 [P] [US1] Write app tests in `internal/app/run_config_test.go`: `runDaemonWith` with a missing config path creates the file and logs one info line `config file created` with `path`; with an existing file it logs nothing about the config; when `EnsureFile` fails (config path under a file, not a folder) it logs one warning `config file not created` with `path` and `reason` and the daemon reaches "ready" (FR-007, FR-008). Check that `status`, `search` and the clients' `config.Resolve` do not create the file (spec edge case).

### Implementation for User Story 1

- [x] T007 [US1] Write `internal/config/template.toml` per `contracts/config-template.md`: header (FR-009), one explanation block and one `# key = value` line per key in `testdata/template_keys.txt`, defaults from `config.go` constants (`api_port` 47821, `panel_port` 47822, `log_level` "info", `log_max_size_mb` 10, `log_max_files` 5, `shutdown_timeout` "10s"), path examples as TOML literal strings, no machine values (research R4). Store it with LF line endings; add `internal/config/template.toml text eol=lf` to `.gitattributes` if the repo uses one.
- [x] T008 [US1] Implement `Template(goos)` in `internal/config/template.go`: return the embedded text, with `\r\n` for `windows` (research R5). Make T004 green.
- [x] T009 [US1] Implement `EnsureFile(path, goos)` in `internal/config/template.go` per research R1: `os.Stat` → exists: return false, nil; `os.MkdirAll(dir, 0o700)`; `os.CreateTemp(dir, ".config-*.tmp")`, write, `Sync`, close; `os.Link(tmp, path)` (`ErrExist` → false, nil); any other link error → return the error (no fallback write, FR-006); always remove the temp file. File mode `0o600`. Make T005 green.
- [x] T010 [US1] Call `config.EnsureFile(cfg.ConfigPath, runtime.GOOS)` in `runDaemonWith` in `internal/app/run.go`, after the single-instance lock and the log file are ready and before "ready" (research R2). Log `config file created` (info, attr `path`) or `config file not created` (warn, attrs `path`, `reason`); never stop on the error. Do not reload the config (research R3). Make T006 green.

**Checkpoint**: quickstart §2 and §3 pass on Windows and on Linux (WSL).

---

## Phase 4: User Story 2 - I see where the files are in the TUI and the panel (Priority: P2)

**Goal**: `GET /status` has the `info` object, and the TUI and the panel show it.

**Independent Test**: Start the daemon, open the TUI status screen (key `i`) and the panel settings
page; every value matches the real path or setting (quickstart §4).

### Tests for User Story 2 (write first, they must fail)

- [x] T011 [P] [US2] Write API tests in `internal/app/api_info_test.go`: `statusSource.Status` sets `Info` with `config_path`, `data_dir`, `log_path` (`config.LogPath`), `token_path` (`config.TokenPath`), `api_port`, `instance_name`; `config_exists` is true with a file and false after the file is removed while the source lives; `sync_dir` is empty with the exchange off and set with it on; the JSON never contains the token value written to `api.token` (FR-011, FR-015, `contracts/status-info.md`).
- [x] T012 [P] [US2] Write TUI tests in `internal/tui/status_info_test.go`: key `i` toggles the info block on the status screen; the lines match `contracts/ui-info.md` (config with and without "(not found)", exchange on with the folder, exchange off with the hint "off — set [sync] dir in the config file" (FR-016), api port with state and reason); without `Info` the block shows `info: not available (update the daemon)`; lines are cut to the width; control characters are removed; the bottom key line lists `i info`. Add golden files under `internal/tui/testdata/` if the view tests use them.
- [x] T013 [P] [US2] Write panel tests in `internal/panel/page_settings_info_test.go`: the settings page shows the "Files and locations" block with the same lines as the TUI, paths inside `<code>`, the exchange hint when off, the "not available" line without `Info`, and no block when the daemon is unavailable (US2 scenario 5); HTML escaping of a path with `<` and `&`.

### Implementation for User Story 2

- [x] T014 [US2] Fill `Info` in `statusSource.Status` in `internal/app/api.go` from `s.cfg` and one `os.Stat(s.cfg.ConfigPath)` per request (`contracts/status-info.md` rule 3). Do not read `api.token`. Make T011 green.
- [x] T015 [US2] Add the info block to `internal/tui/status.go` (a function `infoLines(info *apiproto.DaemonInfo, api apiproto.APIStatus) []string`, a model flag toggled by `i`, the block in place of the warnings area) and the key help in `internal/tui/keys.go`. Use the existing `oneLine` and `truncate`. Make T012 green.
- [x] T016 [US2] Add the block to the settings page: the status fetch and view data in `internal/panel/page_settings.go`, the markup in `internal/panel/web/templates/settings.html` (a `<dl>` above the form), styles in `internal/panel/web/static/panel.css` only if needed. Share the line wording with the TUI by the contract text, not by a shared package (arch rules). Make T013 green.

**Checkpoint**: quickstart §4 passes.

---

## Phase 5: Polish & Cross-Cutting Concerns

- [x] T017 [P] Update `docs/setup.md`: translate the touched section to English (AGENTS.md rule), add a "Config file" section: the daemon creates `config.toml` on the first `run`, where it is on Windows and Linux, how to turn on the exchange, and that the TUI (key `i`) and the panel settings page show the paths.
- [x] T018 [P] Update `docs/design/architecture.md`: one line on `config.EnsureFile` at start and one on the `info` object of `GET /status`.
- [x] T019 Run `mise run check` and `mise exec -- go test -p 2 ./...`; fix what fails.
- [ ] T020 Run `quickstart.md` §2–§4 on Windows and §2 on Linux (WSL); write a run log at the end of `quickstart.md`.
- [x] T021 Run `graphify update .`.

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → Phase 3 (US1) and Phase 4 (US2) → Phase 5.
- US1 and US2 are independent after Phase 2. US2 does not need the created file; it reads paths
  from the resolved config.
- Inside each story: tests (T004–T006, T011–T013) before the implementation.
- T008 and T009 both edit `internal/config/template.go`: run them in order. T007 before T008.

## Parallel Example

```text
US1 tests: T004, T005, T006 together (different files).
US2 tests: T011, T012, T013 together.
US2 implementation: T015 and T016 together after T014.
Polish: T017, T018 together.
```

## Implementation Strategy

1. MVP: Phases 1–3. A new machine gets a config file on the first start. This alone solves the
   Cloud PC setup problem.
2. Then Phase 4 for the info block in the TUI and the panel.
3. Phase 5 last.
