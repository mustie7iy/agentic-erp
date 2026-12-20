#!/usr/bin/env bash
# Tests scripts/ci-shards.sh on a package list and a tree made here: that
# every package lands in exactly one shard without being named anywhere,
# that a heavy package is split by test function with each function in
# exactly one part, and that the checks fail when one would be left out
# (06 §6.5). The plan of the real tree is checked where Go is at hand:
# `ci-shards.sh check` in ci.yml's shards job and in scripts/ci-local.sh.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
# shellcheck source=scripts/lib/on-exit.sh
. "$root/scripts/lib/on-exit.sh"
on_exit 'rm -rf "$work"'
failed=0

tree="$work/tree"
mkdir -p "$tree/internal/heavy" "$tree/internal/huge" "$tree/internal/light" "$tree/.github/workflows"
# heavy: 500 s a run, 1500 s for three, so two parts; huge: three parts.
printf '%s\n' "# seconds package" "500 internal/heavy" "1100 internal/huge" "300 internal/medium" >"$work/weights"
# The short plan: huge over SHORT_SPLIT (600 here), two parts of 400.
printf '%s\n' "# seconds package [test]" "800 internal/huge" "200 internal/heavy" >"$work/short-weights"
printf '%s\n' "# none" >"$work/no-short"
cat >"$tree/internal/heavy/a_test.go" <<'EOF2'
package heavy

func TestMain(m *testing.M) {}
func TestAlpha(t *testing.T) {}
func TestCharlie_x(t *testing.T) {}
func helper() {}
func (s *suite) TestMethod(t *testing.T) {}
EOF2
cat >"$tree/internal/heavy/b_test.go" <<'EOF2'
package heavy_test

func TestBravo(t *testing.T) {}
func FuzzDelta(f *testing.F) {}
func ExampleEcho() {}
func BenchmarkFoxtrot(b *testing.B) {}
EOF2
printf 'package huge\n\nfunc TestOne(t *testing.T) {}\nfunc TestTwo(t *testing.T) {}\nfunc TestThree(t *testing.T) {}\nfunc TestFour(t *testing.T) {}\n' >"$tree/internal/huge/a_test.go"
printf '%s\n' api internal/heavy internal/huge internal/light internal/medium cmd/tool >"$work/packages"
# The workflow's coverage jobs: one save, and one restore per shard.
workflow() { # workflow N... writes a ci.yml restoring the shards N...
  local n
  {
    echo '          key: coverage-${{ github.run_id }}-shard${{ matrix.shard }}-${{ github.run_attempt }}'
    for n in "$@"; do
      echo "          key: coverage-\${{ github.run_id }}-shard$n-\${{ github.run_attempt }}"
      echo "          restore-keys: coverage-\${{ github.run_id }}-shard$n-"
    done
  } >"$tree/.github/workflows/ci.yml"
}
workflow 1 2 3 4

# The trees here have no walkthrough: ONCE is empty unless a test sets it.
# SPLIT and CAP are fixed here, at the values these trees were made for, so
# that tuning the real plan's (ci-shards.sh) does not change these cases.
shards() {
  env CI_SHARDS_ONCE= CI_SHARDS_SPLIT=1200 CI_SHARDS_CAP=2400 CI_SHARDS_SHORT_SPLIT=600 CI_SHARDS_ROOT="$tree" CI_SHARDS_PACKAGES="$work/packages" CI_SHARDS_WEIGHTS="$work/weights" CI_SHARDS_SHORT_WEIGHTS="$work/short-weights" "$root/scripts/ci-shards.sh" "$@"
}
# is NAME GOT WANT
is() {
  if [ "$2" != "$3" ]; then
    echo "FAIL $1: got $2, want $3" >&2
    failed=1
  else
    echo "ok   $1"
  fi
}
# refuses NAME PATTERN CMD... expects CMD to fail with a line matching PATTERN.
refuses() {
  local name="$1" pattern="$2" out status=0
  shift 2
  out="$("$@" 2>&1)" || status=$?
  if [ "$status" = 0 ]; then
    echo "FAIL $name: it passed: $out" >&2
    failed=1
  elif ! grep -Eq -- "$pattern" <<<"$out"; then
    echo "FAIL $name: got $out, want a line matching $pattern" >&2
    failed=1
  else
    echo "ok   $name"
  fi
}

plan="$(shards plan race)"
is "every package is in the race plan, none named in the script" "$(awk '{print $2}' <<<"$plan" | sort -u | paste -sd' ' -)" \
  "api cmd/tool internal/heavy internal/huge internal/light internal/medium"
is "a package over the split limit is split, the others whole" "$(awk '{print $2 ":" $3}' <<<"$plan" | sort | paste -sd' ' -)" \
  "api:- cmd/tool:- internal/heavy:1/2 internal/heavy:2/2 internal/huge:1/3 internal/huge:2/3 internal/huge:3/3 internal/light:- internal/medium:-"
# Costs: heavy 2 x 1125, huge 3 x 1650, medium 900, three at the default 30:
# 8190 in all, so four shards of 2400.
is "the shards are as many as the cost needs" "$(awk '{print $1}' <<<"$plan" | sort -un | paste -sd' ' -)" "1 2 3 4"
is "the heaviest pieces go to different shards" "$(awk '$2 == "internal/huge" {print $1}' <<<"$plan" | sort -u | wc -l | tr -d ' ')" "3"
is "the plan is the same every time" "$(shards plan race)" "$plan"
is "the matrices" "$(shards matrix | paste -sd' ' -)" "race=[1,2,3,4] coverage=[1,2,3,4]"
is "the coverage plan holds each package once, whole" "$(shards plan coverage | awk '{print $2 ":" $3}' | sort | paste -sd' ' -)" \
  "api:- cmd/tool:- internal/heavy:- internal/huge:- internal/light:- internal/medium:-"
is "the coverage shards are as many as asked" "$(CI_SHARDS_COVERAGE=2 shards plan coverage | awk '{print $1}' | sort -un | paste -sd' ' -)" "1 2"

is "a part's tests: Test, Fuzz and Example functions, sorted, dealt in turn" "$(shards tests internal/heavy 1 2 | paste -sd' ' -)" "ExampleEcho TestAlpha TestCharlie_x"
is "the other part's" "$(shards tests internal/heavy 2 2 | paste -sd' ' -)" "FuzzDelta TestBravo"
is "the check passes" "$(shards check)" "ci-shards: 6 packages, each in one race shard of 4 and one coverage shard of 4; 1 in parts in the short job"

echo internal/new >>"$work/packages"
is "a new package lands in a shard without being named" "$(shards plan race | awk '$2 == "internal/new" {print $3}')" "-"
is "and in a coverage shard" "$(shards plan coverage | awk '$2 == "internal/new"' | wc -l | tr -d ' ')" "1"

# A split package needs a test in every part.
printf 'package huge\n\nfunc TestOne(t *testing.T) {}\nfunc TestTwo(t *testing.T) {}\n' >"$tree/internal/huge/a_test.go"
refuses "a part without a test fails the check" "part 3 of 3 of internal/huge has no test" shards check
printf 'package huge\n\nfunc TestOne(t *testing.T) {}\nfunc TestTwo(t *testing.T) {}\nfunc TestThree(t *testing.T) {}\n' >"$tree/internal/huge/a_test.go"

# The workflow restores one profile per coverage shard.
workflow 1 2 3
refuses "a coverage shard the gate does not restore fails the check" "restores the coverage profiles of shards \[1 2 3\], the plan has \[1 2 3 4\]" shards check
workflow 1 2 3 4 5
refuses "a restore without a shard fails the check" "shards \[1 2 3 4 5\], the plan has \[1 2 3 4\]" shards check
workflow 1 2 3 3 4
refuses "a shard restored twice fails the check" "shards \[1 2 3 3 4\]" shards check
workflow 1 2 3 4
is "the check passes again" "$(shards check | wc -l | tr -d ' ')" "1"

# The compiled test binary has the last word on what a package's tests
# are: a stand-in for go lists one the files do not show.
mkdir -p "$work/bin"
cat >"$work/bin/go" <<'EOF2'
#!/usr/bin/env bash
[ "$1" = test ] || exit 2
printf '%s\n' TestAlpha TestBravo TestCharlie_x FuzzDelta ExampleEcho BenchmarkFoxtrot ${GHOST:-} "ok  	example.com/heavy	0.1s"
EOF2
chmod +x "$work/bin/go"
is "the parts hold every test the binary lists" "$(PATH="$work/bin:$PATH" shards verify internal/heavy 2 -race 2>&1)" ""
ghost() { PATH="$work/bin:$PATH" GHOST=TestGenerated shards verify internal/heavy 2 -race; }
refuses "a test the files do not show fails the shard that runs the package" "^TestGenerated\$" ghost

# A test the weights run alone (the walkthrough): its three runs, over the
# split limit, become three pieces of one run each, dealt to three shards;
# a lighter one is one piece of three runs; the package's other tests are
# its parts, run with -run even as one part.
mkdir -p "$tree/internal/walk"
printf 'package walk\n\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\nfunc TestC(t *testing.T) {}\nfunc TestStory(t *testing.T) {}\n' >"$tree/internal/walk/a_test.go"
printf '%s\n' api internal/walk >"$work/walk-packages"
printf '%s\n' "# seconds package [test]" "100 internal/walk" "500 internal/walk TestStory" "50 internal/walk TestA" "300 api" >"$work/walk-weights"
walk() {
  env CI_SHARDS_ONCE="${ONCE-}" CI_SHARDS_ROOT="$tree" CI_SHARDS_PACKAGES="$work/walk-packages" CI_SHARDS_WEIGHTS="$work/walk-weights" CI_SHARDS_SHORT_WEIGHTS="$work/no-short" CI_SHARDS_SPLIT=1200 CI_SHARDS_CAP=900 "$root/scripts/ci-shards.sh" "$@"
}
walkplan="$(walk plan race)"
# TestStory 3 x 500 > 1200: three runs of 750 (half as much again); TestA
# 3 x 50 x 1.5; the other tests at the default 10 s, not less. With api,
# 3420 in all: four shards of 900.
is "a test run alone is planned apart, its three runs split when heavy" "$(awk '$2 == "internal/walk" {print $3 ":" $4}' <<<"$walkplan" | sort | paste -sd' ' -)" \
  "1/1:45 TestA:225 TestStory#1:750 TestStory#2:750 TestStory#3:750"
is "its three runs go to three shards" "$(awk '$3 ~ /^TestStory#/ {print $1}' <<<"$walkplan" | sort -u | wc -l | tr -d ' ')" "3"
is "a part leaves out the tests run alone" "$(walk tests internal/walk 1 1 | paste -sd' ' -)" "TestB TestC"
is "the check passes with tests run alone" "$(walk check)" "ci-shards: 2 packages, each in one race shard of 4 and one coverage shard of 4; 0 in parts in the short job"
is "the coverage plan keeps the package whole" "$(walk plan coverage | awk '$2 == "internal/walk" {print $3}')" "-"
# The stand-in go records each go test it is asked for, and lists the
# package's tests for -list.
mkdir -p "$work/walkbin"
cat >"$work/walkbin/go" <<'EOF2'
#!/usr/bin/env bash
[ "$1" = test ] || exit 2
case " $* " in *" -list "*) printf '%s\n' TestA TestB TestC TestStory ${GHOST:-}; exit 0 ;; esac
echo "$*" >>"$GO_CALLS"
EOF2
chmod +x "$work/walkbin/go"
# runs N prints the go test commands shard N of the walk plan runs.
runs() {
  : >"$work/calls"
  PATH="$work/walkbin:$PATH" GO_CALLS="$work/calls" walk run race "$1" >/dev/null
  cat "$work/calls"
}
shard_of() { awk -v p="$1" '$2 == "internal/walk" && $3 == p {print $1}' <<<"$walkplan"; }
is "a run of the heavy test is one go test of one run" "$(runs "$(shard_of 'TestStory#2')" | grep -F -- '-run ^TestStory$')" \
  "test -race -shuffle=on -count=1 -timeout 45m -run ^TestStory$ ./internal/walk"
is "a lighter test run alone has its three runs together" "$(runs "$(shard_of TestA)" | grep -F -- '-run ^TestA$')" \
  "test -race -shuffle=on -count=3 -timeout 45m -run ^TestA$ ./internal/walk"
is "the other tests run as a part" "$(runs "$(shard_of 1/1)" | grep -F -- '-run ^(TestB|TestC)$')" \
  "test -race -shuffle=on -count=3 -timeout 45m -run ^(TestB|TestC)$ ./internal/walk"
is "the tests run alone count as held" "$(PATH="$work/walkbin:$PATH" walk verify internal/walk 1 -race 2>&1)" ""
# run package: one package's pieces, from every shard, one go test each,
# as the shards run them; a package the plan keeps whole, in one.
pkgruns() {
  : >"$work/calls"
  PATH="$work/walkbin:$PATH" GO_CALLS="$work/calls" walk run package "$1" >/dev/null
  sort "$work/calls" | paste -sd'|' -
}
is "a split package runs every piece of the plan, and only those" "$(pkgruns internal/walk)" \
  "test -race -shuffle=on -count=1 -timeout 45m -run ^TestStory\$ ./internal/walk|test -race -shuffle=on -count=1 -timeout 45m -run ^TestStory\$ ./internal/walk|test -race -shuffle=on -count=1 -timeout 45m -run ^TestStory\$ ./internal/walk|test -race -shuffle=on -count=3 -timeout 45m -run ^(TestB|TestC)\$ ./internal/walk|test -race -shuffle=on -count=3 -timeout 45m -run ^TestA\$ ./internal/walk"
is "a whole package is one go test of three runs" "$(pkgruns api)" "test -race -shuffle=on -count=3 -timeout 45m ./api"
refuses "a package the plan does not hold" "the race plan has no package internal/gone" walk run package internal/gone
pkgghost() { PATH="$work/walkbin:$PATH" GO_CALLS=/dev/null GHOST=TestNew walk run package internal/walk; }
refuses "a test no piece of the package holds fails the run" "^TestNew\$" pkgghost
walkghost() { PATH="$work/walkbin:$PATH" GHOST=TestNew walk verify internal/walk 1 -race; }
refuses "a test no piece holds still fails the shard" "^TestNew\$" walkghost
echo "70 internal/walk TestGone" >>"$work/walk-weights"
refuses "a test run alone that the package does not have fails the check" "internal/walk has no test TestGone, which the weights run alone" walk check
sed -i.bak '/TestGone/d' "$work/walk-weights"

# A test of ONCE (the walkthrough since 2026-11-30): one piece of one run,
# costing one run apart, and every other test still three runs: the go
# tests of every shard together run TestStory once and each other piece
# three times.
export ONCE="internal/walk TestStory"
oncewalk="$(walk plan race)"
is "a test of ONCE is one piece of one run" "$(awk '$2 == "internal/walk" {print $3 ":" $4}' <<<"$oncewalk" | sort | paste -sd' ' -)" \
  "1/1:45 TestA:225 TestStory#once:750"
is "the check passes with a test run once" "$(walk check)" "ci-shards: 2 packages, each in one race shard of 3 and one coverage shard of 4; 0 in parts in the short job"
: >"$work/calls"
for n in $(awk '{print $1}' <<<"$oncewalk" | sort -un); do
  PATH="$work/walkbin:$PATH" GO_CALLS="$work/calls" walk run race "$n" >/dev/null
done
is "every shard's go tests: the test of ONCE once, every other piece three times" "$(sort "$work/calls" | paste -sd'|' -)" \
  "test -race -shuffle=on -count=1 -timeout 45m -run ^TestStory\$ ./internal/walk|test -race -shuffle=on -count=3 -timeout 45m -p 2 ./api|test -race -shuffle=on -count=3 -timeout 45m -run ^(TestB|TestC)\$ ./internal/walk|test -race -shuffle=on -count=3 -timeout 45m -run ^TestA\$ ./internal/walk"
is "a run once is listed as such" "$(PATH="$work/walkbin:$PATH" GO_CALLS=/dev/null walk run race "$(awk '$3 == "TestStory#once" {print $1}' <<<"$oncewalk")" | grep -F TestStory)" \
  "  internal/walk TestStory once (750)"
ONCE="internal/walk TestB"
refuses "a test of ONCE without a weight line of its own fails the check" "of ONCE but not run once .*: internal/walk TestB" walk check
ONCE="internal/walk TestStory,internal/gone TestX"
refuses "a test of ONCE in no package fails the check" "of ONCE but not run once .*: internal/gone TestX" walk check
ONCE="internal/walk TestStory,internal/walk TestA"
is "ONCE takes several tests" "$(walk plan race | awk '$3 ~ /#once$/ {print $3}' | sort | paste -sd' ' -)" "TestA#once TestStory#once"
unset ONCE
# Unset, ONCE is the walkthrough.
mkdir -p "$tree/cmd/erp"
printf 'package main\n\nfunc TestWalkthrough(t *testing.T) {}\nfunc TestOther(t *testing.T) {}\n' >"$tree/cmd/erp/a_test.go"
echo cmd/erp >"$work/erp-packages"
printf '%s\n' "1600 cmd/erp TestWalkthrough" "1980 cmd/erp" >"$work/erp-weights"
is "by default the walkthrough runs once" "$(env -u CI_SHARDS_ONCE CI_SHARDS_SHORT_WEIGHTS="$work/no-short" CI_SHARDS_SPLIT=1200 CI_SHARDS_CAP=2400 CI_SHARDS_ROOT="$tree" CI_SHARDS_PACKAGES="$work/erp-packages" CI_SHARDS_WEIGHTS="$work/erp-weights" "$root/scripts/ci-shards.sh" plan race | awk '{print $3 ":" $4}' | sort | paste -sd' ' -)" \
  "1/1:1710 TestWalkthrough#once:2400"
printf 'package walk\n\nfunc TestA(t *testing.T) {}\nfunc TestStory(t *testing.T) {}\n' >"$tree/internal/walk/a_test.go"
refuses "a package with no test left for its part fails the check" "part 1 of 1 of internal/walk has no test" walk check

# The short plan (ci.yml's short job): one run in short mode without the
# race detector, one shard; a package over SHORT_SPLIT in parts, dealt as
# the race plan deals, a test with a line of its own apart; every piece
# run in a go test of its own beside the whole packages' one go test.
mkdir -p "$tree/internal/sp"
printf 'package sp\n\nfunc TestMain(m *testing.M) {}\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\nfunc TestC(t *testing.T) {}\nfunc TestD(t *testing.T) {}\nfunc TestHeavy(t *testing.T) {}\nfunc ExampleE() {}\nfunc BenchmarkF(b *testing.B) {}\n' >"$tree/internal/sp/a_test.go"
printf '%s\n' api internal/sp >"$work/sp-packages"
printf '%s\n' "# seconds package [test]" "1000 internal/sp" "300 internal/sp TestHeavy" >"$work/sp-short"
sp() {
  env CI_SHARDS_ONCE= CI_SHARDS_SHORT_SPLIT=600 CI_SHARDS_ROOT="$tree" CI_SHARDS_PACKAGES="$work/sp-packages" CI_SHARDS_WEIGHTS="$work/no-short" CI_SHARDS_SHORT_WEIGHTS="${SPW:-$work/sp-short}" "$root/scripts/ci-shards.sh" "$@"
}
# 1000 less TestHeavy's 300 is 700, over 600: two parts of 350.
is "the short plan: a heavy package in parts, its heavy test apart, the rest whole" "$(sp plan short | awk '{print $1 ":" $2 ":" $3 ":" $4}' | paste -sd' ' -)" \
  "1:api:-:10 1:internal/sp:1/2:350 1:internal/sp:2/2:350 1:internal/sp:TestHeavy:300"
is "the parts' tests: Test, Fuzz and Example functions; TestMain and benchmarks left to go test" "$(sp tests internal/sp 1 2 short | paste -sd' ' -)|$(sp tests internal/sp 2 2 short | paste -sd' ' -)" \
  "ExampleE TestB TestD|TestA TestC"
is "without MODE, tests gives the race plan's parts" "$(sp tests internal/sp 2 2 | paste -sd' ' -)" "TestA TestC TestHeavy"
refuses "tests refuses a mode it does not know" "tests DIR PART PARTS \[race\|short\|all\]" sp tests internal/sp 1 2 shrot
# all: every test function dealt, TestHeavy (run alone by the short weights) too
# (screens-race.sh's parts of the browser suite).
is "MODE all deals every test function, none run alone" "$(sp tests internal/sp 1 2 all | paste -sd' ' -)|$(sp tests internal/sp 2 2 all | paste -sd' ' -)" \
  "ExampleE TestB TestD|TestA TestC TestHeavy"
is "and one part of one is every test function" "$(sp tests internal/sp 1 1 all | paste -sd' ' -)" "ExampleE TestA TestB TestC TestD TestHeavy"
is "the check passes with the short plan" "$(sp check)" "ci-shards: 2 packages, each in one race shard of 1 and one coverage shard of 4; 1 in parts in the short job"
printf '%s\n' "1000 internal/sp" "700 internal/sp TestHeavy" >"$work/sp-over"
spover() { SPW="$work/sp-over" sp check; }
refuses "a short piece planned over SHORT_SPLIT fails the check" "^internal/sp TestHeavy 700\$" spover
printf '%s\n' "1000 internal/sp" "300 internal/sp TestGone" >"$work/sp-gone"
spgone() { SPW="$work/sp-gone" sp check; }
refuses "a test the short weights run alone that the package lacks fails the check" "internal/sp has no test TestGone" spgone
mkdir -p "$work/spbin"
cat >"$work/spbin/go" <<'EOF2'
#!/usr/bin/env bash
[ "$1" = test ] || exit 2
case " $* " in *" -list "*) printf '%s\n' TestA TestB TestC TestD TestHeavy ExampleE ${GHOST:-}; exit 0 ;; esac
echo "$*" >>"$GO_CALLS"
prev=""
for a in "$@"; do
  [ "$prev" = -run ] && [ "$a" = "${FAIL_RUN:-}" ] && exit 1
  prev="$a"
done
case " $* " in *" -run "*) echo "ok ${!#}" ;; *) [ -z "${FAIL_WHOLE:-}" ] || exit 1 ;; esac
exit 0
EOF2
chmod +x "$work/spbin/go"
# shortrun runs the short plan with the stand-in go: its exit status, then
# the go tests it ran, sorted (the pieces run beside the whole packages),
# then what it said on stderr about failures; what it said on stdout is
# kept in short-out.
shortrun() {
  local status=0
  : >"$work/calls"
  PATH="$work/spbin:$PATH" GO_CALLS="$work/calls" sp run short >"$work/short-out" 2>"$work/short-err" || status=$?
  echo "status $status"
  sort "$work/calls"
  grep '^ci-shards' "$work/short-err" || true
}
is "the short run: the whole packages in one go test, each piece in its own" "$(shortrun | paste -sd'|' -)" \
  "status 0|test -short -count=1 -timeout 20m -run ^(ExampleE|TestB|TestD)\$ ./internal/sp|test -short -count=1 -timeout 20m -run ^(TestA|TestC)\$ ./internal/sp|test -short -count=1 -timeout 20m -run ^TestHeavy\$ ./internal/sp|test -short -count=1 -timeout 20m ./api"
# The stand-in go says ok for a piece that passes, as go test does with no
# test name: each piece is named before it, so its time can be read.
is "each piece is named before its go test, one after another" "$(shortrun >/dev/null; grep '^ci-shards\|^ok' "$work/short-out" | paste -sd'|' -)" \
  "ci-shards: short: internal/sp 1/2|ok ./internal/sp|ci-shards: short: internal/sp 2/2|ok ./internal/sp|ci-shards: short: internal/sp TestHeavy|ok ./internal/sp"
is "a failed part fails the run, is named, and the later pieces still run" "$(FAIL_RUN='^(ExampleE|TestB|TestD)$' shortrun | grep -vF ./api | paste -sd'|' -)" \
  "status 1|test -short -count=1 -timeout 20m -run ^(ExampleE|TestB|TestD)\$ ./internal/sp|test -short -count=1 -timeout 20m -run ^(TestA|TestC)\$ ./internal/sp|test -short -count=1 -timeout 20m -run ^TestHeavy\$ ./internal/sp|ci-shards: short: internal/sp 1/2 failed"
is "a failed test run apart is named" "$(FAIL_RUN='^TestHeavy$' shortrun | grep '^ci-shards\|^status' | paste -sd'|' -)" \
  "status 1|ci-shards: short: internal/sp TestHeavy failed"
is "a failed whole package fails the run, the pieces still run" "$(FAIL_WHOLE=1 shortrun | grep -c -- '-run \|^status 1$')" 4
is "a test the binary lists and no piece holds fails the run" "$(GHOST=TestNew shortrun | grep '^status\|^TestNew' | paste -sd'|' -)" "status 1"
is "and is named" "$(GHOST=TestNew shortrun >/dev/null; grep -c '^TestNew$' "$work/short-err")" 1
# ci.yml's short job runs the suite by the short plan, with no go test of
# its own.
ci="$root/.github/workflows/ci.yml"
is "ci.yml: the short job runs the short plan" "$(grep -cF -- 'run: ./scripts/ci-shards.sh run short' "$ci")" 1
is "ci.yml: no go test of the short suite of its own" "$(grep -cE -- '^[[:space:]]*(run: )?go test (.* )?-short' "$ci")" 0

# The gate takes the profile of every shard of the plan, named by the plan.
m=github.com/mustie7iy/agentic-erp
mkdir -p "$work/profiles"
for n in 1 2 3 4; do printf '%s\n' "mode: set" "$m/internal/p$n/x.go:1.1,2.2 $n 1" >"$work/profiles/shard-$n.profile"; done
is "the gate counts the profiles of all the plan's shards" "$(COVERAGE_DIR="$work/profiles" shards gate)" "statement coverage: 10 of 10 statements (minimum 100.0%)"
gate() { COVERAGE_DIR="$work/profiles" shards gate; }
gate5() { CI_SHARDS_COVERAGE=5 gate; }
refuses "a plan of more shards than profiles fails the gate" "no profile at $work/profiles/shard-5.profile" gate5
mv "$work/profiles/shard-3.profile" "$work/profiles/kept"
refuses "a shard whose profile is missing fails the gate" "no profile at $work/profiles/shard-3.profile" gate
refuses "the gate needs the profiles' directory" "COVERAGE_DIR" shards gate

# The race run of the whole suite outside the shards, the full form of
# scripts/ci-local.sh, holds the walkthrough as the plan's ONCE does: the
# suite three times without it, then it once; and the browser suite in the
# race plan's parts (run package), not in the suite's one go test.
f=scripts/ci-local.sh
is "$f: one run of three, without the walkthrough, of the packages but the browser suite" \
  "$(grep -F -- '-count=3' "$root/$f" | grep -cF -- "-skip '^TestWalkthrough\$' \$pkgs")" 1
is "$f: the packages are go list's less the browser suite's" "$(grep -cF -- 'pkgs="$(go list ./... | grep -vxF "$browser")"' "$root/$f")" 1
is "$f: no other run of three" "$(grep -cF -- '-count=3' "$root/$f")" 1
is "$f: the walkthrough once" "$(grep -F -- '-race -shuffle=on -count=1' "$root/$f" | grep -cF -- "-run '^TestWalkthrough\$' ./cmd/erp")" 1
# ci-local.sh: the three in the full form's branch, where the race step was.
is "ci-local.sh: the suite, the browser suite in its parts and the walkthrough once in the full form" \
  "$(awk '/^ *if \[ "\$form" = full \]; then$/ { f = 1; next } f && /^ *else$/ { exit }
      f && (/^ *step race race_suite$/ || /^ *step browser \.\/scripts\/ci-shards\.sh run package internal\/web\/e2e$/ || /-race -shuffle=on -count=1 /) { n++ }
      END { print n + 0 }' "$root/scripts/ci-local.sh")" 3
# weekly.yml's shuffle job runs the race plan's shards as ci.yml's race
# jobs do, and so the walkthrough once by ONCE: no go test of its own runs
# the suite in one job (which outgrew its limit, run 46734386661), and its
# matrix is the plan's, checked first.
wf="$root/.github/workflows/weekly.yml"
is "weekly.yml: the shuffle job runs a shard of the race plan" "$(grep -cF -- './scripts/ci-shards.sh run race "$SHARD"' "$wf")" 1
is "weekly.yml: no go test of its own" "$(grep -cE -- '^[[:space:]]*(run: )?go test ' "$wf")" 0
is "weekly.yml: the shards are checked" "$(grep -cF -- './scripts/ci-shards.sh check' "$wf")" 1
is "weekly.yml: the shuffle job's matrix is the race plan" "$(grep -cF -- 'shard: ${{ fromJSON(needs.shuffle-shards.outputs.race) }}' "$wf")" 1

refuses "a mode the plan does not know" "plan race\|coverage" shards plan fast
refuses "no command" "usage: ci-shards.sh" shards
finished
exit "$failed"
