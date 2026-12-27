# Outcome test fixtures

JSON inputs for the outcome package tests (`POST /outcomes` request bodies).

- `valid.json` and `strings.json` are valid outcomes.
- `limits/*.json` each break exactly one rule. All other fields stay valid.
- `secrets.json` holds placeholders such as `{{SECRET:github_token}}` in every text field.

The test helper of T029 expands the placeholders to fake secrets at run time.
Never store a literal secret here. The secret scanner in the git hook blocks the commit.
