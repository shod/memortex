# Markdown source: user guide

The markdown source reads your notes and makes search cards from them. It reads `*.md` and `*.txt`
files in folders that you choose. For all features, see [`features.md`](features.md).

## How it works

- Memortex reads each file and makes cards with the LLM.
- One file is one segment. A file longer than `max_segment_chars` is split at `##` headings.
- Memortex watches the folder. It also runs a full check every 2 minutes.
- A new file is searchable in 5 minutes or less.
- A file with the same text spends no LLM call. A moved file keeps its card.
- Memortex masks secrets in the text, the frontmatter and the paths before it stores them.
  It masks a path only for known secret types: tokens, keys, database URLs and env secrets.
  A masked file path gets a short hash suffix: `#` and 8 hex characters.

## 1. Add a source

Warning: a change of `config.toml` needs a daemon restart.

Add a `[[markdown.sources]]` entry to `config.toml`:

```toml
[[markdown.sources]]
path = "C:\\Notes"                              # required, absolute path
name = "notes"                                  # optional
namespace = "personal"                          # optional: personal or work
exclude = ["drafts/**", "*.tmp.md", "archive/"] # optional
sync = true                                     # optional: false keeps the cards of this source out of the sync folder
```

- `path` must be absolute. Memortex expands `~` and variables such as `%VAR%` or `$VAR`.
  Example: `~/notes`.
- `name` uses `a-z`, `0-9`, `-` and `_`. The default is the last folder name of `path`.
- `exclude` uses slash globs that start at `path`. A pattern that ends with `/` excludes the folder.
  A pattern with no slash, or with only a trailing slash (for example `*.tmp.md` or `archive/`),
  matches at any depth. A leading `/` anchors the pattern at `path`: `/archive/` excludes only
  the top-level folder `archive`.
- `sync` is `true` or `false`. The default is `true`. With `sync = false`, the sync export never
  writes the cards of this source to the sync folder. This is true also when the project of the
  card is in `sync.export_projects`, and when `export_projects` is empty. The next export removes
  the notes that an earlier export wrote for these cards. Any other value disables the entry and
  gives a config problem: `markdown.sources[N].sync: must be true or false`. A broken entry that has
  a `sync` key which is not `true` also stays out of the sync folder. A source keeps its last
  `sync = false` after the entry is broken, renamed or removed, so the old name stays excluded.
  A change from `false` to `true` takes effect after the next daemon start. If `export_projects`
  is empty and a source is excluded, the export also drops the projects and entities that no kept
  card links. This hides the entity names of the private cards. The import does not change.
- Do not put secrets in the folder names of a source. Memortex stores the source root as it is in
  `sources.config_json`.
- A broken entry is disabled. Its cards stay, and they are stale until you fix the entry.
  Memortex shows the problem (file, line and column) in two places: a warning in the log when the
  daemon starts, and a line that starts with `!` in `memortex status`. The other entries
  still work.

Two optional keys set the limits:

```toml
[markdown]
max_segment_chars = 8000     # 1000..12000
max_file_bytes = 1048576     # 1024..16777216
```

A file keeps its old split until it changes. A new `max_segment_chars` does not split a file again
that memortex has already read. A file above `max_file_bytes` is not read, and it gives the warning
`md_too_large`.

## Folders that memortex never reads

You cannot change this list.

- Every folder named `.git`.
- The bundle folder, the Obsidian export folder and the card exchange folder.
- Symbolic links and junctions.
- The paths of a more specific `[[markdown.sources]]` entry. They belong to that entry.

## What stale means

Memortex never deletes a card when a file goes away. It marks the card as stale.

- A file is deleted: its cards become stale.
- You remove a source from the config: all its cards become stale.
- The file comes back with the same text: the card is active again.
- Search ranks a stale card lower. Use `memortex search --no-stale` to hide stale cards.
- In MCP, set `include_stale` to `false` to hide them. The default is `true`.
- A stale result shows the date, for example `[stale 2026-11-20]`.

## Frontmatter

A YAML block at the start of a file is not sent to the LLM. Memortex stores its fields.

- `title` becomes the title of the file.
- `tags` are added to the card keywords.
- The other fields (for example `owner`, `status`, `next_action_date`) are stored as they are.
- `memortex card <id>` and the MCP tool `get_card` show them with `path`, `section` and
  `stale_since`.
- The fields `owner`, `next_action`, `next_action_date` and `status` mark a note for the due items
  list. See [`due-items.md`](due-items.md).
- Broken frontmatter does not stop the indexing. Memortex indexes the text and gives a warning.

## 2. Check the state with `status`

Run `memortex status`. Each source has one line:

```text
Markdown sources:
  notes      C:\Notes personal  412 files  3 skipped  1 error  5 stale  checked 14:02
    warning: md_frontmatter: guides/setup.md:3:1
```

- `skipped` counts files that are too large, and files whose masked path is the same as
  another one (a hash collision).
- `errors` counts files that are bad now. Each full check counts them again.
- `stale` counts stale cards.

| Warning | What it means | What to do |
|---|---|---|
| `root_missing` | The path does not exist, is not a folder, or cannot be read. No card becomes stale. | Fix `path`, create the folder, or check its permissions. |
| `watch_failed` | The watcher cannot start, cannot watch a folder, or had an error (possible lost events). | Wait for the next full check. The warning clears after a full check that ends without error, once the watcher runs on every folder. If it stays, restart the daemon. |
| `md_too_large` | The file is above `max_file_bytes`. | Split the file or raise `max_file_bytes`. |
| `md_not_text` | The file has invalid UTF-8 or a NUL byte (memortex checks for the NUL byte only in the first 8 KB). | Save the file as UTF-8 text, or exclude it. |
| `md_read_failed` | Memortex cannot read a file or a subfolder, or two masked paths are the same (a hash collision). | Check the permissions, or rename one of the two files. Memortex tries again. |
| `md_frontmatter` | The frontmatter does not close or is not valid YAML. | Fix the file at the line and column in the message. |

## Scope

Scope works as in [`team-scope.md`](team-scope.md) (feature 030). The default is `personal`.

A markdown card is `team` when one of these is true:

- The folder of the source is `team`. Map the folder in `[bundle.folders]` and list its name
  in `folders` of `sources.yaml`.
- The git repository of the file is `team`. Its `origin` must match `repos` in `sources.yaml`.

Otherwise the card is `personal`.

`memortex status` and `GET /status` show one scope for each source. The scope comes from the
live (not stale) items of the source:

- All items are `team`: the status shows `team`.
- All items are `personal`: the status shows `personal`.
- The source has items of both scopes: the status shows `mixed`.
- The source has no live items: the status shows the scope of the folder. Without a folder
  scope, it shows `personal`.

A source on a team repository shows `team` also when its folder is not in `folders`. A source
can hold files of several repositories (nested clones), so it can be `mixed`.

Warning: the system fails closed. A missing or broken bundle makes every card `personal`.

The log gives the reason when the scope of a folder changes. The reasons are:

- `no bundle`: there is no settings bundle.
- `allowlist invalid`: `sources.yaml` is broken.
- `folder <name>`: the folder is `team` because of the folder name `<name>` in `sources.yaml`.
- `no match`: the folder is not in `sources.yaml`.
- `root masked`: memortex had to mask the path, so it cannot compare it. The folder is `personal`.
