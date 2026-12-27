# Quality test fixtures

Feature 028 (card quality and feedback). Tests of `internal/quality` read these files.

## cards_labeled.json

- `cards` holds 128 cards of 3 projects in RU and EN.
- Card fields: `id`, `project`, `namespace`, `title`, `summary`, `atoms`, `pinned`.
- `expected` is `thin`, `duplicate` or `normal`.
- `dup_of` is the id of the other card of a duplicate pair. Both cards of the pair point to each other. Else `null`.
- 22 cards are thin: a short summary with no atoms, or a summary that repeats the title.
- Ids 1-32 are 16 duplicate pairs. Each pair is in one project and namespace and differs by one word. Jaccard is at least 0.86.
- Ids 33-42 are 5 near-miss pairs (same topic, Jaccard below 0.3). They are normal.
- Ids 43-48 are similar pairs in a different namespace or project. They are normal.
- 2 pinned short `person` cards are normal, never thin.

## reasons_secrets.json

- Each entry holds one secret of one type of `pkg/redact`.
- No secret is a single literal, so the secret scanner stays quiet.
- Secret = the `parts` joined. Reason = `template` with `{SECRET}` replaced by the secret.
- `type` is the redact type that must mask the secret.
