# Contract: Markdown Source Config

File: `config.toml` (feature 024). All keys are optional. Without `[[markdown.sources]]`, the daemon
behaves as before (spec SC-009).

```toml
[markdown]
# Largest segment, in characters. A longer file is split at "##" headings. Default 8000.
# Allowed: 1000..12000 (the upper limit is llm.max_card_chars).
max_segment_chars = 8000
# Largest file that is read, in bytes. A larger file is skipped with a warning. Default 1048576.
# Allowed: 1024..16777216.
max_file_bytes = 1048576

[[markdown.sources]]
path = "C:\\Notes"                 # required; absolute; "~" and %VAR% / $VAR are expanded
name = "notes"                     # optional; default: the last folder name of the path
namespace = "personal"             # optional; "personal" (default) or "work"
exclude = ["drafts/**", "*.tmp.md", "archive/"]   # optional; slash globs relative to path

[[markdown.sources]]
path = "~/src/team-kb"
```

## Rules

| Rule | Error (file, line, column, as other config errors) |
| --- | --- |
| `path` is missing or empty | `markdown.sources[N].path: required` |
| `path` is not absolute after expansion | `markdown.sources[N].path: must be absolute` |
| `path` is inside the data folder | `markdown.sources[N].path: must not be inside the data folder` |
| two entries have the same path (after clean; case ignored on Windows) | `markdown.sources[N].path: duplicate of markdown.sources[M]` — the second entry is disabled |
| two entries have the same `name` | `markdown.sources[N].name: duplicate` — the second entry is disabled |
| `name` has characters other than `a-z 0-9 - _` | `markdown.sources[N].name: use a-z, 0-9, - and _` |
| `namespace` is not `personal` or `work` | `markdown.sources[N].namespace: must be personal or work` |
| a glob does not parse | `markdown.sources[N].exclude[K]: bad pattern` — only that glob is dropped |
| `max_segment_chars` or `max_file_bytes` outside the range | value error; the default is used |

A broken entry is disabled; the other entries work (spec FR-007). A path that is valid but does not
exist is not a config error: it gives the source warning `root_missing` (spec FR-033).

## Always excluded (not configurable)

- every folder named `.git`;
- the bundle folder (`bundle.path`);
- the Obsidian export folder (`export.obsidian_dir`);
- the card exchange folder (`sync.dir`);
- symbolic links and junctions;
- the paths of a more specific `[[markdown.sources]]` entry (they belong to that entry).

## Glob syntax

- Paths use `/` on every OS and are relative to `path`.
- `*` matches any characters except `/`; `?` matches one character; `[abc]` is a class.
- `**` matches zero or more path segments.
- A pattern that ends with `/` or `/**` excludes the folder and everything under it.
- A pattern without `/` matches the file name at any depth (`*.tmp.md`).
- Case is ignored on Windows and macOS, and respected on Linux.

## `config_json` of the source row

```json
{"root": "C:\\Notes", "exclude": ["drafts/**", "*.tmp.md", "archive/"]}
```

The daemon writes it from the config at start; the user does not edit it.
