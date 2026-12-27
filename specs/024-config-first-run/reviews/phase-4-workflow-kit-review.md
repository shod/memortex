# Code Review: Phase 4 (User Story 2 — info block in the TUI and the panel)

**Date**: 2026-11-16
**Feature**: specs/024-config-first-run
**Scope**: git diff 024-config-first-run...HEAD (commits T011–T016)
**Files reviewed**: 13 (`internal/app/api.go`, `internal/app/api_info_test.go`, `internal/panel/page_settings.go`, `internal/panel/page_settings_info_test.go`, `internal/panel/testdata/settings.golden`, `internal/panel/web/templates/settings.html`, `internal/tui/keys.go`, `internal/tui/model.go`, `internal/tui/status.go`, `internal/tui/status_info_test.go`, `internal/tui/testdata/status.golden`, `internal/tui/testdata/status_mcp_failures.golden`, `internal/tui/testdata/status_mcp_none.golden`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: `spec.md` (US2, FR-011…FR-016), `tasks.md` (Phase 4), `contracts/status-info.md`, `contracts/ui-info.md`, `AGENTS.md`, `CLAUDE.md`, and the related code (`internal/apiproto/types.go` `DaemonInfo`, `internal/tui/view.go` `bodyText`, `internal/tui/conn.go` stale handling, `internal/panel/views.go` `fetchWithRetry`). Test-first order holds: T011–T013 red tests come before T014–T016.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The TUI keeps the info block with old values after the daemon stops

- **Category**: Spec compliance
- **File**: `internal/tui/status.go:140`, `internal/tui/view.go:256`
- **Problem**: `contracts/ui-info.md` ("Both") says: when the daemon does not run, the clients show their "daemon unavailable" state and no info block (spec US2 scenario 5: "no stale values"). In the TUI, when the connection drops after a status answer, `m.stale` becomes true, `bodyText` skips the "not running" text (`case m.stale:`) and `statusBody` still renders `infoLines(st.Info, ...)` when `showInfo` is on. The user sees the old paths with only a `(stale)` mark on the state line. The panel does the opposite: `withInfo` (`internal/panel/page_settings.go:236`) hides the block on a stale view. So the two clients behave differently, and the TUI breaks the contract. A fresh TUI start with the daemon down is correct (no block). No TUI test covers the stale case.
- **Recommendation**: In `statusBody`, show the info block only when `!m.stale` (for example show the warnings area, or one line such as "info: not available while the daemon is down"). Add a TUI test: open the block, drop the connection, check that the info lines are gone.

### [INFO] The template picks the note position by comparing the label text

- **Category**: Maintainability
- **File**: `internal/panel/web/templates/settings.html:10`, `internal/panel/page_settings.go:126`
- **Problem**: The line loop uses `{{if eq .Label "exchange"}}{{.Note}} {{end}}<code>…</code>{{if and .Note (ne .Label "exchange")}} {{.Note}}{{end}}`. The output is correct (the exchange line gives `on, folder <code>dir</code>`, the config line gives `<code>path</code> (not found)`, the tests pass), and html/template escapes every value. But the markup depends on one label string in two places. The `infoLine.Note` doc says "plain text that follows the value", which is not true for the exchange line. A rename of the label in Go silently moves the note to the wrong side. The one long line is also hard to read.
- **Recommendation**: Add an explicit field, for example `Prefix string` (text before the value) next to `Note` (text after the value), set `Prefix: "on, folder"` for the exchange line, and render `{{with .Prefix}}{{.}} {{end}}<code>{{.Value}}</code>{{with .Note}} {{.}}{{end}}`. Split the `<dd>` over several template lines.

### [INFO] Both clients take the exchange on/off state from `info.sync_dir`, not from `exchange.enabled`

- **Category**: Spec compliance
- **File**: `internal/tui/status.go:280`, `internal/panel/page_settings.go:127`
- **Problem**: `contracts/status-info.md` rule 2 says "`exchange.enabled` stays the source of the on/off state". Both clients test `info.SyncDir != ""`. Today the daemon sets both from `cfg.SyncDir`, so the result is the same, but the code does not follow the contract text, and the two values can drift if the exchange gets another switch later.
- **Recommendation**: Use `st.Exchange.Enabled` for on/off and `info.SyncDir` only for the folder text, or change the contract rule to say that `sync_dir` presence is the source for the info block.

### [INFO] Possible: the TUI changes paths with double or edge spaces

- **Category**: Spec compliance
- **File**: `internal/tui/status.go:270`
- **Problem**: Possible: `oneLine` (`strings.Join(strings.Fields(sanitize(s)), " ")`) trims edge spaces and joins runs of spaces into one. A path such as `C:\My  Data` shows as `C:\My Data`. The spec edge case says "the paths have spaces …: the info block shows them exactly". The panel keeps the text (`plainText` removes only control characters). T015 asked for `oneLine`, so this is rare and known, but the TUI and panel values can differ.
- **Recommendation**: For path values, use `sanitize` and replace line breaks and tabs only, without `strings.Fields`. Or accept and note it in the contract.

### [INFO] Any `os.Stat` error gives `config_exists=false`

- **Category**: Correctness
- **File**: `internal/app/api.go:382`
- **Problem**: `ConfigExists` is `err == nil && fi.Mode().IsRegular()`. A permission error on the folder (the file exists but `Stat` fails) shows `(not found)`, which can mislead the user. Possible and rare.
- **Recommendation**: Optional. Treat only `errors.Is(err, fs.ErrNotExist)` as "not found", or accept the current behavior.

### [INFO] No panel test for control-character removal

- **Category**: Test quality
- **File**: `internal/panel/page_settings_info_test.go:210`, `internal/panel/page_settings.go:99`
- **Problem**: The contract ("Both") requires that all values pass the client sanitizers. The TUI has `TestInfoBlockRemovesControlCharacters`; the panel has only an HTML escaping test. `plainText` has no test, so a later change can drop it silently. `html/template` escapes `<`, `&` and quotes, but does not remove control characters such as `\x1b` or `\r`.
- **Recommendation**: Add a panel test with a value that holds `\x00`, `\a` and `\r`, and check that the page holds none of them.

### [INFO] `@spec FR-014` tags on sanitizer and escaping tests

- **Category**: Test quality
- **File**: `internal/tui/status_info_test.go:146`, `internal/panel/page_settings_info_test.go:209`, `internal/tui/status_info_test.go:121`, `internal/panel/page_settings_info_test.go:179`
- **Problem**: FR-014 is "take the info values only from the local API; do not read the config file or the data folder". `TestInfoBlockRemovesControlCharacters` and `TestSettingsInfoBlockEscapesPaths` test the contract "Both" sanitizer rule, and the "without info object" tests test the contract old-daemon rule; none of them tests FR-014 directly. The production tags are correct (`daemonInfo`: FR-011, FR-015; `infoLines`: FR-012, FR-014, FR-016; `infoBlockOf`: FR-013, FR-014, FR-016; `withInfo` callers: FR-013). Note that no test checks FR-014 itself (that the clients never read the config file); the architecture rules (`.go-arch-lint.yml`) partly guard it.
- **Recommendation**: Tag the sanitizer and escaping tests with the FR of the block they belong to (FR-012 for the TUI, FR-013 for the panel), and keep FR-014 for tests that show the values come only from the status answer.

## Checked and correct

- **Token never in the status JSON**: `daemonInfo` returns `config.TokenPath(...)` only and never opens `api.token`; `TestAPIStatusInfoNoToken` writes a real token and checks the marshaled JSON (FR-015, contract rule 4).
- **`config_exists` per request**: one `os.Stat` per call, tested by removing the file while the source lives (contract rule 3).
- **HTML escaping**: all values go through `html/template` contexts (`{{.Value}}`, `{{.Note}}`, `{{.Label}}`); no `template.HTML` is used; `TestSettingsInfoBlockEscapesPaths` checks `<`, `>` and `&`.
- **Control characters**: the TUI uses `oneLine` → `sanitize` (also removes escape sequences); the panel uses `plainText` (`unicode.IsControl`), which is enough for HTML output.
- **Same wording** as `contracts/ui-info.md` in both clients: `(not found)`, `api port: <port>  <state>  (<reason>)` only for `failed`, `on, folder <dir>`, `off — set [sync] dir in the config file`, `info: not available (update the daemon)`. The panel labels have no trailing colon; that is fine inside a `<dt>`.
- **TUI key**: `i` works only on the status screen and not over the help overlay; the bottom line and the full help list `i info`; the golden files are updated.
- **Panel**: the block sits above the form, paths are in `<code>`, the block is hidden on a stale view and on a status error, and the save-error paths also get the block.
- **`@spec` tags in production code** match the FR IDs in `spec.md`.

## Positives

- The panel copies the TUI wording by contract and not by a shared package, as T016 asked (arch rules).
- `withInfo` is a small, clear seam that every render path of the settings page uses.
- The tests are close to the contract: every line, the missing-config mark, the failed API reason, the old daemon, the line width cut, and the daemon-down case for the panel.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/024-config-first-run/reviews/phase-4-workflow-kit-review.md
