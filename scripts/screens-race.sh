#!/usr/bin/env bash
# The parts ci.yml's screens-race jobs run the web workspace's tests in,
# with the race detector, one part per job (06 §6.5, review:batch120). In
# one go test on one four-CPU runner the packages shared its CPUs: on PR
# #200 (run 48941883097) internal/web took 1305 s and internal/web/ui
# 589 s beside it, and the browser suite (internal/web/e2e, no t.Parallel)
# was stopped by go test's -timeout 30m at 1807 s, where alone it had taken
# 1040 to 1517 s. So the two heavy packages run each on runners of their
# own, and the rest together on another:
#
#   e2e-1 … e2e-N  internal/web/e2e, the browser suite, its test functions
#                  dealt to N parts (E2E_PARTS)
#   web            internal/web, the screens' handlers
#   rest           every other package of ./internal/web/... and
#                  ./cmd/erp-web/...
#
# The browser suite alone outgrew the limit too (cisplit2): on PR #206 it
# was stopped at 30 minutes (1804 s, run 49049610436's first attempt, still
# in its last tests) and passed in 1739 s on the third, growing with every
# screen. It is split by test function, not given more time: its tests,
# sorted by name, are dealt in turn to E2E_PARTS parts (scripts/
# ci-shards.sh tests … all, the same dealing as the race shards' parts),
# each part one go test with -run. Three parts, not two: at some 1800 s a
# run on 13 December, half would be 900 s, 1300 on a runner 1.45 times
# slower, and alone it took 1040 to 1517 s before PR #200 (10 December)
# against 1739 to past 1804 s on the 13th; a third part leaves room for
# the screens still to come.
#
# Five parts since 2026-12-18 (batch 131): a race run of the suite took up
# to 2962 s on a runner by then (the race shards' parts, scripts/
# ci-shard-weights.txt), so a third was some 990 s, 1430 on a slow runner,
# and the weights plan it at 3954 s a run once the form ledger's 69 forms
# still to come have their round trips. In five parts that is some 790 s
# a part, 1150 on a runner 1.45 times slower, inside go test's 30 minutes
# with room for a part dealt more than its share.
#
# The parts are computed, never listed: rest is the whole less the other
# two packages, so a new package under internal/web lands in it without
# anyone naming it, and a new test of the browser suite lands in one of its
# parts the same way. `check` fails when a part is empty, when a package is
# in two parts or in none (the browser suite's parts counting as one),
# when a test function of the browser suite is in two of its parts or in
# none, and when ci.yml's matrix does not run every part; and `run` of a
# browser part first asks the compiled test binary for its tests (go test
# -list) and fails when one is in no part, as a test the source's reading
# missed would otherwise go unrun.
#
#   screens-race.sh parts           the parts, one a line, in the order
#                                   scripts/ci-local.sh runs them
#   screens-race.sh run-all [browser]
#                                   check, then every part (or the
#                                   browser suite's alone) with run, one
#                                   after another; fails when one failed
#                                   or none ran (scripts/ci-local.sh)
#   screens-race.sh packages PART   the import paths of PART, one a line
#   screens-race.sh tests PART      the test functions of a browser part
#   screens-race.sh check           the parts partition the whole, and
#                                   ci.yml's screens-race matrix names
#                                   each part once
#   screens-race.sh run PART        PART's tests with the race detector,
#                                   once, shuffled, as the one screens
#                                   step ran them (-timeout 30m a package
#                                   or a browser part); without the race
#                                   detector when SCREENS_RACE_DETECTOR=0,
#                                   as ci-local.sh's light form runs the
#                                   browser suite
#
# scripts/ci-local.sh runs the same parts one after another (cisplit3): its
# one go test of the whole web workspace, and its light form's one go test
# of the browser suite, were stopped by -timeout 30m in the browser suite
# (1806 s, batch 122's gate on 13 December, the suite grown by its 27
# browser tests), as GitHub's single job had been before cisplit2.
#
# The whole is `go list ./internal/web/... ./internal/web/e2e
# ./cmd/erp-web/...`: the browser suite by name as well, so that were it to
# leave the module's packages, go list fails rather than the pattern
# passing without it. SCREENS_RACE_GO (default go) and SCREENS_RACE_ROOT
# (default the repository) are for scripts/test-screens-race.sh.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="${SCREENS_RACE_ROOT:-$(dirname "$here")}"
go="${SCREENS_RACE_GO:-go}"
export LC_ALL=C # ci-shards.sh's sort order, which the lists below are compared in
E2E_PARTS=5
e2e_dir=internal/web/e2e
parts=()
for ((i = 1; i <= E2E_PARTS; i++)); do parts+=("e2e-$i"); done
parts+=(web rest)

usage() {
  echo "usage: screens-race.sh parts, screens-race.sh run-all [browser], screens-race.sh packages|run $(
    IFS='|'
    echo "${parts[*]}"
  ), screens-race.sh tests e2e-N, or screens-race.sh check" >&2
  exit 2
}

whole() {
  (cd "$root" && "$go" list ./internal/web/... ./internal/web/e2e ./cmd/erp-web/...) | sort -u
}

# Every command substitution below is checked with || return or || exit:
# set -e does not reach into one (bash 3.2 has no inherit_errexit), and go
# list printing some packages before it fails on another must not pass as
# the whole (review:batch120).

# e2e_part PART prints N for a browser part e2e-N, and fails for any other.
e2e_part() {
  local n
  case "$1" in e2e-*) n="${1#e2e-}" ;; *) return 1 ;; esac
  [[ "$n" =~ ^[1-9][0-9]*$ ]] && [ "$n" -le "$E2E_PARTS" ] || return 1
  echo "$n"
}

# group PART prints the packages' group of a part: e2e for each browser
# part, which all run the one package.
group() {
  if e2e_part "$1" >/dev/null; then echo e2e; return; fi
  case "$1" in web | rest) echo "$1" ;; *) usage ;; esac
}

# packages_of GROUP prints a group's import paths.
packages_of() {
  local module all
  module="$(cd "$root" && "$go" list -m)" || return 1
  all="$(whole)" || return 1
  case "$1" in
  e2e) grep -Fx "$module/$e2e_dir" <<<"$all" || true ;;
  web) grep -Fx "$module/internal/web" <<<"$all" || true ;;
  rest) grep -Fvx -e "$module/$e2e_dir" -e "$module/internal/web" <<<"$all" || true ;;
  esac
}

# packages PART prints PART's import paths.
packages() {
  local g
  g="$(group "$1")" || exit 2
  packages_of "$g"
}

# tests_of N K prints the test functions of part N of K of the browser
# suite, read from its test files; tests_of 1 1 is all of them.
tests_of() {
  CI_SHARDS_ROOT="$root" "$here/ci-shards.sh" tests "$e2e_dir" "$1" "$2" all
}

# tests PART prints the test functions of a browser part.
tests() {
  local n
  n="$(e2e_part "$1")" || usage
  tests_of "$n" "$E2E_PARTS"
}

# check_e2e fails unless the browser suite's parts each hold a test and
# together hold each of its test functions once.
check_e2e() {
  local n list dealt="" all failed=0
  all="$(tests_of 1 1)" || return 1
  for ((n = 1; n <= E2E_PARTS; n++)); do
    list="$(tests_of "$n" "$E2E_PARTS")" || return 1
    if [ -z "$list" ]; then
      echo "screens-race: part e2e-$n has no test" >&2
      failed=1
    fi
    dealt+="$list"$'\n'
  done
  dealt="$(grep -v '^$' <<<"$dealt" | sort || true)"
  if [ -n "$(uniq -d <<<"$dealt")" ]; then
    echo "screens-race: tests in two browser parts: $(uniq -d <<<"$dealt" | tr '\n' ' ')" >&2
    failed=1
  fi
  if [ -z "$all" ] || [ "$(uniq <<<"$dealt")" != "$all" ]; then
    echo "screens-race: tests in no browser part: $(comm -13 <(uniq <<<"$dealt") <(echo "$all") | tr '\n' ' ')" >&2
    failed=1
  fi
  return "$failed"
}

check() {
  local g list union="" failed=0 matrix want all
  all="$(whole)" || return 1
  for g in e2e web rest; do
    list="$(packages_of "$g")" || return 1
    if [ -z "$list" ]; then
      echo "screens-race: part $g has no package" >&2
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
  check_e2e || failed=1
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

# verify_e2e fails unless every test the compiled browser suite lists (built
# as the run that follows builds it, so it reuses the build) is in a part: the parts are
# dealt from the test files, and this asks the binary. One way only: a name
# the files show but the binary lacks (a file another platform's build
# would compile) runs nothing and loses no test; the suite has no build
# constraints today.
verify_e2e() {
  local listed all missing
  # shellcheck disable=SC2086 # $race is one flag or none
  listed="$(cd "$root" && "$go" test $race -list '.*' "./$e2e_dir")" || return 1
  all="$(tests_of 1 1)" || return 1
  missing="$(comm -23 <(grep -E '^(Test|Fuzz|Example)' <<<"$listed" | sort -u || true) <(echo "$all"))"
  if [ -n "$missing" ]; then
    echo "screens-race: tests of $e2e_dir that no part runs: $(tr '\n' ' ' <<<"$missing")" >&2
    return 1
  fi
}

run() {
  local list names
  group "$1" >/dev/null || exit 2
  list="$(packages "$1")" || exit 1
  [ -n "$list" ] || {
    echo "screens-race: part $1 has no package" >&2
    exit 1
  }
  if ! e2e_part "$1" >/dev/null; then
    echo "screens-race: part $1: $(tr '\n' ' ' <<<"$list")"
    # shellcheck disable=SC2086 # one argument per import path
    (cd "$root" && "$go" test $race -shuffle=on -count=1 -timeout 30m $list)
    return
  fi
  verify_e2e || exit 1
  names="$(tests "$1")" || exit 1
  [ -n "$names" ] || {
    echo "screens-race: part $1 has no test" >&2
    exit 1
  }
  echo "screens-race: part $1: $list, $(wc -l <<<"$names" | tr -d ' ') of its tests: $(tr '\n' ' ' <<<"$names")"
  # shellcheck disable=SC2086 # $race is one flag or none
  (cd "$root" && "$go" test $race -shuffle=on -count=1 -timeout 30m -run "^($(paste -sd'|' - <<<"$names"))\$" "./$e2e_dir")
}

# run_all runs every part (with browser, the browser suite's parts alone),
# one after another, each in a subshell of its own so that one failing does
# not stop the others; it fails when one failed, and when none ran (a part
# list read wrong must not pass as a gate that ran nothing).
run_all() {
  local p ran=0 failed=0 todo=("${parts[@]}")
  if [ "${1:-}" = browser ]; then
    todo=()
    for ((p = 1; p <= E2E_PARTS; p++)); do todo+=("e2e-$p"); done
  fi
  for p in "${todo[@]}"; do
    ran=$((ran + 1))
    # Left of ||, set -e is off in the subshell: run checks each of its
    # steps itself and returns go test's status, so keep it that way.
    (run "$p") || failed=1
  done
  if [ "$ran" -eq 0 ]; then
    echo "screens-race: run-all ran no part" >&2
    return 1
  fi
  return "$failed"
}

race=-race
if [ "${SCREENS_RACE_DETECTOR:-1}" = 0 ]; then race=""; fi

case "${1:-}" in
run-all) [ "$#" -eq 1 ] || { [ "$#" -eq 2 ] && [ "$2" = browser ]; } || usage; check && run_all "${2:-}" ;;
parts) [ "$#" -eq 1 ] || usage; printf '%s\n' "${parts[@]}" ;;
packages) [ "$#" -eq 2 ] || usage; packages "$2" ;;
tests) [ "$#" -eq 2 ] || usage; tests "$2" ;;
run) [ "$#" -eq 2 ] || usage; run "$2" ;;
check) [ "$#" -eq 1 ] || usage; check ;;
*) usage ;;
esac
