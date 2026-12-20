#!/usr/bin/env bash
# The shards GitHub runs the race suite and the coverage gate in (06 §6.5,
# PO 2026-11-10): the suite takes too long for one runner, so ci.yml runs
# it as parallel jobs, each one shard. The shards are computed, never
# listed: the packages come from `go list ./...`, so a new package lands in
# a shard without anyone naming it, and `check` fails when a package or a
# test of a split package would land in none or in two.
#
#   ci-shards.sh plan race|coverage|short
#                                        one line per piece: shard, package
#                                        directory, piece, cost; the piece
#                                        is - (the whole package), I/K (part
#                                        I of K), TestName (a test run alone,
#                                        three times), TestName#R (run R of
#                                        3 of a test run alone) or
#                                        TestName#once (a test of ONCE, run
#                                        once); short has one shard
#   ci-shards.sh matrix                  race=[1,…] and coverage=[1,…] for
#                                        GITHUB_OUTPUT (the jobs' matrices)
#   ci-shards.sh check                   every package in exactly one shard
#                                        (each part of a split one), every
#                                        test function of a split package in
#                                        exactly one piece, each test of
#                                        ONCE run once and no other, no
#                                        piece of the short plan over
#                                        SHORT_SPLIT, and ci.yml's coverage
#                                        jobs equal to the plan
#   ci-shards.sh tests DIR PART PARTS [MODE]
#                                        the test functions of one part
#                                        (those not run alone) of the race
#                                        plan, or of MODE's (short); MODE
#                                        all deals every test function, none
#                                        run alone (scripts/screens-race.sh's
#                                        parts of the browser suite)
#   ci-shards.sh verify DIR PARTS [FLAG] the parts hold every test the
#                                        compiled test binary lists (go test
#                                        FLAG... -list), the race plan's
#                                        parts; run race and run short do
#                                        it for their own plan's
#   ci-shards.sh run race|coverage N     runs shard N (coverage: writes
#                                        COVERAGE_DIR/shard-N.profile)
#   ci-shards.sh run package DIR         runs one package as the race plan
#                                        does, in all its shards: whole, or
#                                        each of its pieces in a go test of
#                                        its own (scripts/ci-local.sh's full
#                                        form, for the browser suite)
#   ci-shards.sh run short               the suite in short mode without
#                                        the race detector (ci.yml's short
#                                        job), a heavy package in parts
#   ci-shards.sh gate                    the coverage gate on the profile of
#                                        every shard of the plan, each of
#                                        which must be in COVERAGE_DIR
#
# Weights. scripts/ci-shard-weights.txt holds the seconds one race run of a
# package took on a GitHub runner, two packages at a time (`-p 2`), for the
# packages that take 20 s or more; any other package counts as DEFAULT. A
# weight only balances the shards: a package without one is still tested.
#
# The race plan. A package's cost is three times its weight, for the three
# shuffled runs. One whose three runs cost more than SPLIT seconds is split
# into parts by test function (sorted by name, dealt round robin), each run
# with -run on its own, so a part costs half as much again as its share: it
# has the job to itself instead of sharing it two at a time. The pieces are
# dealt, heaviest first, to the lightest of ceil(total / CAP) shards.
#
# SPLIT and CAP (2026-12-06, from the weights of that day and a model of a
# shard's time checked against 60 shards' logs to within 2 minutes: the
# whole packages two at a time, then each piece alone). With CAP 2300 a
# shard is 21 to 33 minutes of tests behind about 4 of set-up and race
# build, a job of 25 to 37 minutes on a runner of usual speed; a runner
# 1.45 times slower, as some are, still ends the longest near 52, inside
# the job's 60. SPLIT 1500 keeps a package whole up to 25 minutes for its
# three runs, where it shares the job with another package; split, its
# parts run alone and cost the job twice the time. 1500 s is also the most
# one go test of three runs may plan for: on a slow runner it takes some
# 36 minutes, inside go test's 45 (run_race). Until 2026-12-06 SPLIT was
# 1200 and CAP 2400, which with weights a month old planned 21 shards that
# took 15 to 48 minutes and stopped two at 60.
#
# Tests run alone. A line "SECONDS DIR TestName" in the weights gives one
# race run of that test function, measured on its own: the test leaves its
# package's parts and becomes a piece of its own, and the package's other
# tests (its weight less the test's) are planned as above, as parts 1/1
# … K/K run with -run even when K is 1. A test whose three runs cost more
# than SPLIT is run as three pieces, TestName#1 to #3, each `-count=1
# -shuffle=on`, which the plan deals to different shards like any heavy
# piece; otherwise it is one piece of three runs. This is for a test too
# long to share a part: the walkthrough (cmd/erp's TestWalkthrough, which
# runs scripts/walkthrough.sh) took some 13 minutes a run on 2026-11-13
# with 78 steps and grows with every slice, so its three runs in one go
# test passed the 35-minute limit (PR #121, run 43451866743). Run apart,
# each run has the limit to itself: a run would have to grow to some 35
# minutes, about three times the walkthrough's size then, before the
# walkthrough itself needs splitting. Three runs in three processes still
# run a test three times shuffled; what they give up is a second run in
# the same process, which the walkthrough, a fresh database and a fresh
# script each run, does not use (since 2026-11-30 the walkthrough runs
# once: below). A piece run alone costs half as much
# again as its seconds, as a part does. It is also for a test so much
# heavier than its package's others that the part dealt it would take
# twice as long as the rest: internal/integration's database-failure
# tests (2026-12-06, the weights' comment).
#
# Tests run once. ONCE lists, as "DIR TestName" entries separated by
# commas, the tests the race plan runs once instead of three times: one
# piece, TestName#once, `-count=1 -shuffle=on` under -race like every
# other piece. It is the walkthrough alone (product owner 2026-11-30):
# its test builds erp and erp-server with a plain `go build`, so under
# `go test -race` only the test process, which starts them and reads
# their output, is race-built, and its three runs were three identical
# runs of binaries without the race detector (1497, 1830 and 2041 s in
# PR #157's run 46191667623). A
# test of ONCE needs a weight line of its own (it is run alone), and
# `check` fails when it has none, when it is planned other than once, or
# when a piece runs once that ONCE does not name: no other test can lose
# its three runs by a change to the weights.
#
# The coverage plan deals whole packages to COVERAGE_SHARDS shards the same
# way. ci.yml's coverage job restores one profile per shard, each in a step
# of its own, which `check` holds equal to the plan; and `gate` names the
# profiles itself, one per shard of the plan, so that no list in the
# workflow can fall short of it: a shard whose profile is not there fails
# the gate.
#
# The short plan (2026-12-06, shortsplit). ci.yml's short job runs the
# suite once in short mode without the race detector, under go test's
# -timeout 20m for each package. scripts/ci-short-weights.txt holds the
# seconds one such run of a package took there, in the same form as the
# race weights; a package whose run exceeds SHORT_SPLIT, half the limit,
# is split into parts by test function exactly as the race plan splits
# (sorted, dealt round robin, a test with a line of its own run apart),
# each part planned at its package's seconds over the parts, at most
# SHORT_SPLIT; `check` fails on a piece planned over it. Every other
# package runs in one go test as before, and the parts, one go test each,
# run one after another beside it (run_short). internal/integration took
# 934 s on PR #182 and 1206 s, over the limit with no test failed, on a
# slow runner on PR #184 (run 47691434030).
#
# CI_SHARDS_PACKAGES names a file of package directories to plan instead of
# `go list`'s, and CI_SHARDS_ROOT the tree they are in: the script's tests
# (scripts/test-ci-shards.sh) set both.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="${CI_SHARDS_ROOT:-$(dirname "$here")}"
weights="${CI_SHARDS_WEIGHTS:-$here/ci-shard-weights.txt}"
short_weights="${CI_SHARDS_SHORT_WEIGHTS:-$here/ci-short-weights.txt}"
workflow="${CI_SHARDS_WORKFLOW:-$root/.github/workflows/ci.yml}"
DEFAULT="${CI_SHARDS_DEFAULT:-10}"
SPLIT="${CI_SHARDS_SPLIT:-1500}"
CAP="${CI_SHARDS_CAP:-2300}"
COVERAGE_SHARDS="${CI_SHARDS_COVERAGE:-4}"
SHORT_SPLIT="${CI_SHARDS_SHORT_SPLIT:-600}" # half of the short job's -timeout 20m
# The script's tests set CI_SHARDS_ONCE, empty included, for their trees.
ONCE="${CI_SHARDS_ONCE-cmd/erp TestWalkthrough}"
export LC_ALL=C # one sort order on every machine: the plan must not differ between jobs
# once_set is the awk that reads ONCE (passed as -v once) into single[], for
# plan and check_plan alike.
once_set='BEGIN { m = split(once, o, ","); for (i = 1; i <= m; i++) single[o[i]] = 1 }'
# active is the weights file whose three-field lines alone() reads: the
# race weights, or the short ones while the short plan is checked or run.
active="$weights"

# weights_of MODE prints the weights file of a plan; all has none, so no
# test is run alone.
weights_of() {
  case "$1" in
  short) echo "$short_weights" ;;
  all) echo /dev/null ;;
  *) echo "$weights" ;;
  esac
}

# packages prints the directory of every package, relative to the root.
packages() {
  if [ -n "${CI_SHARDS_PACKAGES:-}" ]; then
    grep -v '^$' "$CI_SHARDS_PACKAGES" | sort -u
    return
  fi
  local out
  # -find: the packages' directories, without resolving what they import.
  out="$(cd "$root" && go list -find -f '{{.Dir}}' ./...)" || return 1
  [ -n "$out" ] || { echo "ci-shards: go list found no package" >&2; return 1; }
  sed -e "s#^$(cd "$root" && pwd -P)/##" -e "s#^$(cd "$root" && pwd -P)\$#.#" <<<"$out" | sort -u
}

# plan MODE prints "shard dir piece cost", sorted by shard.
plan() {
  local mode="$1" pkgs
  local runs=3 dear=1.5 lim="$SPLIT" once="$ONCE"
  case "$mode" in
  race | coverage) ;;
  # One run, in a job of its own: a part costs its share, no more.
  short) runs=1 dear=1 lim="$SHORT_SPLIT" once="" ;;
  *) echo "ci-shards: plan race|coverage|short" >&2; return 2 ;;
  esac
  pkgs="$(packages)" || return 1
  awk -v mode="$mode" -v def="$DEFAULT" -v lim="$lim" -v once="$once" -v r="$runs" -v f="$dear" '
    function count(cost) { return cost > lim ? int(cost / lim) + (int(cost / lim) * lim < cost) : 1 }
    '"$once_set"'
    FNR == NR {
      if ($0 ~ /^#/) next
      if (NF == 2) w[$2] = $1
      if (NF == 3) { alone[$2] = alone[$2] " " $3; t[$2 " " $3] = $1; tsum[$2] += $1 }
      next
    }
    {
      s = ($1 in w) ? w[$1] : def
      if (mode == "coverage") { printf "%.0f %s -\n", s, $1; next }
      if (!($1 in alone)) {
        k = count(r * s)
        if (k == 1) printf "%.0f %s -\n", r * s, $1
        else for (i = 1; i <= k; i++) printf "%.0f %s %d/%d\n", r * s / k * f, $1, i, k
        next
      }
      s -= tsum[$1]
      if (s < def) s = def
      k = count(r * s)
      for (i = 1; i <= k; i++) printf "%.0f %s %d/%d\n", r * s / k * f, $1, i, k
      n = split(substr(alone[$1], 2), names, " ")
      for (j = 1; j <= n; j++) {
        c = r * t[$1 " " names[j]]
        if (($1 " " names[j]) in single) printf "%.0f %s %s#once\n", c / r * f, $1, names[j]
        else if (r == 3 && c > lim) for (i = 1; i <= 3; i++) printf "%.0f %s %s#%d\n", c / 3 * f, $1, names[j], i
        else printf "%.0f %s %s\n", c * f, $1, names[j]
      }
    }' "$(weights_of "$mode")" - <<<"$pkgs" | sort -k1,1nr -k2,2 -k3,3 |
    awk -v mode="$mode" -v cap="$CAP" -v fixed="$COVERAGE_SHARDS" '
      { cost[NR] = $1; line[NR] = $2 " " $3 " " $1; total += $1 }
      END {
        k = fixed
        if (mode == "race") { k = int(total / cap); if (k * cap < total) k++ }
        if (mode == "short") k = 1
        if (k < 1) k = 1
        for (n = 1; n <= NR; n++) {
          best = 1
          for (s = 2; s <= k; s++) if (load[s] + 0 < load[best] + 0) best = s
          load[best] += cost[n]
          print best, line[n]
        }
      }' | sort -k1,1n -k2,2 -k3,3
}

# functions DIR prints a package's Test, Fuzz and Example functions (what
# -run selects), sorted.
functions() {
  # grep exits 1 on a package without test functions: an empty part, which
  # check refuses.
  { grep -hoE '^func (Test|Fuzz|Example)[A-Za-z0-9_]*\(' "$root/$1"/*_test.go 2>/dev/null || true; } |
    sed -e 's/^func //' -e 's/($//' | { grep -vx TestMain || true; } | sort -u
}

# alone DIR prints the test functions of a package the weights run alone.
alone() {
  awk -v dir="$1" '$0 !~ /^#/ && NF == 3 && $2 == dir {print $3}' "$active" | sort -u
}

# tests DIR PART PARTS prints the test functions of one part of a package:
# its functions not run alone, dealt round robin.
tests() {
  local dir="$1" part="$2" parts="$3"
  functions "$dir" | { grep -vxF -f <(alone "$dir"; echo TestMain) || true; } |
    awk -v part="$part" -v parts="$parts" '(NR - 1) % parts == part - 1'
}

# pattern DIR PART PARTS prints the -run expression of one part.
pattern() {
  local names
  names="$(tests "$@" | paste -sd'|' -)"
  [ -n "$names" ] || { echo "ci-shards: part $2 of $3 of $1 has no test" >&2; return 1; }
  echo "^($names)\$"
}

# check_plan MODE fails unless every package is in exactly one shard, once
# per piece, and every test function of a package in pieces in exactly one
# of them, a test the weights run alone included; and, in the race plan,
# each test of ONCE in one piece run once and no other test run once; in
# the short plan, no piece over SHORT_SPLIT.
check_plan() {
  local mode="$1" planned pkgs rc=0 dir parts name over
  active="$(weights_of "$mode")"
  planned="$(plan "$mode")" || return 1
  if [ "$mode" = short ]; then
    over="$(awk -v lim="$SHORT_SPLIT" '$4 > lim {print $2, $3, $4}' <<<"$planned")"
    if [ -n "$over" ]; then
      echo "ci-shards: short pieces planned over $SHORT_SPLIT s, half of go test's limit:" >&2
      echo "$over" >&2
      rc=1
    fi
  fi
  pkgs="$(packages)" || return 1
  if ! diff <(awk '{print $2}' <<<"$planned" | sort -u) <(echo "$pkgs") >/dev/null; then
    echo "ci-shards: the $mode plan does not hold exactly the packages go list names:" >&2
    diff <(awk '{print $2}' <<<"$planned" | sort -u) <(echo "$pkgs") >&2 || true
    rc=1
  fi
  # Each (package, piece) once; a package whole or in pieces, not both;
  # its parts numbered 1..K; a test run alone in one piece or in runs 1..3.
  if ! awk -v mode="$mode" -v once="$ONCE" '
      '"$once_set"'
      { seen[$2 " " $3]++ }
      $3 == "-" { whole[$2] = 1; next }
      $3 ~ /^[0-9]+\/[0-9]+$/ {
        split($3, f, "/"); n[$2]++
        if (($2 in k) && k[$2] != f[2] || f[1] < 1 || f[1] > f[2]) { print "part out of order: " $2 " " $3; bad = 1 }
        k[$2] = f[2]; next
      }
      { name = $3; sub(/#.*/, "", name); pieced[$2] = 1
        if ($3 == name) together[$2 " " name]++
        else if ($3 ~ /#[123]$/) runs[$2 " " name]++
        else if ($3 ~ /#once$/) alone1[$2 " " name]++
        else { print "run out of order: " $2 " " $3; bad = 1 } }
      END { for (x in seen) if (seen[x] != 1) { print "twice: " x; bad = 1 }
            for (p in whole) if ((p in n) || (p in pieced)) { print "whole and in pieces: " p; bad = 1 }
            for (p in n) if (n[p] != k[p]) { print "parts missing: " p; bad = 1 }
            for (p in pieced) if (!(p in n)) { print "no part for the other tests of: " p; bad = 1 }
            for (x in together) if (x in runs) { print "run alone both ways: " x; bad = 1 }
            for (x in runs) if (runs[x] != 3) { print "runs missing: " x; bad = 1 }
            # Defence in depth: plan writes #once only for a test of ONCE.
            for (x in alone1) if (!(x in single) || (x in together) || (x in runs)) { print "run once but not of ONCE: " x; bad = 1 }
            if (mode == "race") for (x in single) if (!(x in alone1)) { print "of ONCE but not run once (no weight line of its own?): " x; bad = 1 }
            exit bad }' <<<"$planned" >&2; then
    echo "ci-shards: the $mode plan repeats or misses a piece" >&2
    rc=1
  fi
  while read -r dir parts; do
    local all="" dealt="" i
    all="$(functions "$dir")"
    while read -r name; do
      if ! grep -qxF "$name" <<<"$all"; then
        echo "ci-shards: $dir has no test $name, which the weights run alone" >&2
        rc=1
      fi
      dealt+="$name"$'\n'
    done < <(alone "$dir")
    for i in $(seq 1 "$parts"); do
      pattern "$dir" "$i" "$parts" >/dev/null || rc=1
      dealt+="$(tests "$dir" "$i" "$parts")"$'\n'
    done
    if [ "$(grep -v '^$' <<<"$dealt" | sort)" != "$all" ]; then
      echo "ci-shards: the pieces of $dir do not hold each of its test functions once" >&2
      rc=1
    fi
  done < <(awk '$3 ~ /^1\// {split($3, f, "/"); print $2, f[2]}' <<<"$planned")
  return "$rc"
}

# check_workflow fails unless ci.yml's coverage gate restores the profile
# of each shard of the plan, once: the shard jobs' matrix comes from
# `matrix`, but the gate restores each profile in a step of its own, which
# a workflow cannot loop over.
check_workflow() {
  local want got
  want="$(seq 1 "$COVERAGE_SHARDS" | paste -sd' ' -)"
  got="$(sed -n 's/^ *restore-keys: coverage-.*-shard\([0-9][0-9]*\)-$/\1/p' "$workflow" | sort -n | paste -sd' ' -)"
  if [ "$got" != "$want" ]; then
    echo "ci-shards: $workflow restores the coverage profiles of shards [$got], the plan has [$want]" >&2
    return 1
  fi
}

# verify_tests DIR PARTS fails unless every test go test would run in the
# package is in a part: the parts are found by reading the test files, and
# this asks the compiled test binary. Flags for go test come after.
verify_tests() {
  local dir="$1" parts="$2" listed dealt="" i missing
  shift 2
  listed="$(cd "$root" && go test "$@" -list '.*' "./$dir" | grep -E '^(Test|Fuzz|Example)' | sort -u)" || return 1
  dealt="$(alone "$dir")"$'\n'
  for i in $(seq 1 "$parts"); do dealt+="$(tests "$dir" "$i" "$parts")"$'\n'; done
  missing="$(comm -23 <(echo "$listed") <(grep -v '^$' <<<"$dealt" | sort -u))"
  if [ -n "$missing" ]; then
    echo "ci-shards: tests of $dir that no part runs:" >&2
    echo "$missing" >&2
    return 1
  fi
}

# piece_expr DIR PIECE FLAG sets expr, which the caller declares, to the
# -run expression of one piece of a plan other than a whole package: a
# part's tests, or a test run alone without its #run suffix. Before a
# package's first part it asks the test binary, built with go test FLAG,
# for its tests (verify_tests). It returns 1 when either fails, and leaves
# expr empty when the part has no test, as then there is nothing to run;
# a failed verify_tests leaves expr set, so the part still runs.
piece_expr() {
  local dir="$1" piece="$2" flag="$3" rc=0
  expr=""
  case "$piece" in
  */*)
    if [ "${piece%/*}" = 1 ]; then verify_tests "$dir" "${piece#*/}" "$flag" || rc=1; fi
    expr="$(pattern "$dir" "${piece%/*}" "${piece#*/}")" || return 1
    ;;
  *) expr="^${piece%#*}\$" ;;
  esac
  return "$rc"
}

# run_race N runs shard N's pieces: the whole packages together, two at a
# time, then each other piece on its own. Every piece runs even after one
# fails, so one job shows every failure of its shard.
run_race() {
  local n="$1" planned mine whole=() rc=0 dir
  planned="$(plan race)" || return 1
  mine="$(awk -v n="$n" '$1 == n' <<<"$planned")"
  [ -n "$mine" ] || { echo "ci-shards: the race plan has no shard $n" >&2; return 1; }
  echo "shard $n of $(awk 'END {print $1}' <<<"$planned"):"
  awk '{ p = $3; if (p ~ /\//) p = " part " p; else if (p ~ /#once$/) { sub(/#once$/, "", p); p = " " p " once" } else if (p ~ /#/) { sub(/#/, " run ", p); p = " " p " of 3" } else if (p != "-") p = " " p; else p = ""
         printf "  %s%s (%s)\n", $2, p, $4 }' <<<"$mine"
  cd "$root"
  while read -r dir; do whole+=("./$dir"); done < <(awk '$3 == "-" {print $2}' <<<"$mine")
  # -timeout 45m on each go test below: a shard is planned at 21 to 33
  # minutes of tests in all, and no package or piece at more than 25 for
  # its three runs (SPLIT; a test whose three runs would exceed that is run
  # as three pieces), so the limit guards against a hang, which go test
  # then names before the job's 60 minutes stop the runner. The
  # walkthrough's one run was the exception: up to 42 minutes on
  # 2026-12-05, stopped at 45 twice on PR #186, about 16 locally since
  # walkrace (the weights' comment). It was 35m
  # until PR #158: one of the walkthrough's three race runs, alone, was
  # still running at 35 minutes (the other two took about 31 and 33) and
  # go test stopped a run that was slow, not hung.
  if [ "${#whole[@]}" -gt 0 ]; then
    go test -race -shuffle=on -count=3 -timeout 45m -p 2 "${whole[@]}" || rc=1
  fi
  race_pieces "$(awk '$3 != "-" {print $2, $3}' <<<"$mine")" || rc=1
  return "$rc"
}

# race_pieces PIECES runs each "dir piece" line of PIECES, pieces of the
# race plan other than a whole package, in a go test of its own: three
# runs, or one for a run of a test run alone (#1 to #3) or of ONCE. Every
# piece runs even after one fails.
race_pieces() {
  local rc=0 dir piece expr count
  while read -r dir piece; do
    [ -n "$dir" ] || continue
    count=3
    case "$piece" in *'#once' | *'#'[123]) count=1 ;; esac
    piece_expr "$dir" "$piece" -race || rc=1
    [ -n "$expr" ] || continue
    go test -race -shuffle=on -count="$count" -timeout 45m -run "$expr" "./$dir" || rc=1
  done <<<"$1"
  return "$rc"
}

# run_package DIR runs one package of the race plan as its shards would,
# one piece after another: a package the plan keeps whole in one go test
# of three runs, a split one piece by piece (race_pieces). The full form
# of scripts/ci-local.sh runs the browser suite so: in one go test its
# three runs outgrew go test's limit (some 30 minutes a run without the
# race detector by December 2026), while its parts are planned to fit
# one each.
run_package() {
  local dir="$1" planned mine
  planned="$(plan race)" || return 1
  mine="$(awk -v d="$dir" '$2 == d {print $2, $3}' <<<"$planned")"
  [ -n "$mine" ] || { echo "ci-shards: the race plan has no package $dir" >&2; return 1; }
  cd "$root"
  if [ "$mine" = "$dir -" ]; then
    echo "$dir whole"
    go test -race -shuffle=on -count=3 -timeout 45m "./$dir"
    return
  fi
  echo "$dir in $(wc -l <<<"$mine" | tr -d ' ') pieces: $(awk '{print $2}' <<<"$mine" | paste -sd' ' -)"
  race_pieces "$mine"
}

# run_short runs the short plan: the whole packages in one go test as the
# short job always ran the suite (default -p, four on the runner's four
# cores), and beside it, in the background, each other piece in a go test
# of its own, one after another; so five test binaries run at a time where
# four did, against the same PostgreSQL. Beside, not after: the package
# split took 934 s of the step's 39 minutes on PR #182 while the other
# packages ran, so after them it would add some 15 minutes to a job of 51
# (limit 90) and leave the runners' minutes otherwise the same. Every
# piece runs even after one fails, so one run shows every failure, and
# each piece is named as it starts and again if it fails.
run_short() {
  local planned whole=() rc=0 dir lane
  active="$short_weights"
  planned="$(plan short)" || return 1
  echo "short mode: $(awk '$3 == "-"' <<<"$planned" | wc -l | tr -d ' ') packages in one go test; in pieces, beside it:"
  awk '$3 != "-" { p = $3; if (p ~ /\//) p = "part " p; printf "  %s %s (%s s)\n", $2, p, $4 }' <<<"$planned"
  cd "$root"
  while read -r dir; do whole+=("./$dir"); done < <(awk '$3 == "-" {print $2}' <<<"$planned")
  short_pieces "$planned" &
  lane=$!
  # The -timeout 20m here and in short_pieces is each package's (or
  # piece's) limit, as before the split: SHORT_SPLIT keeps a piece's
  # planned time at half of it.
  if [ "${#whole[@]}" -gt 0 ] && ! go test -short -count=1 -timeout 20m "${whole[@]}"; then
    echo "ci-shards: short: the go test of the whole packages failed (go test names them above)" >&2
    rc=1
  fi
  wait "$lane" || rc=1
  return "$rc"
}

# short_pieces PLANNED runs the short plan's pieces, one go test each, the
# first part of a package after asking its test binary for its tests.
short_pieces() {
  local rc=0 dir piece expr
  while read -r dir piece; do
    piece_expr "$dir" "$piece" -short || rc=1
    [ -n "$expr" ] || continue
    # Named before it runs, so that a piece that passes is named too: its
    # `ok` line is the package's first after this one (one piece at a time).
    echo "ci-shards: short: $dir $piece"
    if ! go test -short -count=1 -timeout 20m -run "$expr" "./$dir"; then
      echo "ci-shards: short: $dir $piece failed" >&2
      rc=1
    fi
  done < <(awk '$3 != "-" {print $2, $3}' <<<"$1")
  return "$rc"
}

# profile N is where shard N's coverage profile is kept.
profile() {
  echo "${COVERAGE_DIR:?COVERAGE_DIR: the directory of the coverage profiles}/shard-$1.profile"
}

# coverage_gate applies the gate to the profiles of all the plan's shards
# (scripts/coverage.sh gate, which refuses a missing or empty one).
coverage_gate() {
  local profiles=() n out
  for n in $(seq 1 "$COVERAGE_SHARDS"); do
    out="$(profile "$n")" || return 1
    profiles+=("$out")
  done
  "$here/coverage.sh" gate "${profiles[@]}"
}

# run_coverage N runs shard N's packages instrumented and leaves their
# reduced profile in COVERAGE_DIR (scripts/coverage.sh run).
run_coverage() {
  local n="$1" planned pkgs=() dir out
  out="$(profile "$n")" || return 1
  planned="$(plan coverage)" || return 1
  while read -r dir; do pkgs+=("./$dir"); done < <(awk -v n="$n" '$1 == n {print $2}' <<<"$planned")
  [ "${#pkgs[@]}" -gt 0 ] || { echo "ci-shards: the coverage plan has no shard $n" >&2; return 1; }
  echo "coverage shard $n of $COVERAGE_SHARDS: ${pkgs[*]}"
  cd "$root"
  mkdir -p "$(dirname "$out")"
  "$here/coverage.sh" run "$out" "${pkgs[@]}"
}

case "${1:-}" in
plan) plan "${2:-}" ;;
matrix)
  for mode in race coverage; do
    planned="$(plan "$mode")"
    echo "$mode=[$(awk '{print $1}' <<<"$planned" | sort -un | paste -sd, -)]"
  done
  ;;
check)
  rc=0
  check_plan race || rc=1
  check_plan coverage || rc=1
  check_plan short || rc=1
  check_workflow || rc=1
  [ "$rc" = 0 ] && echo "ci-shards: $(packages | wc -l | tr -d ' ') packages, each in one race shard of $(plan race | awk 'END {print $1}') and one coverage shard of $COVERAGE_SHARDS; $(plan short | awk '$3 ~ /^1\// {n++} END {print n + 0}') in parts in the short job"
  exit "$rc"
  ;;
tests)
  case "${5:-race}" in race | short | all) ;; *) echo "ci-shards: tests DIR PART PARTS [race|short|all]" >&2; exit 2 ;; esac
  active="$(weights_of "${5:-race}")"
  tests "${2:?DIR}" "${3:?PART}" "${4:?PARTS}"
  ;;
verify)
  shift
  verify_tests "$@"
  ;;
gate) coverage_gate ;;
run)
  case "${2:-}" in
  race) run_race "${3:?shard number}" ;;
  coverage) run_coverage "${3:?shard number}" ;;
  package) run_package "${3:?package directory}" ;;
  short) run_short ;;
  *) echo "ci-shards: run race|coverage N | run package DIR | run short" >&2; exit 2 ;;
  esac
  ;;
*)
  echo "usage: ci-shards.sh plan race|coverage|short | matrix | check | tests DIR PART PARTS [MODE] | verify DIR PARTS [FLAG...] | run race|coverage N | run package DIR | run short | gate" >&2
  exit 2
  ;;
esac
