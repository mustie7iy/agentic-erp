#!/usr/bin/env bash
# Tests scripts/screens-race.sh on a package list and a workflow made here,
# with a go that answers from them: the parts partition the whole, a new
# package under internal/web lands in rest without being named, and check
# fails when a heavy package is gone, when ci.yml's matrix leaves a part
# out, and when go list fails (06 §6.5). The real tree is checked where Go
# is at hand: in ci.yml's screens-race jobs and in scripts/ci-local.sh.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
# shellcheck source=scripts/lib/on-exit.sh
. "$root/scripts/lib/on-exit.sh"
on_exit 'rm -rf "$work"'
failed=0

tree="$work/tree"
mkdir -p "$tree/.github/workflows" "$work/bin"
m=example.com/erp
# The fake go: `list -m` is the module, `list PATTERNS` the package file
# (or, when there is a file named fail, the file and then an error, as go
# list does for a package it cannot load), `test ARGS` writes its
# arguments.
cat >"$work/bin/go" <<EOF
#!/usr/bin/env bash
set -eu
case "\$1 \${2:-}" in
"list -m") echo $m ;;
"list "*) cat "$work/packages"; [ ! -e "$work/fail" ] || { echo "go list: no such package" >&2; exit 1; } ;;
"test "*) shift; echo "\$*" >"$work/tested" ;;
*) exit 3 ;;
esac
EOF
chmod +x "$work/bin/go"
matrix() { printf '        part: [%s] # screens-race.sh check holds this line to its parts\n' "$1" >"$tree/.github/workflows/ci.yml"; }
matrix "e2e, web, rest"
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

expect "the browser suite is a part alone" 0 "^$m/internal/web/e2e\$" packages e2e
[ "$(sr packages e2e | wc -l | tr -d ' ')" = 1 ] || {
  echo "FAIL the browser suite's part: got $(sr packages e2e | wc -l) packages, want 1" >&2
  failed=1
}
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
expect "run with no part is refused" 2 "usage" run

# A new package under internal/web lands in rest, named nowhere.
echo "$m/internal/web/charts" >>"$work/packages"
expect "a new package lands in rest" 0 "^$m/internal/web/charts\$" packages rest
expect "and the parts still partition the whole" 0 "^\$" check

# run: the step's flags, unchanged, and the part's packages.
expect "run names the part's packages" 0 "part web: $m/internal/web \$" run web
sr run rest >/dev/null
want="-race -shuffle=on -count=1 -timeout 30m $m/cmd/erp-web $m/internal/web/charts $m/internal/web/ui $m/internal/web/ui/ds"
[ "$(cat "$work/tested")" = "$want" ] || {
  echo "FAIL run rest: got go test $(cat "$work/tested"), want go test $want" >&2
  failed=1
}

# A heavy package gone: its part is empty, and check says so.
grep -v '/internal/web/e2e$' "$work/packages" >"$work/p" && mv "$work/p" "$work/packages"
expect "a part without a package fails check" 1 "part e2e has no package" check
expect "and run refuses it" 1 "part e2e has no package" run e2e
echo "$m/internal/web/e2e" >>"$work/packages"

# The workflow's matrix must run every part.
matrix "e2e, web"
expect "a matrix that leaves a part out fails check" 1 "runs the parts \[e2e,web\], not \[e2e,web,rest\]" check
printf 'jobs: {}\n' >"$tree/.github/workflows/ci.yml"
expect "a workflow without the matrix fails check" 1 "none found" check
matrix "e2e, web, rest"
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
