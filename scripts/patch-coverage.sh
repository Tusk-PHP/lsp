#!/usr/bin/env bash
# patch-coverage.sh: the patch coverage of the current branch, counted the way
# Codecov counts it on a pull request.
#
#   bash scripts/patch-coverage.sh [base]    # base defaults to origin/main
#
# CI runs `go test -coverprofile ./...` without -coverpkg, so a changed line
# counts as covered only when a test in its own package runs it. This script
# runs the tests of every package the branch changes the same way, prints the
# share of changed non-test Go statements that ran, and lists the ones that
# didn't. It exits non-zero below PATCH_TARGET (default 93, a margin over the
# project's own coverage, which Codecov's patch check compares against).
set -euo pipefail

BASE="${1:-origin/main}"
TARGET="${PATCH_TARGET:-93}"
MODULE="github.com/Tusk-PHP/lsp/"

cd "$(git rev-parse --show-toplevel)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# The changed lines of non-test Go files, as "path:line".
git diff -U0 "${BASE}...HEAD" -- '*.go' ':(exclude)*_test.go' | awk '
  /^\+\+\+ / { file = ($2 == "/dev/null") ? "" : substr($2, 3); next }
  /^@@/ && file != "" {
    split($3, r, ","); start = substr(r[1], 2); count = (r[2] == "") ? 1 : r[2]
    for (i = 0; i < count; i++) print file ":" start + i
  }' > "$work/changed"

if [[ ! -s "$work/changed" ]]; then
  echo "No changed non-test Go lines."
  exit 0
fi

# The packages those files are in, tested as CI tests them.
packages=$(sed 's/:[0-9]*$//' "$work/changed" | xargs -n1 dirname | sort -u | sed 's|^|./|')
# shellcheck disable=SC2086
if ! go test -count=1 -covermode=atomic -coverprofile="$work/cover.out" $packages > "$work/test.log" 2>&1; then
  tail -n 40 "$work/test.log"
  echo "go test failed: fix the tests before measuring coverage." >&2
  exit 1
fi

# Every changed line inside a coverage block is a statement; it's covered
# when any block over it ran. Lines outside every block (braces, comments,
# declarations) don't count, as in Codecov.
awk -v module="$MODULE" -v target="$TARGET" '
  NR == FNR { changed[$0] = 1; next }
  FNR == 1 { next }   # the profile header, "mode: atomic"
  {
    split($1, loc, ":"); file = loc[1]; sub(module, "", file)
    split(loc[2], span, ","); split(span[1], from, "."); split(span[2], to, ".")
    for (l = from[1]; l <= to[1]; l++) {
      key = file ":" l
      if (!(key in changed)) continue
      seen[key] = 1
      if ($3 > 0) ran[key] = 1
    }
  }
  END {
    for (key in seen) { total++; if (key in ran) hit++; else missed[++m] = key }
    pct = total ? 100 * hit / total : 100
    printf "patch coverage: %d/%d = %.1f%% (target %s%%)\n", hit, total, pct, target
    for (i = 1; i <= m; i++) print "  not covered: " missed[i] | "sort -V"
    close("sort -V")
    exit (pct + 0 >= target + 0) ? 0 : 1
  }' "$work/changed" "$work/cover.out"
