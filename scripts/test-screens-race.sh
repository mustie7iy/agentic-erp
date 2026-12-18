#!/usr/bin/env bash
# Tests scripts/screens-race.sh on a package list, a browser suite's test
# file and a workflow made here, with a go that answers from them: the
# parts partition the whole, a new package under internal/web lands in
# rest and a new browser test in a browser part without being named, and
# check fails when a heavy package is gone, when a browser part has no
# test, when ci.yml's matrix leaves a part out, and when go list fails; a
# browser part's run fails when the compiled suite lists a test no part
# holds (06 §6.5). The real tree is checked where Go is at hand: in
# ci.yml's screens-race jobs and in scripts/ci-local.sh.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
# shellcheck source=scripts/lib/on-exit.sh
. "$root/scripts/lib/on-exit.sh"
on_exit 'rm -rf "$work"'
failed=0

tree="$work/tree"
mkdir -p "$tree/.github/workflows" "$tree/internal/web/e2e" "$work/bin"
m=example.com/erp
# The fake go: `list -m` is the module, `list PATTERNS` the package file
# (or, when there is a file named fail, the file and then an error, as go
# list does for a package it cannot load), `test … -list …` the browser
# suite's tests as its binary lists them (the file listed, then ok), any
# other `test ARGS` writes its arguments (and fails when there is a file
# named testfail).
cat >"$work/bin/go" <<EOF
#!/usr/bin/env bash
set -eu
case "\$1 \${2:-}" in
"list -m") echo $m ;;
"list "*) cat "$work/packages"; [ ! -e "$work/fail" ] || { echo "go list: no such package" >&2; exit 1; } ;;
"test "*)
  shift
  case " \$* " in
  *" -list "*) cat "$work/listed"; echo "ok   $m/internal/web/e2e 0.1s" ;;
  *) echo "\$*" >"$work/tested"; [ ! -e "$work/testfail" ] || exit 1 ;;
  esac ;;
*) exit 3 ;;
esac
EOF
chmod +x "$work/bin/go"
matrix() { printf '        part: [%s] # screens-race.sh check holds this line to its parts\n' "$1" >"$tree/.github/workflows/ci.yml"; }
matrix "e2e-1, e2e-2, e2e-3, e2e-4, e2e-5, web, rest"
# The browser suite: test functions with TestMain, and a benchmark that -run
# leaves to go test; its binary lists the same tests.
browser() { printf 'func %s(t *testing.T) {}\n' "$@" >"$tree/internal/web/e2e/a_test.go"; }
browser TestMain TestA TestB TestC TestD TestE TestF TestG TestH TestI TestJ
printf 'func BenchmarkH(b *testing.B) {}\n' >"$tree/internal/web/e2e/b_test.go"
printf '%s\n' TestA TestB TestC TestD TestE TestF TestG TestH TestI TestJ >"$work/listed"
printf '%s\n' "$m/internal/web" "$m/internal/web/e2e" "$m/internal/web/ui" "$m/internal/web/ui/ds" "$m/cmd/erp-web" >"$work/packages"

sr() { env SCREENS_RACE_GO="$work/bin/go" SCREENS_RACE_ROOT="$tree" "$root/scripts/screens-race.sh" "$@"; }

# expect NAME WANT-STATUS PATTERN ARG... runs screens-race.sh ARG... and
# checks its status and that its output has a line matching PATTERN.
expect() {
  local name="$1" want="$2" pattern="$3" status=0 out
  shift 3
  out="$(sr "$@" 2>&1)" || status=$?
  if [ "$status" != "$want" ]; then
    echo "FAIL $name: got status $status, want $want: $out" >&2
    failed=1
  elif ! grep -Eq -- "$pattern" <<<"$out"; then
    echo "FAIL $name: got $out, want a line matching $pattern" >&2
    failed=1
  else
    echo "ok   $name"
  fi
}

expect "the browser suite is a part alone" 0 "^$m/internal/web/e2e\$" packages e2e-1
[ "$(sr packages e2e-5 | wc -l | tr -d ' ')" = 1 ] || {
  echo "FAIL the browser suite's part: got $(sr packages e2e-5 | wc -l) packages, want 1" >&2
  failed=1
}
# Its tests, sorted and dealt in turn to its five parts.
for want in "e2e-1 TestA TestF" "e2e-2 TestB TestG" "e2e-3 TestC TestH" "e2e-4 TestD TestI" "e2e-5 TestE TestJ"; do
  got="$(sr tests "${want%% *}" | paste -sd' ' -)"
  [ "$got" = "${want#* }" ] || {
    echo "FAIL the tests of ${want%% *}: got $got, want ${want#* }" >&2
    failed=1
  }
done
[ "$(sr packages web)" = "$m/internal/web" ] || {
  echo "FAIL the web part: got $(sr packages web), want $m/internal/web" >&2
  failed=1
}
[ "$(sr packages rest | tr '\n' ' ')" = "$m/cmd/erp-web $m/internal/web/ui $m/internal/web/ui/ds " ] || {
  echo "FAIL the rest: got $(sr packages rest | tr '\n' ' '), want cmd/erp-web, ui and ui/ds" >&2
  failed=1
}
expect "the parts partition the whole" 0 "^\$" check
expect "an unknown part is refused" 2 "usage" packages ui
expect "the browser suite whole is no part" 2 "usage" packages e2e
expect "nor a browser part past the last" 2 "usage" packages e2e-6
expect "nor part 0" 2 "usage" tests e2e-0
expect "tests of a part not of the browser suite are refused" 2 "usage" tests web
expect "run with no part is refused" 2 "usage" run
expect "run of an unknown part is refused" 2 "usage" run e2e

# A new package under internal/web lands in rest, named nowhere.
echo "$m/internal/web/charts" >>"$work/packages"
expect "a new package lands in rest" 0 "^$m/internal/web/charts\$" packages rest
expect "and the parts still partition the whole" 0 "^\$" check

# A new browser test lands in a part, named nowhere.
browser TestMain TestA TestB TestC TestD TestE TestF TestG TestH TestI TestJ TestAa
printf '%s\n' TestAa >>"$work/listed"
expect "a new browser test lands in a part" 0 "^TestAa\$" tests e2e-2
expect "and the parts still hold each browser test once" 0 "^\$" check

# run: the step's flags, unchanged, and the part's packages.
expect "run names the part's packages" 0 "part web: $m/internal/web \$" run web
sr run rest >/dev/null
want="-race -shuffle=on -count=1 -timeout 30m $m/cmd/erp-web $m/internal/web/charts $m/internal/web/ui $m/internal/web/ui/ds"
[ "$(cat "$work/tested")" = "$want" ] || {
  echo "FAIL run rest: got go test $(cat "$work/tested"), want go test $want" >&2
  failed=1
}
# Without the race detector, as ci-local.sh's light form runs the browser
# suite (cisplit3): the same flags but -race.
env SCREENS_RACE_DETECTOR=0 SCREENS_RACE_GO="$work/bin/go" SCREENS_RACE_ROOT="$tree" "$root/scripts/screens-race.sh" run rest >/dev/null
want="-shuffle=on -count=1 -timeout 30m $m/cmd/erp-web $m/internal/web/charts $m/internal/web/ui $m/internal/web/ui/ds"
[ "$(cat "$work/tested")" = "$want" ] || {
  echo "FAIL run rest without the race detector: got go test $(cat "$work/tested"), want go test $want" >&2
  failed=1
}
# parts: every part once, a line each, in the order ci-local.sh runs them.
[ "$(sr parts | tr '\n' ' ')" = "e2e-1 e2e-2 e2e-3 e2e-4 e2e-5 web rest " ] || {
  echo "FAIL parts: got $(sr parts | tr '\n' ' '), want e2e-1 e2e-2 e2e-3 e2e-4 e2e-5 web rest" >&2
  failed=1
}
expect "parts takes no part" 2 "usage" parts web
# A browser part without the race detector, as the light form runs it.
env SCREENS_RACE_DETECTOR=0 SCREENS_RACE_GO="$work/bin/go" SCREENS_RACE_ROOT="$tree" "$root/scripts/screens-race.sh" run e2e-1 >/dev/null
case "$(cat "$work/tested")" in
-race* | *" -race "*) echo "FAIL run e2e-1 without the race detector: got go test $(cat "$work/tested")" >&2; failed=1 ;;
"-shuffle=on -count=1 -timeout 30m -run ^("*")\$ ./internal/web/e2e") echo "ok   a browser part without the race detector" ;;
*) echo "FAIL run e2e-1 without the race detector: got go test $(cat "$work/tested"), want -shuffle=on -count=1 -timeout 30m -run ^(…)\$ ./internal/web/e2e" >&2; failed=1 ;;
esac
# run-all: check, then every part; browser, the browser suite's parts alone.
expect "run-all runs every part" 0 "part rest: " run-all
expect "run-all browser runs the browser parts" 0 "part e2e-5: " run-all browser
out="$(sr run-all browser 2>&1)"
if grep -q "part web" <<<"$out"; then echo "FAIL run-all browser ran the web part: $out" >&2; failed=1; fi
expect "run-all takes browser or nothing" 2 "usage" run-all web
# A failing part fails run-all, and the parts after it still run.
touch "$work/testfail"
expect "a failing part fails run-all, the others run" 1 "part rest: " run-all
rm "$work/testfail"
# A browser part: the binary asked first, then the part's tests alone
# (TestAa now second: TestA TestE TestJ, TestAa TestF, TestB TestG, TestC
# TestH, TestD TestI).
sr run e2e-3 >/dev/null
want="-race -shuffle=on -count=1 -timeout 30m -run ^(TestB|TestG)\$ ./internal/web/e2e"
[ "$(cat "$work/tested")" = "$want" ] || {
  echo "FAIL run e2e-3: got go test $(cat "$work/tested"), want go test $want" >&2
  failed=1
}
expect "run names the browser part's tests" 0 "part e2e-3: $m/internal/web/e2e, 2 of its tests: TestB TestG \$" run e2e-3
# A test the binary lists that the files' reading missed: the run fails
# before it tests anything.
printf '%s\n' TestHidden >>"$work/listed"
rm -f "$work/tested"
expect "a test the binary lists in no part fails the run" 1 "tests of internal/web/e2e that no part runs: TestHidden" run e2e-1
[ ! -e "$work/tested" ] || {
  echo "FAIL a browser part ran with a test in no part: go test $(cat "$work/tested")" >&2
  failed=1
}
grep -vx TestHidden "$work/listed" >"$work/l" && mv "$work/l" "$work/listed"
# Fewer browser tests than parts: check and run name the empty part.
browser TestMain TestA TestB
cp "$work/listed" "$work/listed-all" && printf '%s\n' TestA TestB >"$work/listed"
expect "a browser part without a test fails check" 1 "part e2e-3 has no test" check
expect "and run refuses it" 1 "part e2e-3 has no test" run e2e-3
browser TestMain TestA TestB TestC TestD TestE TestF TestG TestH TestI TestJ TestAa
mv "$work/listed-all" "$work/listed"

# A heavy package gone: its part is empty, and check says so.
grep -v '/internal/web/e2e$' "$work/packages" >"$work/p" && mv "$work/p" "$work/packages"
expect "a part without a package fails check" 1 "part e2e has no package" check
expect "and run refuses it" 1 "part e2e-2 has no package" run e2e-2
echo "$m/internal/web/e2e" >>"$work/packages"

# The workflow's matrix must run every part.
matrix "e2e-1, e2e-2, web, rest"
expect "a matrix that leaves a browser part out fails check" 1 "runs the parts \[e2e-1,e2e-2,web,rest\], not \[e2e-1,e2e-2,e2e-3,e2e-4,e2e-5,web,rest\]" check
matrix "e2e, web, rest"
expect "a matrix running the browser suite whole fails check" 1 "runs the parts \[e2e,web,rest\]" check
printf 'jobs: {}\n' >"$tree/.github/workflows/ci.yml"
expect "a workflow without the matrix fails check" 1 "none found" check
matrix "e2e-1, e2e-2, e2e-3, e2e-4, e2e-5, web, rest"
expect "the matrix restored passes" 0 "^\$" check

# go list failing (the browser suite named but gone from the module, or a
# package it cannot load) fails, though it printed the other packages.
: >"$work/fail"
expect "go list failing fails check" 1 "no such package" check
expect "and run" 1 "no such package" run rest
expect "and packages" 1 "no such package" packages rest
rm "$work/fail"

[ "$failed" = 0 ] || exit 1
echo "screens-race.sh: all cases passed"
finished
