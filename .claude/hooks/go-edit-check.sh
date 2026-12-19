#!/usr/bin/env bash
# PostToolUse hook (Edit|Write|MultiEdit): formats an edited Go file and lints its
# package against .golangci.yml, reporting only issues in changed code. Exit 2
# hands the findings back to Claude to fix.
set -uo pipefail
file=$(jq -r '.tool_input.file_path // empty')
case "$file" in
  *.go) ;;
  *) exit 0 ;;
esac
[ -f "$file" ] || exit 0
case "$file" in */api/gen/*) exit 0 ;; esac

gofmt -w "$file"
pkg="$(dirname "$file")"
# Lint from inside the package: lanes edit in their own git worktrees, whose
# module the project directory's is not, and the path an editor passes may
# differ in case from the one git recorded ("outside main module"). The
# module and .golangci.yml are found from the package directory up.
cd "$pkg" || exit 0
# temporal/ is a module of its own on Go 1.27 (ADR-0032), whose packages
# golangci-lint v2.5.0 cannot load: it is linted with the version
# scripts/ci-tools.sh builds for it (keep the two equal). go run builds the
# linter with the module's own Go, as CI does.
lint=v2.5.0
case "$(go env GOMOD 2>/dev/null)" in */temporal/go.mod) lint=v2.16.0 ;; esac
out=$(go run "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$lint" run \
  --new-from-merge-base=main --show-stats=false . 2>&1)
if [ $? -ne 0 ] && [ -n "$out" ]; then
  echo "golangci-lint on $pkg (CLAUDE.md layer 2). Fix the cause; do not add nolint without a reason:" >&2
  echo "$out" | head -60 >&2
  exit 2
fi
exit 0
