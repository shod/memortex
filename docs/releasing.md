# Releasing

A release is a `v*` git tag. The `release` workflow (`.github/workflows/release.yml`) runs
`mise run check`, then GoReleaser (`.goreleaser.yaml`). GoReleaser builds the archives for
Windows amd64, Linux amd64 and macOS arm64, writes `checksums.txt` and publishes the GitHub release.
It also updates the Scoop manifest and the Homebrew cask.
The rules for versions, release candidates, upgrades and rollback are in
[`release-policy.md`](release-policy.md).

The release builds the open-source binaries with `GOWORK=off` (set in `.goreleaser.yaml`),
so the build does not use the workspace.

A Go test checks the release config: `internal/version/release_config_test.go`. It reads
`.goreleaser.yaml` and `.github/workflows/release.yml`. `mise run test` runs it, so CI finds a
broken release config before you push a tag. `goreleaser check` validates only the schema.
When you change `.goreleaser.yaml` or `release.yml`, update the test in the same change.
Run `mise exec -- go test ./internal/version/` to check it.

## One-time setup

Do these steps once, before the first release.

1. Make the repository `shod/memortex` public. The install scripts and the package managers
   download the release files without a token.
2. Add a `LICENSE` file. Scoop and Homebrew show the license.
3. Create two public repositories with a `README.md`:
   - `shod/scoop-bucket` (the Scoop bucket)
   - `shod/homebrew-tap` (the Homebrew tap; Homebrew finds it as `shod/tap`)
4. Create a fine-grained GitHub token with "Contents: read and write" access to these two
   repositories only.
5. Add the token as the Actions secret `PACKAGES_TOKEN` in `shod/memortex`.

Without `PACKAGES_TOKEN`, the release still works, but GoReleaser does not publish the Scoop
manifest and the Homebrew cask.

## Make a release

1. Merge all changes into `main`. Make sure that CI is green.
2. Test the build on your PC: `mise run release:snapshot`. Check the archives in `dist/`.
3. Update `CHANGELOG.md`. Rename `## [Unreleased]` to `## [X.Y.Z] - YYYY-MM-DD`.
4. Add a new empty `## [Unreleased]` section above it.
5. Update the link references at the bottom of `CHANGELOG.md`.
6. Merge the `CHANGELOG.md` change into `main`.
7. Create the tag on `main`: `git tag -a v0.1.0 -m "v0.1.0"`.
8. Push the tag: `mise exec -- git push origin v0.1.0`.
9. Open the `release` workflow run in GitHub Actions. Wait until it is green.
10. Check the release page: three archives and `checksums.txt`.
11. Test one install way from [`installation.md`](installation.md).

GoReleaser writes the GitHub release notes from the Conventional Commits between two tags.
It skips the `docs`, `test`, `chore`, `ci` and `style` commits (see `changelog` in
`.goreleaser.yaml`). `CHANGELOG.md` is the short summary that a person writes.

A tag with a suffix, for example `v0.2.0-rc1`, makes a pre-release. GoReleaser does not update
Scoop and Homebrew for a pre-release.

## Notes

- The macOS archive has no `memortex-tray`: it needs CGO and a macOS runner (NFR-04). Feature 021
  adds a macOS job for it.
- The programs are not code-signed. Signing and notarization are out of scope for now.
