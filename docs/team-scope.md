# Team scope: user guide

Memortex gives every item a scope: `team` or `personal`. A settings bundle decides which
repositories are `team`. Everything else stays `personal`. For all features, see
[`features.md`](features.md).

## How scope works

- The default scope is `personal`.
- Only the file `sources.yaml` of a bundle can make a repository `team`.
- The system fails closed. A missing bundle, a broken file or a repository without an `origin`
  gives `personal`.
- A derived item (a card, an entity, a link) takes the strictest scope of its sources.

## 1. Set the config keys

Warning: a change of `[bundle]` needs a daemon restart.

Add two optional keys to `config.toml`:

```toml
[bundle]
# The folder of the settings bundle. A relative path starts at the folder of config.toml.
path = 'C:\Work\acme-kb\memortex-bundle'

[bundle.folders]
# Logical folder names from sources.yaml, mapped to local paths.
team-notes = 'C:\Work\acme-notes'
```

- `bundle.path` is the bundle folder. If it is empty, there is no bundle and every item is `personal`.
- `bundle.folders` maps each folder name in `sources.yaml` to a local path.

## 2. Create the bundle files

Put two files in the bundle folder.

`bundle.yaml` names the bundle:

```yaml
version: 1
id: acme-team   # required: lower-case letters, digits and "-"
name: Acme team # optional
```

`sources.yaml` lists the team repositories and folders:

```yaml
version: 1
repos:
  - github.com/acme/kb         # one repository
  - github.com/acme/team-*     # all acme repositories that start with team-
  - gitlab.com/acme/sub/notes  # nested groups: the whole path must match
folders:
  - team-notes                 # mapped in [bundle.folders]
```

Rules for `repos`:

- Write `host/owner/name`. Use `*` only in the last segment.
- A pattern with fewer than 3 segments (`github.com/acme`) gives a warning. Memortex ignores it.
- Matching ignores case. `https://user@GitHub.com/Acme/KB.git` and `git@github.com:acme/kb.git`
  both match `github.com/acme/kb`.
- The repository that holds the bundle is `team` while the bundle is valid.

An unknown key, a bad `version` or a missing file makes the whole list invalid.

## 3. Check the state with `status`

Run `memortex status`. The `Scope:` line shows the state:

| State | Example |
|---|---|
| No bundle | `Scope: no bundle · personal 4980` |
| Valid | `Scope: bundle acme-team ok · team 120 · personal 4860 · read 2026-11-27 12:01` |
| Valid with warnings | `Scope: bundle acme-team ok, 1 warning · team 120 · …` |
| Invalid | `Scope: bundle INVALID · team 0 · personal 4980 · last good read never` |

Each problem prints on its own line:

```text
! bundle error: sources.yaml:4:5: pattern "github.com/acme" is too wide: it needs at least 3 segments (host/owner/repository)
```

The format is `file:line:column: message`. Fix the file at that position.

If the state is `INVALID`, memortex does not use the last valid list. Every item is `personal`
until you fix the file.

## 4. Search by scope

Use `--scope` with `search`. Put the flag before the query:

```text
memortex search --scope team "deploy"
```

Warning: a flag after the query becomes part of the query text. Memortex then searches all scopes.

- `team` returns only team cards.
- `personal` returns only personal cards.
- `all` returns both. This is the default.

## Old sessions stay personal

Warning: memortex does not move old sessions to `team`.

Sessions collected before you upgrade have no repository facts. They stay `personal`. Memortex
does not guess their repository from the working folder, because a wrong guess can publish a
personal session. A missed `team` mark is acceptable. A wrong one is not.

New sessions in an allowlisted repository become `team`.

## How fast a change applies

A change of `sources.yaml` or of a repository `origin` applies in about 2 minutes.
Memortex does not re-index and does not call the LLM. It only changes the scope of the stored items.
Each change is written to the log with the source, the old scope, the new scope and the reason.

## Privacy

Memortex masks secrets in repository origins and in problem messages before it shows or logs them.
A token in an `origin` never appears in `status` or in the log.

## 5. Scope in MCP and client profiles

Every MCP tool that returns data takes an optional `scope`. A client profile sets a ceiling that a
call cannot widen. See [mcp-setup.md](mcp-setup.md#scope-and-client-profiles).

Config keys (all optional):

```toml
[mcp]
default_scope = "all"    # personal | team | all; default all

[mcp.profiles.docs-writer]
max_scope = "team"       # required: the ceiling
default_scope = "team"   # required: inside max_scope
```

- Start the server with `memortex mcp --profile docs-writer`.
- `[mcp] default_scope` is the default scope of the built-in profile `default`.
- `--profile` replaces the built-in profile. The `default_scope` of the chosen profile wins over
  `[mcp] default_scope`.
- An unknown or invalid profile gives exit code 2 and no tools.
- A bad `[mcp] default_scope` stops the config load. A bad profile only breaks that profile.

## 6. Team-only mode

A team-only instance never stores personal data. Use it for a shared PC or a server.

Warning: use a new data folder. The start check refuses a database that holds personal items.

1. Set the mode in `config.toml`:

   ```toml
   [instance]
   mode = "team-only"
   ```

2. Set a new data folder with the flag `--data-dir`.
3. Start the daemon: `memortex run`.

Effects of `team-only`:

- The start check exits with code 2 when the database has any `personal` row. The message is
  `team-only mode needs a database with team items only; set a new data folder (--data-dir)`.
- The collectors store only items of allowlisted sources. Personal sessions and notes never
  reach the database or the LLM.
- `record_note` and `record_outcome` are refused with the error `team_only`. The API write
  endpoints for notes and outcomes return HTTP 403. Nothing is stored.
- The card exchange imports no card, and `profile.md` is not indexed.
- If the allowlist is `invalid` or missing, the instance hides all items from MCP replies.
  It does not delete them.
- If a source loses its team rule, the daemon deletes the items of that source in about 5
  minutes. Each deletion is logged as a `scope_deletions` row.
- A source that you add to the allowlist later gets only the sessions that the collector reads
  after the change.

`memortex status` shows `mode: team-only` and the count of `scope_deletions` of the last 7 days
on the `Scope:` line:

```text
Scope: bundle acme-team ok · team 412 · personal 0 · read 2026-11-30 12:01 · mode: team-only · scope_deletions 0 (7 d)
```

## 7. Tray and tools to see the scope

The tooltip of the tray has one scope line when a bundle exists:

```text
Scope: team 412 · personal 0 · allowlist ok (read 14:02)
```

- The list state is `allowlist ok`, `allowlist invalid` or `allowlist missing`.
- In `team-only` mode the line starts with `Team-only.`
- An invalid allowlist puts the icon in the warning state. In `team-only` mode, a missing
  allowlist does the same, and the cause line is `allowlist missing`.
- With no bundle and a normal instance, there is no scope line.

Two MCP tools explain the scope to an agent:

- `explain_scope` takes a `path`, a `url` or a `card_id`. It says the scope, the normalized
  origin and the rule that matched, or `no match`.
- `list_sources` lists the repositories and folders with their scope.

A client with the ceiling `team` gets only `kind: hidden` for a personal source. It never sees the
name of a personal source.
