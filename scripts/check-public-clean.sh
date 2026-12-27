#!/usr/bin/env bash
# Public-clean gate (044-open-core-split): the public core must not name the Enterprise
# workflows module. Searches every tracked file, and every tracked path, for a fixed word list.
# Exit 1 and print "file:line: word" on a match. Exit 0 when clean.
set -eu

# Git Bash on Windows turns the argument "/cases" into a Windows path; switch that off.
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'

cd "$(git rev-parse --show-toplevel)"

# Fixed strings (git grep -F): the dot in case.overdue and the slash in /cases are literal.
words=(
  case_status
  record_case_event
  list_stuck
  list_deviations
  list_workflows
  caseflow
  caserouter
  case_events
  workflow_schemas
  case.overdue
  case.stalled
  case.deviation
  case.closed
  intent-workflows
  FEATURE-MERGED
)

# "/cases" is the HTTP route. As a plain substring it would hit "flows/cases" and file names such
# as cases_test.go, so it matches as a route only: not after a letter, digit or underscore, and not
# before one (so "/cases", "/cases/{id}", "/cases?x" match; "/cases_test.go" does not).
cases_route='(^|[^[:alnum:]_])/cases($|[^[:alnum:]_.-])'

# Folders that may hold the words: the Enterprise module, this feature's own spec, the graph output.
excluded_prefixes=(
  specs/044-open-core-split/
  graphify-out/
)

# Files that need a word on purpose.
allowed_files=(
  go.work
  scripts/check-public-clean.sh
  internal/app/testdata/oss-surface.json
  internal/app/oss_missing_test.go
  internal/store/migrate.go
  .golangci.yml
)

is_skipped() {
  path=$1
  for prefix in "${excluded_prefixes[@]}"; do
    case $path in "$prefix"*) return 0 ;; esac
  done
  for file in "${allowed_files[@]}"; do
    [ "$path" = "$file" ] && return 0
  done
  return 1
}

# run_grep runs git grep. Exit 0 prints the matches, exit 1 (no match) prints nothing, and any
# other exit code is a real error: print a fixed message and stop with exit 2 (fail closed).
# GIT_GREP_FORCE_ERROR=1 adds a bad option, for the self-check.
run_grep() {
  if [ "${GIT_GREP_FORCE_ERROR:-}" = 1 ]; then
    set -- --no-such-option "$@"
  fi
  rc=0
  out=$(git grep "$@" 2>/dev/null) || rc=$?
  case $rc in
    0) printf '%s\n' "$out" ;;
    1) ;;
    *)
      echo "public-clean: git grep failed" >&2
      exit 2
      ;;
  esac
}

found=0
tmp_files=$(mktemp)
trap 'rm -f "$tmp_files"' EXIT
git ls-files > "$tmp_files"

# 1. Path names (a path never holds the route "/cases" as a word, so only the fixed words count).
while IFS= read -r path; do
  is_skipped "$path" && continue
  for word in "${words[@]}"; do
    case $path in
      *"$word"*)
        printf '%s:0: path contains %s\n' "$path" "$word"
        found=1
        ;;
    esac
  done
done < "$tmp_files"

# 2. File content. -I skips binary files; -n gives the line number; -o prints only the match.
pattern_args=()
for word in "${words[@]}"; do
  pattern_args+=(-e "$word")
done

# The assignment keeps the exit code of run_grep, so "set -e" stops the script with 2 on an error.
word_hits=$(run_grep -I -n -o -F "${pattern_args[@]}" -- .)
while IFS= read -r hit; do
  [ -n "$hit" ] || continue
  path=${hit%%:*}
  is_skipped "$path" && continue
  rest=${hit#*:}
  line=${rest%%:*}
  word=${rest#*:}
  printf '%s:%s: %s\n' "$path" "$line" "$word"
  found=1
done <<EOF
$word_hits
EOF

route_hits=$(run_grep -I -n -o -E -e "$cases_route" -- .)
while IFS= read -r hit; do
  [ -n "$hit" ] || continue
  path=${hit%%:*}
  is_skipped "$path" && continue
  rest=${hit#*:}
  printf '%s:%s: /cases\n' "$path" "${rest%%:*}"
  found=1
done <<EOF
$route_hits
EOF

if [ "$found" -ne 0 ]; then
  echo "public-clean: the words above must not appear in the public core. Rewrite them to neutral text." >&2
  exit 1
fi
echo "public-clean: OK"
