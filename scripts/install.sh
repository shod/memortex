#!/bin/sh
# Install memortex from a GitHub release on Linux (amd64) or macOS (arm64).
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/shod/memortex/main/scripts/install.sh | sh
#
# Environment variables (all optional):
#   MEMORTEX_REPO         GitHub repository to install from, owner/name (default: shod/memortex)
#   MEMORTEX_VERSION      release tag to install, for example v0.1.0 (default: the latest release)
#   MEMORTEX_INSTALL_DIR  folder for the binaries (default: ~/.local/bin)
#   MEMORTEX_BASE_URL     download folder of the release (for tests; default: GitHub Releases)
set -eu

REPO="${MEMORTEX_REPO:-shod/memortex}"
INSTALL_DIR="${MEMORTEX_INSTALL_DIR:-$HOME/.local/bin}"

fail() {
	echo "install.sh: $*" >&2
	exit 1
}

need() {
	command -v "$1" >/dev/null 2>&1 || fail "the command '$1' is required"
}

need curl
need tar
need uname

os=$(uname -s)
arch=$(uname -m)
case "$os" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "unsupported system '$os'. On Windows, use scripts/install.ps1." ;;
esac
case "$arch" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "unsupported CPU '$arch'" ;;
esac
case "${os}_${arch}" in
linux_amd64 | darwin_arm64) ;;
*) fail "no release build for ${os}/${arch}. Build from source: see docs/installation.md" ;;
esac

tag="${MEMORTEX_VERSION:-}"
if [ -z "$tag" ]; then
	# GitHub redirects /releases/latest to /releases/tag/<tag>; this needs no API token.
	latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest") ||
		fail "cannot find the latest release"
	tag=${latest##*/}
	[ -n "$tag" ] && [ "$tag" != "latest" ] || fail "cannot find the latest release"
fi
version=${tag#v}

base_url="${MEMORTEX_BASE_URL:-https://github.com/${REPO}/releases/download/${tag}}"
archive="memortex_${version}_${os}_${arch}.tar.gz"

tmp=$(mktemp -d)
# cleanup keeps the exit status: in dash the last command of an EXIT trap replaces it.
cleanup() {
	rc=$?
	rm -rf "$tmp"
	exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

echo "Downloading memortex ${tag} for ${os}/${arch}..."
curl -fsSL -o "$tmp/$archive" "$base_url/$archive" || fail "cannot download $base_url/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$base_url/checksums.txt" || fail "cannot download checksums.txt"

expected=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
[ -n "$expected" ] || fail "checksums.txt has no line for $archive"
if command -v sha256sum >/dev/null 2>&1; then
	actual=$(sha256sum "$tmp/$archive" | awk '{ print $1 }')
else
	need shasum
	actual=$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')
fi
[ "$expected" = "$actual" ] || fail "checksum mismatch for $archive"

mkdir -p "$tmp/x"
tar -xzf "$tmp/$archive" -C "$tmp/x"
mkdir -p "$INSTALL_DIR"
installed=""
for bin in memortex memortex-tui memortex-panel memortex-tray; do
	if [ -f "$tmp/x/$bin" ]; then
		# Write to a new file, then rename: this works while an old binary runs.
		cp "$tmp/x/$bin" "$INSTALL_DIR/.$bin.new"
		chmod 0755 "$INSTALL_DIR/.$bin.new"
		mv -f "$INSTALL_DIR/.$bin.new" "$INSTALL_DIR/$bin"
		installed="$installed $bin"
	fi
done
[ -n "$installed" ] || fail "the archive has no binaries"

if [ "$os" = darwin ]; then
	# The binaries are not signed: remove the quarantine attribute, if a browser added it.
	for bin in $installed; do
		xattr -d com.apple.quarantine "$INSTALL_DIR/$bin" 2>/dev/null || true
	done
fi

echo "Installed to ${INSTALL_DIR}:${installed}"
case ":${PATH}:" in
*":${INSTALL_DIR}:"*) ;;
*)
	echo
	echo "${INSTALL_DIR} is not in PATH. Add this line to ~/.bashrc or ~/.zshrc:"
	echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
	;;
esac
echo
echo "Next: run 'memortex version', then follow docs/installation.md (First start)."
