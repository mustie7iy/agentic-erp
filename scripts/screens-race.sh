#!/usr/bin/env bash
# The parts ci.yml's screens-race jobs run the web workspace's tests in,
# with the race detector, one part per job (06 §6.5, review:batch120). In
# one go test on one four-CPU runner the packages shared its CPUs: on PR
# #200 (run 48941883097) internal/web took 1305 s and internal/web/ui
# 589 s beside it, and the browser suite (internal/web/e2e, no t.Parallel)
# was stopped by go test's -timeout 30m at 1807 s, where alone it had taken
# 1040 to 1517 s. So the two heavy packages run each on a runner of their
# own, and the rest together on a third:
#
#   e2e   internal/web/e2e, the browser suite
#   web   internal/web, the screens' handlers
#   rest  every other package of ./internal/web/... and ./cmd/erp-web/...
#
# The parts are computed, never listed: rest is the whole less the other
# two, so a new package under internal/web lands in it without anyone
# naming it. `check` fails when a part is empty, when a package is in two
# parts or in none, and when ci.yml's matrix does not run every part.
#
#   screens-race.sh packages PART   the import paths of PART, one a line
#   screens-race.sh check           the parts partition the whole, and
#                                   ci.yml's screens-race matrix names
#                                   each part once
#   screens-race.sh run PART        PART's tests with the race detector,
#                                   once, shuffled, as the one screens
#                                   step ran them (-timeout 30m a package)
#
# The whole is `go list ./internal/web/... ./internal/web/e2e
# ./cmd/erp-web/...`: the browser suite by name as well, so that were it to
# leave the module's packages, go list fails rather than the pattern
# passing without it. SCREENS_RACE_GO (default go) and SCREENS_RACE_ROOT
# (default the repository) are for scripts/test-screens-race.sh.
set -euo pipefail
root="${SCREENS_RACE_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
go="${SCREENS_RACE_GO:-go}"
parts=(e2e web rest)

usage() {
  echo "usage: screens-race.sh packages|run e2e|web|rest, or screens-race.sh check" >&2
  exit 2
}

whole() {
  (cd "$root" && "$go" list ./internal/web/... ./internal/web/e2e ./cmd/erp-web/...) | sort -u
}

# Every command substitution below is checked with || return or || exit:
# set -e does not reach into one (bash 3.2 has no inherit_errexit), and go
# list printing some packages before it fails on another must not pass as
# the whole (review:batch120).

# packages PART prints PART's import paths.
packages() {
  local module all
  module="$(cd "$root" && "$go" list -m)" || return 1
  all="$(whole)" || return 1
  case "$1" in
  e2e) grep -Fx "$module/internal/web/e2e" <<<"$all" || true ;;
  web) grep -Fx "$module/internal/web" <<<"$all" || true ;;
  rest) grep -Fvx -e "$module/internal/web/e2e" -e "$module/internal/web" <<<"$all" || true ;;
  *) usage ;;
  esac
}

check() {
  local part list union="" failed=0 matrix want all
  all="$(whole)" || return 1
  for part in "${parts[@]}"; do
    list="$(packages "$part")" || return 1
    if [ -z "$list" ]; then
      echo "screens-race: part $part has no package" >&2
      failed=1
    fi
    union+="$list"$'\n'
  done
  union="$(grep -v '^$' <<<"$union" | sort || true)"
  if [ -n "$(uniq -d <<<"$union")" ]; then
    echo "screens-race: in two parts: $(uniq -d <<<"$union" | tr '\n' ' ')" >&2
    failed=1
  fi
  if [ "$(uniq <<<"$union")" != "$all" ]; then
    echo "screens-race: in no part: $(comm -13 <(uniq <<<"$union") <(echo "$all") | tr '\n' ' ')" >&2
    failed=1
  fi
  # The jobs: ci.yml's matrix line, as written, names every part once.
  matrix="$(sed -n 's/^ *part: \[\(.*\)\] *# screens-race.sh.*$/\1/p' "$root/.github/workflows/ci.yml" | tr -d ' ')"
  want="$(
    IFS=,
    echo "${parts[*]}"
  )"
  if [ "$matrix" != "$want" ]; then
    echo "screens-race: ci.yml's screens-race matrix runs the parts [${matrix:-none found}], not [$want]" >&2
    failed=1
  fi
  return "$failed"
}

run() {
  local list
  list="$(packages "$1")" || exit 1
  [ -n "$list" ] || {
    echo "screens-race: part $1 has no package" >&2
    exit 1
  }
  echo "screens-race: part $1: $(tr '\n' ' ' <<<"$list")"
  # shellcheck disable=SC2086 # one argument per import path
  (cd "$root" && "$go" test -race -shuffle=on -count=1 -timeout 30m $list)
}

case "${1:-}" in
packages) [ "$#" -eq 2 ] || usage; packages "$2" ;;
run) [ "$#" -eq 2 ] || usage; run "$2" ;;
check) [ "$#" -eq 1 ] || usage; check ;;
*) usage ;;
esac
