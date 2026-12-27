# Contract: CLI search, status and the `/status` API block

## `memortex search`

New flag: `--scope personal|team|all` (default `all`).

- `team` returns only cards with scope `team`; `personal` only `personal`; `all` does not filter.
- An unknown value exits with code 2 and `invalid --scope "<v>": want personal, team or all`.
- The existing `--namespace` flag and its default `personal` do not change.
- `--json` output: every card gets a `"scope"` field.

## `memortex status`

One new line after `Quality:`:

| State | Text |
|---|---|
| No bundle | `Scope:     no bundle · personal 4980` |
| Valid | `Scope:     bundle acme-team ok · team 120 · personal 4860 · read 2026-11-27 12:01` |
| Valid with warnings | `Scope:     bundle acme-team ok, 1 warning · team 120 · personal 4860 · read …` then `! bundle error: sources.yaml:4:5: pattern "github.com/*" is wider than host/owner/*` |
| Invalid | `Scope:     bundle INVALID · team 0 · personal 4980 · last good read never` then `! bundle error: sources.yaml:3:1: …` |

`status --json` gets the same data as the `scope` object below.

## `GET /status` (local API)

New optional block in `apiproto.Status`:

```json
"scope": {
  "bundle_state": "ok",
  "bundle_id": "acme-team",
  "bundle_path": "C:\\Work\\acme-kb\\memortex-bundle",
  "problems": [
    {"file": "sources.yaml", "line": 4, "column": 5, "message": "pattern \"github.com/*\" is wider than host/owner/*"}
  ],
  "last_ok_read_at": "2026-11-27T12:01:00Z",
  "checked_at": "2026-11-27T12:03:00Z",
  "cards": {"personal": 4860, "team": 120}
}
```

- `bundle_state`: `none`, `ok` or `invalid`. With `none`, `problems` is empty.
- All strings pass `internal/redact`. The token never appears.
- Clients that do not know the block ignore it (additive change).

## Log lines

- Scope change: `level=INFO msg="scope changed" source_kind=repo source=github.com/acme/kb from=personal to=team reason="pattern github.com/acme/*"`.
- Bundle problem: `level=WARN msg="bundle error" file=sources.yaml line=4 column=5 error="…"`.
