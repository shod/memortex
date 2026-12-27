# brainsync test fixtures

This folder holds sync folder fixtures for the `brainsync` tests.
Each fixture is added together with the tests that use it.

Card note fixtures use the `.note` extension, not `.md`. The markdown linter would rewrite
`.md` files and break their `body_sha256`. In a real sync folder the notes are `.md` files.

Fixture folders:

- `good/` - a valid instance folder: `instance.json`, `cards/**.md` notes and `tombstones/*.json`.
- `partial/` - notes that are cut or half written (hash mismatch, cut frontmatter). Warning kind: `partial`.
- `badfm/` - `bad_uid.note` has a bad uid value and `no_frontmatter.note` has no frontmatter. Warning kind: `bad_frontmatter`.
- `unknownformat/` - `format_2.note` has `format: 2`, a version that the import does not know. Warning kind: `unknown_format`.
- `conflict/` - `card.note` and `card_copy.note` have the same `(origin, uid)` and different hashes. The later change time wins. Warning kind: `conflict_copy`.
- `tombstone/` - `uid8.json` is a tombstone and `late_copy.note` is a late copy of the deleted note. The tombstone wins.
- `secrets/` - notes with secrets in text fields. The import must redact them.

See `specs/020-brain-sync/contracts/sync-folder.md` for the folder contract.
