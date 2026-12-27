# contradict test data

Fixtures for the card contradiction check (feature 023).

- `pairs/supersedes.json`, `pairs/conflicts.json`, `pairs/none.json`: one pair each.
  Shape: `{"older": card, "newer": card, "expected": verdict}`.
  A card has `id`, `uid`, `date`, `type`, `title`, `summary`, `atoms`.
- `answers/valid_*.txt`: valid model answers for the three verdicts.
- `answers/long_reason.txt`: valid JSON with a 300-character reason. The validator cuts it to 200.
- `answers/invalid_*.txt`: answers that must fail validation (not JSON, unknown verdict,
  missing reason, text around the JSON).
- `secrets.json`: a pair with fake secrets in title, summary and atoms. Each secret is a list of
  parts. A test joins the parts and fills the `{{S0}}` to `{{S2}}` placeholders. This keeps
  the secret scanner quiet.
- `eval_pairs.json`: 20 pairs, 10 contradictions and 10 not, for the quality evaluation
  (research R13).
