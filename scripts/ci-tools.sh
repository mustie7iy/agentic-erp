#!/usr/bin/env bash
# Installs the tools CI's test job runs, at pinned versions, into DIR (default
# $HOME/.cache/ci-tools/bin), building only those not there yet, and prints
# DIR. CI caches DIR by this file's hash and the Go version, so a run builds
# them once per change instead of compiling each with `go run` every time
# (06 §6.5). Pinned rather than @latest so the gate a pull request passes is
# the gate the next one meets; a version change is a reviewed change.
#
# The analysers that load temporal/'s packages (golangci-lint, staticcheck,
# govulncheck, gosec) are built a second time, into DIR/temporal, with that
# module's Go, TEMPORAL_GO: temporal/ is on Go 1.27 (Temporal's server
# v1.33.0 requires it) while the root stays on 1.26, and an analyser built
# with an older Go refuses newer code. scripts/each-module.sh puts
# DIR/temporal first on the path in temporal/ when MODULE_TOOLS names DIR.
# Its lint is a newer release than the root's (v2.5.0 cannot read Go 1.27's
# export data); the other three are the root's versions. TEMPORAL_GO must
# be temporal/go.mod's go directive, so a bump there is a reviewed change
# here too, and so of CI's cache key, this file's hash (ADR-0032 As built).
set -euo pipefail
DIR="${1:-$HOME/.cache/ci-tools/bin}"
TEMPORAL_GO=go1.27.5
mkdir -p "$DIR/temporal"
# shellcheck source=scripts/lib/module-go.sh
. "$(dirname "$0")/lib/module-go.sh"
want="$(module_go "$(dirname "$0")/../temporal")"
if [ "$want" != "$TEMPORAL_GO" ]; then
  echo "ci-tools: temporal/go.mod's Go is $want, TEMPORAL_GO $TEMPORAL_GO: bump them together" >&2
  exit 1
fi

# build_set DIR [TOOLCHAIN]: builds each "name module@version" line of stdin
# into DIR, with the Go toolchain named, or the go on the path.
build_set() {
  local dir="$1" toolchain="${2:-}" name module stamp
  while read -r name module; do
    [ -n "$name" ] || continue
    # A stamp beside each binary names the module and version it was built
    # from (and the toolchain, when one is named), so a version changed here
    # rebuilds it even in a warm directory.
    stamp="$module${toolchain:+ $toolchain}"
    if [ ! -x "$dir/$name" ] || [ "$(cat "$dir/.$name.version" 2>/dev/null || true)" != "$stamp" ]; then
      # Building fetches and verifies hundreds of modules against
      # sum.golang.org, whose HTTP/2 streams GitHub's runners sometimes see
      # reset mid-download (2026-10-20, twice in a row on #41); a retry
      # fetches only what is still missing.
      for attempt in 1 2 3; do
        GOBIN="$dir" GOTOOLCHAIN="${toolchain:-${GOTOOLCHAIN:-auto}}" go install "$module" && break
        [ "$attempt" -lt 3 ] || exit 1
        echo "ci-tools: $name build failed (attempt $attempt); retrying" >&2
        sleep $((attempt * 10))
      done
      echo "$stamp" >"$dir/.$name.version"
    fi
  done
}

build_set "$DIR" <<'EOF'
golangci-lint github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.5.0
staticcheck honnef.co/go/tools/cmd/staticcheck@v0.8.2
govulncheck golang.org/x/vuln/cmd/govulncheck@v1.9.0
gosec github.com/securego/gosec/v2/cmd/gosec@v2.29.0
vacuum github.com/daveshanley/vacuum@v0.32.0
oasdiff github.com/oasdiff/oasdiff@v1.33.0
grype github.com/anchore/grype/cmd/grype@v0.120.1
EOF
build_set "$DIR/temporal" "$TEMPORAL_GO" <<'EOF'
golangci-lint github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
staticcheck honnef.co/go/tools/cmd/staticcheck@v0.8.2
govulncheck golang.org/x/vuln/cmd/govulncheck@v1.9.0
gosec github.com/securego/gosec/v2/cmd/gosec@v2.29.0
EOF
echo "$DIR"
