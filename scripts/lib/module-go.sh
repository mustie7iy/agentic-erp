# module_go DIR prints the Go toolchain the module at DIR is built with, as
# GOTOOLCHAIN names it: its go.mod's toolchain line, or else go followed by
# its go directive, which must name a release (1.27.5, not 1.27). Every
# step that enters a module runs its go there with GOTOOLCHAIN set to this
# (review:batch136): temporal/ is on a newer Go than the root (ADR-0035),
# and CI's jobs run under setup-go's GOTOOLCHAIN=local with the root's Go,
# which refuses temporal/'s go.mod. A named toolchain is that exact
# release, fetched as the golang.org/toolchain module and checked against
# the checksum database as every module is, and never switched from: a
# pin, as scripts/ci-tools.sh builds temporal/'s analysers with, and never
# GOTOOLCHAIN=auto, which would take whatever release a go.mod asks for.
#
# shellcheck shell=bash
module_go() {
  local mod="$1/go.mod" name
  [ -f "$mod" ] || {
    echo "module-go: no go.mod in $1" >&2
    return 2
  }
  name="$(sed -n 's/^toolchain //p' "$mod")"
  [ -n "$name" ] || name="go$(sed -n 's/^go //p' "$mod")"
  if ! [[ "$name" =~ ^go[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "module-go: $mod names no Go release to build with (\"$name\"; want a go directive or toolchain line such as go 1.27.5)" >&2
    return 2
  fi
  echo "$name"
}
