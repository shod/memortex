#!/bin/sh
# Smoke test of an installed memortex: version, daemon start, status and the MCP tool list.
# It uses a temporary home, config and data folder and port 47999, so it does not touch real data.
#
# Usage: install-smoke.sh <path to the memortex binary> <expected version, for example 0.1.0>
set -eu

bin=$1
want=$2
here=$(dirname "$0")

work=$(mktemp -d)
mkdir -p "$work/home" "$work/data"

# A native Windows program needs Windows paths (Git Bash gives POSIX paths).
native() {
	if command -v cygpath >/dev/null 2>&1; then cygpath -w "$1"; else echo "$1"; fi
}

printf 'api_port = 47999\nshutdown_timeout = "5s"\n' >"$work/config.toml"
HOME=$(native "$work/home")
USERPROFILE=$HOME
MEMORTEX_CONFIG=$(native "$work/config.toml")
MEMORTEX_DATA_DIR=$(native "$work/data")
export HOME USERPROFILE MEMORTEX_CONFIG MEMORTEX_DATA_DIR

got=$("$bin" version)
case "$got" in
"memortex $want "*) echo "version: $got" ;;
*)
	echo "install-smoke: version is '$got', expected $want" >&2
	exit 1
	;;
esac

"$bin" run >"$work/run.log" 2>&1 &
pid=$!
cleanup() {
	# In Git Bash, kill needs -f to stop a native Windows process.
	kill -f "$pid" 2>/dev/null || kill "$pid" 2>/dev/null || true
	sleep 2
	rm -rf "$work" 2>/dev/null || true
}
trap cleanup EXIT

tries=0
until "$bin" status >"$work/status.txt" 2>&1 && grep -q "^running: *true" "$work/status.txt"; do
	tries=$((tries + 1))
	if [ "$tries" -ge 30 ]; then
		echo "install-smoke: the daemon did not start" >&2
		cat "$work/status.txt" "$work/run.log" >&2
		exit 1
	fi
	sleep 1
done
cat "$work/status.txt"

python=$(command -v python3 || command -v python)
"$python" "$here/mcp-smoke.py" "$bin"
echo "smoke test passed"
