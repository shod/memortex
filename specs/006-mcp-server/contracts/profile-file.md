# Contract: Profile File

## Location

Store setting `profile.path`. Empty or missing → `<config folder>/profile.md`:

- Windows: `%APPDATA%\memortex\profile.md`
- Linux: `$XDG_CONFIG_HOME/memortex/profile.md` (fallback `~/.config/memortex/profile.md`)

A relative path is resolved against the config folder. The daemon never creates, changes or deletes
the file.

## Format

Markdown, UTF-8 (a BOM is allowed), LF or CRLF, at most 64 KB.

```markdown
# Alex — profile            ← optional level-1 title, ignored

I build local tools for AI agents.   ← preamble → section "Profile"

## Who I am
Developer and architect, Windows 11, ...

## Projects
- memortex: second brain for agents
```

Rules:

1. A section starts at a line that begins with `## ` outside a fenced code block (```` ``` ````
   or `~~~`).
2. The heading text (after `## `, trimmed) is the section title.
3. The section text is every line up to the next section start, trimmed.
4. Text before the first section, without a leading `#` title line, is a section with the title
   `Profile` when it is not empty.
5. A file with no `##` line and non-empty text is one section `Profile`.
6. An empty file (after trim) gives no sections and removes all profile cards.
7. `###` and deeper headings are part of the section text.

## Mapping to a card

| Card field | Value |
|---|---|
| `seq` | section position, 0-based |
| `title` | section title, max 120 runes ("…" when cut) |
| `summary` | section text, max 1 500 runes ("…" when cut); the title when the text is empty |
| `keywords` | title + " " + section text, max 4 000 runes |
| `questions`, `atoms_text` | empty |
| `atoms_json` | `[]` |
| type / importance / pinned | `person` / 3 / 1 |
| project / namespace | none / `personal` |
| `occurred_at` | file modification time (UTC), set only on insert or change |
| model / prompt version | `profile` / 1 |

All text passes through `internal/redact` before the split (the whole file at once).

## Sync

The `run` daemon syncs the profile source every 15 minutes (scheduler, source `profile`).

1. Resolve the path.
2. File missing → raise `profile_missing`, keep cards, finish the run as `ok`.
3. Read the bytes. Size > 64 KB or invalid UTF-8 → raise `profile_invalid`, keep cards, finish `ok`.
4. Same `sha256` as the source cursor → clear warnings, finish `ok` with no change.
5. Redact, split, `ReplaceProfileCards`, save the new cursor, clear warnings.
