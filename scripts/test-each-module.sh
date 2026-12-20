#!/usr/bin/env bash
# Tests scripts/each-module.sh on a throwaway repository, and that the
# gates which must see every Go module (govulncheck, staticcheck, gosec)
# reach them only through it in scripts/ci-local.sh, ci.yml and weekly.yml:
# run as `<tool> ./...` from the root they skip temporal/ (06 §6.5); and
# govulncheck through the exceptions gate, scripts/vulncheck.sh, in all
# three (scripts/test-vulncheck.sh tests the gate itself).
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
# shellcheck source=scripts/lib/on-exit.sh
. "$root/scripts/lib/on-exit.sh"
on_exit 'rm -rf "$work"'
failed=0

check() { # check NAME GOT WANT
  if [ "$2" != "$3" ]; then
    echo "FAIL $1: got $(tr '\n' ' ' <<<"$2"), want $(tr '\n' ' ' <<<"$3")" >&2
    failed=1
  else
    echo "ok   $1"
  fi
}

repo="$work/repo"
mkdir -p "$repo/scripts/lib" "$repo/temporal" "$repo/internal/x/testdata/m" "$repo/untracked"
cp "$root/scripts/each-module.sh" "$repo/scripts/"
cp "$root/scripts/lib/module-go.sh" "$repo/scripts/lib/"
for f in go.mod temporal/go.mod internal/x/testdata/m/go.mod untracked/go.mod; do echo "module m" >"$repo/$f"; done
echo "go 1.27.5" >>"$repo/temporal/go.mod"
git init -q -b main "$repo"
git -C "$repo" add scripts go.mod temporal/go.mod internal/x/testdata/m/go.mod
log="$work/log"
# record notes the directory it ran in, relative to the repository, and
# fails in the module named by FAIL_IN.
cat >"$work/record" <<EOF
#!/usr/bin/env bash
dir="\$(pwd -P)"; dir="\${dir#$(cd "$repo" && pwd -P)}"; dir="\${dir#/}"
echo "\${dir:-.} \$*" >>"$log"
[ "\${dir:-.}" != "\${FAIL_IN:-}" ] || exit 3
EOF
chmod +x "$work/record"

: >"$log"
(cd "$work" && "$repo/scripts/each-module.sh" "$work/record" ./...) >/dev/null
check "runs in the root and every tracked module, from anywhere, testdata and untracked go.mod left out" \
  "$(cat "$log")" "$(printf '. ./...\ntemporal ./...')"

: >"$log"
rc=0
FAIL_IN=. "$repo/scripts/each-module.sh" "$work/record" ./... >/dev/null || rc=$?
check "a failure in the root still checks temporal/" "$(cut -d' ' -f1 "$log" | paste -sd' ' -)" ". temporal"
check "a failure is the run's exit status" "$rc" 3

rc=0
FAIL_IN=temporal "$repo/scripts/each-module.sh" "$work/record" ./... >/dev/null || rc=$?
check "a failure in temporal/ alone fails the run" "$rc" 3

rc=0
"$repo/scripts/each-module.sh" >/dev/null 2>&1 || rc=$?
check "no command is refused" "$rc" 2

cp "$work/record" "$repo/scripts/record"
: >"$log"
(cd "$work" && "$repo/scripts/each-module.sh" ./scripts/record ./...) >/dev/null
check "a command given as a relative path is the repository's file, in every module" \
  "$(cat "$log")" "$(printf '. ./...\ntemporal ./...')"

# MODULE_TOOLS: a module below the root runs with its own build of a tool
# first on the path; the root with the path as it is.
mkdir -p "$work/onpath" "$work/tools/temporal"
for d in onpath tools/temporal; do
  printf '#!/usr/bin/env bash\necho "$(basename "$(pwd -P)") %s" >>"%s"\n' "$d" "$log" >"$work/$d/probe"
  chmod +x "$work/$d/probe"
done
: >"$log"
PATH="$work/onpath:$PATH" MODULE_TOOLS="$work/tools" "$repo/scripts/each-module.sh" probe >/dev/null
check "MODULE_TOOLS puts a module's own tools first in that module alone" \
  "$(cat "$log")" "$(printf 'repo onpath\ntemporal tools/temporal')"
: >"$log"
PATH="$work/onpath:$PATH" "$repo/scripts/each-module.sh" probe >/dev/null
check "without MODULE_TOOLS every module runs the tool on the path" \
  "$(cat "$log")" "$(printf 'repo onpath\ntemporal onpath')"
: >"$log"
rc=0
PATH="$work/onpath:$PATH" MODULE_TOOLS="$work/onpath" "$repo/scripts/each-module.sh" probe >/dev/null 2>&1 || rc=$?
check "a module MODULE_TOOLS builds nothing for fails rather than meet the root's tools" "$rc:$(cat "$log")" "2:repo onpath"

# A module below the root runs with GOTOOLCHAIN naming its own Go (its
# go.mod's toolchain line, else its go directive); the root with the
# caller's (review:batch136: CI's GOTOOLCHAIN=local with the root's Go
# refused temporal/'s go.mod).
printf '#!/usr/bin/env bash\necho "$(basename "$(pwd -P)") ${GOTOOLCHAIN-unset}" >>"%s"\n' "$log" >"$work/onpath/gt"
chmod +x "$work/onpath/gt"
: >"$log"
PATH="$work/onpath:$PATH" GOTOOLCHAIN=local "$repo/scripts/each-module.sh" gt >/dev/null
check "a module below the root runs with its own Go, the root with the caller's" \
  "$(cat "$log")" "$(printf 'repo local\ntemporal go1.27.5')"
printf 'module m\n\ngo 1.27.5\n\ntoolchain go1.27.6\n' >"$repo/temporal/go.mod"
: >"$log"
PATH="$work/onpath:$PATH" GOTOOLCHAIN=local "$repo/scripts/each-module.sh" gt >/dev/null
check "a toolchain line names the module's Go over its go directive" \
  "$(cat "$log")" "$(printf 'repo local\ntemporal go1.27.6')"
printf 'module m\n\ngo 1.27\n' >"$repo/temporal/go.mod"
: >"$log"
rc=0
# The caller's GOTOOLCHAIN is taken out: the local gate sets one (the root's
# release), and this case is about a caller that set none.
PATH="$work/onpath:$PATH" env -u GOTOOLCHAIN "$repo/scripts/each-module.sh" gt >/dev/null 2>&1 || rc=$?
check "a module whose go.mod names no Go release fails, and the root is still checked" "$rc:$(cat "$log")" "2:repo unset"
printf 'module m\n\ngo 1.27.5\n' >"$repo/temporal/go.mod"

# Every other way into temporal/ goes the same way: a script that enters
# it (cd, go -C) takes the module's Go from scripts/lib/module-go.sh, and a
# workflow enters it only through such a script (main's run 50559378625:
# ko's build in images.sh, helm-checks.sh's build). The test scripts are
# left out: they enter fakes.
enters="(^|[^a-z])(cd|pushd)[^;&|]*[/\"' ]temporal([\"'/ );]|\$)|-C[ =]+[\"']?([^ ]*/)?temporal([\"'/ ;]|\$)|working-directory: *\\.?/?temporal"
for f in $(git -C "$root" ls-files -- scripts Makefile .github/workflows); do
  case "$f" in scripts/test-*) continue ;; esac
  grep -qE "$enters" "$root/$f" || continue
  case "$f" in
  .github/*) check "$f enters temporal/ only through a script" "$(grep -nE "$enters" "$root/$f")" "" ;;
  *)
    uses=no
    if grep -qE '^ *\. .*lib/module-go\.sh"?$' "$root/$f" && grep -qE '\$\(module_go ' "$root/$f"; then uses=yes; fi
    check "$f takes temporal/'s Go from scripts/lib/module-go.sh" "$uses" yes
    ;;
  esac
done
# The local gate refuses what CI refuses: its go never switches toolchains.
check "scripts/ci-local.sh runs the gates with the root's own Go, never switching" \
  "$(grep -c '^GOTOOLCHAIN="$(module_go .)"$' "$root/scripts/ci-local.sh" || true)" 1

git -C "$repo" rm -q --cached go.mod
rc=0
"$repo/scripts/each-module.sh" "$work/record" >/dev/null 2>&1 || rc=$?
check "a tree without the root's go.mod is refused rather than half checked" "$rc" 2

# No gate that must see every module runs from the root alone. A line that
# runs one of them, with any arguments, has each-module.sh as its command.
for f in scripts/ci-local.sh .github/workflows/ci.yml .github/workflows/weekly.yml; do
  bare="$(grep -nE '(^|[ /])(govulncheck|staticcheck|gosec)(@[^ ]*)? +[-.]' "$root/$f" |
    grep -vE '^[0-9]+: *(step [a-z-]+ |run: )\./scripts/each-module\.sh ' || true)"
  check "$f runs govulncheck, staticcheck and gosec through each-module.sh" "$bare" ""
done
# Where the gates run prebuilt tools, temporal/'s own builds (Go 1.27):
# MODULE_TOOLS is set to the directory scripts/ci-tools.sh prints. weekly.yml
# builds govulncheck with `go run` in each module, with that module's Go.
check "scripts/ci-local.sh hands each-module.sh the per-module tools" \
  "$(grep -c '^export MODULE_TOOLS="\$tools"$' "$root/scripts/ci-local.sh" || true)" 1
check "ci.yml hands each-module.sh the per-module tools" \
  "$(grep -c 'echo "MODULE_TOOLS=\$tools" >> "\$GITHUB_ENV"' "$root/.github/workflows/ci.yml" || true)" 1
check "weekly.yml builds govulncheck in each module rather than run a prebuilt one" \
  "$(grep -c 'each-module\.sh \./scripts/vulncheck\.sh go run ' "$root/.github/workflows/weekly.yml" || true)" 1
for f in scripts/ci-local.sh .github/workflows/ci.yml .github/workflows/weekly.yml; do
  n="$(grep -c 'each-module\.sh \./scripts/vulncheck\.sh .*govulncheck' "$root/$f" || true)"
  check "$f runs govulncheck in every module through the exceptions gate" "$n" 1
  check "$f gives the gate no other exceptions file" "$(grep -c GOVULNCHECK_EXCEPTIONS "$root/$f" || true)" 0
done
finished
exit "$failed"
