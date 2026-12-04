#!/usr/bin/env bash
# Installs the Temporal CLI, whose development server the workflow tests
# start (ADR-0012), at a pinned version into DIR (default
# $HOME/.temporalio/bin, where the publisher's installer put it), and
# prints DIR. CI's jobs that run the workflow tests call it; a developer
# may too (scripts/ci-local.sh needs the CLI on the path).
#
# It replaces piping https://temporal.download/cli.sh into sh, which ran
# whatever script the network served and installed whatever "latest" was
# that day (PO 2026-12-02). The release archive is fetched from the
# publisher's GitHub release and installed only when its SHA-256 is the one
# recorded below, taken from that release's checksums.txt and from the
# archive itself; any other archive, or a platform with no hash recorded,
# fails rather than installs unchecked. A version bump is a reviewed change
# of the version and every hash together. linux_amd64 is GitHub's runner,
# darwin_arm64 a developer's machine, as scripts/ci-local-tools.sh pins.
set -euo pipefail
DIR="${1:-$HOME/.temporalio/bin}"
VERSION=1.10.1

# platform sha256, from https://github.com/temporalio/cli/releases/download/v1.10.1/checksums.txt
hashes='
linux_amd64 4c1500e2ce2d4de136e5fe8852d9b7f82eb62f19b6b383b3e0c040519a9d20b1
darwin_arm64 94f7f982b26438e8abbde6000ba471b694be6a2413b31f6162f87a9f9c48c738
'

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) os="$(uname -s)" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) arch="$(uname -m)" ;;
esac
platform="${os}_${arch}"
want="$(awk -v p="$platform" '$1 == p {print $2}' <<<"$hashes")"
if [ -z "$want" ]; then
  echo "install-temporal-cli: no hash recorded for $platform; add it from the release's checksums.txt" >&2
  exit 1
fi

# A stamp beside the binary names the version and platform it came from,
# so a warm directory is reused only for the pinned version.
stamp="temporal $VERSION $platform"
if [ -x "$DIR/temporal" ] && [ "$(cat "$DIR/.temporal.version" 2>/dev/null || true)" = "$stamp" ]; then
  echo "$DIR"
  exit 0
fi

work="$(mktemp -d)"
# shellcheck source=scripts/lib/on-exit.sh
. "$(dirname "$0")/lib/on-exit.sh"
on_exit 'rm -rf "$work"'

archive="temporal_cli_${VERSION}_${platform}.tar.gz"
curl -sSfL --retry 3 --retry-all-errors -o "$work/$archive" \
  "https://github.com/temporalio/cli/releases/download/v${VERSION}/${archive}"
if command -v sha256sum >/dev/null; then
  got="$(sha256sum "$work/$archive" | cut -d' ' -f1)"
else
  got="$(shasum -a 256 "$work/$archive" | cut -d' ' -f1)"
fi
if [ "$got" != "$want" ]; then
  echo "install-temporal-cli: $archive has SHA-256 $got, pinned $want" >&2
  exit 1
fi
mkdir -p "$work/x" "$DIR"
tar -xzf "$work/$archive" -C "$work/x" temporal
install -m 0755 "$work/x/temporal" "$DIR/temporal"
echo "$stamp" >"$DIR/.temporal.version"
echo "$DIR"
finished
