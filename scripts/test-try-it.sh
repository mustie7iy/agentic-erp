#!/usr/bin/env bash
# Tests scripts/try-it.sh's refusals, each before it builds, makes, drops or
# starts anything (tryitship review round 1): an environment other than
# development, a database or server the try-out must not take, and a port
# out of range. The commands that only look (stop, status) stay allowed.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
# shellcheck source=scripts/lib/on-exit.sh
. "$root/scripts/lib/on-exit.sh"
on_exit 'rm -rf "$work"'
failed=0

# refused NAME WANT ENV... CMD runs try-it.sh CMD with ENV and checks that
# it exits 1 with WANT in its message, and left the work directory empty.
# DATABASE_URL names port 1 unless the case sets its own: were a refusal
# broken, the script would find no container there and drop nothing.
refused() {
  local name=$1 want=$2 status=0
  shift 2
  env TRY_IT_DIR="$work/dir" DATABASE_URL='postgres://postgres@localhost:1/none' "${@:1:$#-1}" "$root/scripts/try-it.sh" "${!#}" 2>"$work/err" >/dev/null || status=$?
  if [ "$status" != 1 ] || ! grep -q "$want" "$work/err" || [ -e "$work/dir" ]; then
    echo "FAIL $name: got status $status, $(cat "$work/err"), want 1 with \"$want\" and nothing made" >&2
    failed=1
  else
    echo "ok   $name"
  fi
}

for cmd in start reset workspace; do
  refused "ERP_ENV=production refuses $cmd" "ERP_ENV is production" ERP_ENV=production "$cmd"
done
refused "ERP_ENV=staging refuses start" "ERP_ENV is staging" ERP_ENV=staging start
refused "a database of the server's own" "not postgres" ERP_ENV= TRY_IT_DB=postgres start
refused "a template database" "not template1" TRY_IT_DB=template1 reset
refused "a database name that is not plain" "plain lower-case name" "TRY_IT_DB=a;b" start
refused "a server elsewhere" "must name this machine" DATABASE_URL='postgres://u:p@db.example.com:5432/x' start
refused "a URL that is not postgres" "not a postgres:// URL" DATABASE_URL='mysql://localhost/x' start
refused "a port below 1024" "TRY_IT_PORT must be" TRY_IT_PORT=80 start
refused "an unknown command" "usage" ERP_ENV=development bogus

for cmd in stop status; do
  if out=$(env TRY_IT_DIR="$work/dir" DATABASE_URL='postgres://postgres@localhost:1/none' ERP_ENV=production "$root/scripts/try-it.sh" "$cmd" 2>&1) && [ "$out" = "try-it: not running" ]; then
    echo "ok   ERP_ENV=production allows $cmd"
  else
    echo "FAIL ERP_ENV=production allows $cmd: got $out, want try-it: not running" >&2
    failed=1
  fi
done

finished
exit "$failed"
