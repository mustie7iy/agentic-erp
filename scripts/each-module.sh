#!/usr/bin/env bash
# Runs one command in every Go module of the repository: the root's and
# each go.mod git tracks below it (erp-temporal's, temporal/, ADR-0035),
# from that module's directory. `govulncheck ./...` and the other gates
# that load packages stop at a nested go.mod, so run from the root alone
# they never saw temporal/ (06 §6.5, batch 21). The gates whose result can
# change without a change to the code (govulncheck, as advisories and the
# standard library's fixes appear) and the static analysers CI runs on
# the whole tree go through here, in scripts/ci-local.sh, ci.yml and
# weekly.yml alike, so the three cannot drift apart; vet, the lint, the
# tests and coverage of temporal/ are scripts/temporal-checks.sh's.
#
# Every module is checked even after one fails, so one run shows every
# failure; the exit status is the first failure's. A command given as a
# relative path (./scripts/vulncheck.sh, the govulncheck gate) names a file
# from the repository's root and runs as that file in every module.
#
# MODULE_TOOLS, when set, names a directory of tools built per module
# (scripts/ci-tools.sh's): in a module below the root, MODULE_TOOLS/<dir>
# goes first on the path, and a module with no such directory fails rather
# than meet the root's tools. temporal/ is on a newer Go than the root
# (ADR-0035), which analysers built with the root's Go refuse to load.
# A module below the root runs with GOTOOLCHAIN set to its own Go
# (scripts/lib/module-go.sh): the analysers load its packages through the
# go command, which under CI's GOTOOLCHAIN=local would be the root's Go
# and refuse temporal/'s go.mod (main's run 50559378625). The root's
# module runs with the caller's setting, as before.
#
#   scripts/each-module.sh ./scripts/vulncheck.sh govulncheck
#   scripts/each-module.sh staticcheck ./...
#   MODULE_TOOLS="$(scripts/ci-tools.sh)" scripts/each-module.sh staticcheck ./...
set -euo pipefail
[ "$#" -gt 0 ] || {
  echo "usage: each-module.sh COMMAND [ARG...]" >&2
  exit 2
}
# Absolute, from the caller's directory: the path is read in each module.
if [ -n "${MODULE_TOOLS:-}" ]; then
  MODULE_TOOLS="$(cd "$MODULE_TOOLS" && pwd -P)"
fi
cd "$(dirname "$0")/.."
# shellcheck source=scripts/lib/module-go.sh
. scripts/lib/module-go.sh
case "$1" in
/*) ;;
*/*) set -- "$PWD/${1#./}" "${@:2}" ;;
esac
# Go ignores testdata directories, so a go.mod there is a fixture.
# git's own failure (no repository, an ownership refusal) stops the run
# with its message; only an empty result from the filter is let through.
tracked="$(git ls-files -- ':(glob)**/go.mod')"
modules="$(grep -Ev '(^|/)testdata/' <<<"$tracked" | sort)" || true
if ! grep -qx go.mod <<<"$modules"; then
  echo "each-module: git tracks no go.mod at the repository's root" >&2
  exit 2
fi
rc=0
while IFS= read -r mod; do
  dir="$(dirname "$mod")"
  echo "each-module: $dir: $*"
  path="$PATH"
  toolchain=""
  if [ "$dir" != . ]; then
    toolchain="$(module_go "$dir")" || {
      [ "$rc" != 0 ] || rc=2
      continue
    }
  fi
  if [ -n "${MODULE_TOOLS:-}" ] && [ "$dir" != . ]; then
    if [ ! -d "$MODULE_TOOLS/$dir" ]; then
      echo "each-module: $dir: no tools built for it in $MODULE_TOOLS/$dir (scripts/ci-tools.sh)" >&2
      [ "$rc" != 0 ] || rc=2
      continue
    fi
    path="$MODULE_TOOLS/$dir:$PATH"
  fi
  # A module's failure is kept and the next one still checked.
  (
    cd "$dir" || exit 2
    [ -z "$toolchain" ] || export GOTOOLCHAIN="$toolchain"
    PATH="$path" "$@"
  ) || { s=$?; [ "$rc" != 0 ] || rc="$s"; }
done <<<"$modules"
exit "$rc"
