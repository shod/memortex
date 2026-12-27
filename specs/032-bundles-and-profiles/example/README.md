# Example: a settings bundle for a Spec Kit team

This folder is a complete settings bundle for a team that works with Spec Kit. It shapes the cards
of the Spec Kit files in a markdown source: specs, plans, task lists, contracts, reviews and
checklists. The format is in [settings-bundle.md](../../../docs/design/settings-bundle.md).

The test `TestSpecKitExampleBundleLoads` (`internal/bundle/example_test.go`) loads this folder and
keeps it valid.

## Layout

```text
example/
├── bundle.yaml                  # id, name, packs: [speckit]
├── sources.yaml                 # feature 030 allowlist (example repositories)
├── card-types/
│   └── decision.yaml            # replaces the description of the built-in type
├── profiles/
│   ├── spec.yaml                # replaces the pack profile "spec" (profile_version 2)
│   ├── product.yaml             # docs/intent.md and docs/prd.md
│   └── rules.yaml               # rules of the bundle layer
└── packs/
    └── speckit/
        ├── card-types/          # requirement, acceptance, open-question, risk,
        │                        # review-finding, contract
        └── profiles/            # spec, plan, tasks, contract, review, quickstart
            └── rules.yaml       # rules of the pack layer
```

## Rules

The paths are relative to the markdown source folder. Here the source folder is the repository root.

| Path | Profile | Layer of the rule |
|------|---------|-------------------|
| `docs/intent.md`, `docs/prd.md` | `product` | bundle |
| `docs/adr/**/*.md` | `plan` | bundle |
| `specs/*/spec.md` | `spec` (v2 from the bundle) | pack `speckit` |
| `specs/*/plan.md`, `research.md`, `data-model.md` | `plan` | pack `speckit` |
| `specs/*/tasks.md` | `tasks` | pack `speckit` |
| `specs/*/contracts/*.md` | `contract` | pack `speckit` |
| `specs/*/reviews/*.md` | `review` | pack `speckit` |
| `specs/*/quickstart.md`, `specs/*/checklists/*.md` | `quickstart` | pack `speckit` |
| Any other file | `default` | built in |

The rules of the bundle layer come first. The first rule that matches and has an active profile
wins.

## What the layers show

- The pack `speckit` declares the profile `spec` with `profile_version: 1`. The bundle has its own
  `profiles/spec.yaml` with `profile_version: 2` and one more team rule. The bundle layer is higher,
  so the bundle file replaces the pack profile as a whole.
- The bundle rule for `docs/adr/**/*.md` uses the profile `plan` of the pack. A rule can point to a
  profile of any layer.
- `card-types/decision.yaml` uses a built-in id. It replaces only the description of the built-in
  type `decision` in the profile block.

## How to use it

1. Copy this folder to a place outside the repository, for example `~/memortex-bundle`.
2. Change `sources.yaml` to your repositories and folders.
3. Set `[bundle] path` in `config.toml` to the copied folder.
4. Add a markdown source for the repository with your `specs/` folder.
5. Run `memortex status`.
6. Expect: the `profiles:` line lists the 7 profiles as `active`, with no `!` lines.

Raise `profile_version` of a profile when you change its instructions. Only a higher version
re-queues the old cards of the profile. A changed text with the same version only sets the drift
warning.
