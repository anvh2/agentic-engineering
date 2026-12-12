#!/usr/bin/env bash
# Run one shard of a Go race suite so that every test runs in exactly one shard.
#
# Packages are assigned round-robin over `go list` order. The slow
# ./tests/execution package is split by top-level Test/Example/Fuzz function
# instead (all subtests stay with their parent).
#
# Environment:
#   SHARD         1-based shard number (required)
#   SHARDS        total shards (default 4)
#   SCOPE         package pattern the original command ran, e.g. ./... (required)
#   GO_TAGS       build tags of the original command (optional)
#   RACE_TIMEOUT  go test -timeout of the original command, e.g. 45m (required)
#   PLAN_ONLY     when set, print the plan and run nothing
set -euo pipefail

: "${SHARD:?SHARD is required}"
: "${SCOPE:?SCOPE is required}"
: "${RACE_TIMEOUT:?RACE_TIMEOUT is required}"
SHARDS="${SHARDS:-4}"
tagflag="${GO_TAGS:+-tags=$GO_TAGS}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# $tagflag is intentionally unquoted: it is empty or a single word.
execution="$(go list $tagflag ./tests/execution)"
go list $tagflag "$SCOPE" > "$work/packages"

awk -v execution="$execution" -v shard="$SHARD" -v shards="$SHARDS" '
  $0 != execution { if (n++ % shards == shard - 1) print }
' "$work/packages" > "$work/shard-packages"

pattern=""
if grep -qxF "$execution" "$work/packages"; then
  go test -race $tagflag -list '.' ./tests/execution > "$work/execution-list"
  LC_ALL=C awk '/^(Test|Example|Fuzz)[[:alnum:]_]*$/ && $0 != "TestMain"' \
    "$work/execution-list" | LC_ALL=C sort -u > "$work/execution-tests"
  test -s "$work/execution-tests"
  pattern="$(awk -v shard="$SHARD" -v shards="$SHARDS" '
    (NR-1) % shards == shard - 1 { printf "%s%s", sep, $0; sep="|" }
  ' "$work/execution-tests")"
  test -n "$pattern"
fi

if [[ -n "${PLAN_ONLY:-}" ]]; then
  sed 's/^/package /' "$work/shard-packages"
  if [[ -n "$pattern" ]]; then
    tr '|' '\n' <<< "$pattern" | sed 's/^/execution /'
  fi
  exit 0
fi

if [[ -s "$work/shard-packages" ]]; then
  xargs go test -race $tagflag -timeout "$RACE_TIMEOUT" < "$work/shard-packages"
fi
if [[ -n "$pattern" ]]; then
  echo "Execution tests: $pattern"
  go test -race $tagflag -timeout "$RACE_TIMEOUT" -run "^($pattern)$" ./tests/execution
fi
