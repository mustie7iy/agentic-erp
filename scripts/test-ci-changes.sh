#!/usr/bin/env bash
# Tests scripts/ci-changes.sh on a throwaway repository: when CI's jobs run
# and when they are skipped. What only GitHub can show (the skipped job
# counting as passed) is left to the first runs there.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
# shellcheck source=scripts/lib/on-exit.sh
. "$root/scripts/lib/on-exit.sh"
on_exit 'rm -rf "$work"'
failed=0

# A stand-in for gh: the last green commit on main is FAKE_GREEN, given
# only to a query for successful pushes to main, so a query that lost one
# of those filters finds nothing and the push runs. The commit of main's
# last green full run is FAKE_MANUAL (a manual run) or FAKE_NIGHTLY (a
# nightly one), each given only to a query for successful runs of that
# event on main.
mkdir -p "$work/bin"
cat >"$work/bin/gh" <<'EOF2'
#!/usr/bin/env bash
[ "$1 $2" = "run list" ] || exit 2
args=" $* "
for want in "--status success" "--branch main" "--workflow ci.yml"; do
  [[ "$args" == *" $want "* ]] || exit 0
done
case "$args" in
*" --event push "*) echo "${FAKE_GREEN:-}" ;;
*" --event workflow_dispatch "*) echo "${FAKE_MANUAL:-}" ;;
*" --event schedule "*) echo "${FAKE_NIGHTLY:-}" ;;
esac
EOF2
chmod +x "$work/bin/gh"

repo="$work/repo"
git init -q -b main "$repo"
git -C "$repo" config user.email test@example.com
git -C "$repo" config user.name test
change() { # change adds a commit touching the files $@ and prints it
  local f
  for f in "$@"; do
    mkdir -p "$(dirname "$repo/$f")"
    echo "$RANDOM" >>"$repo/$f"
    git -C "$repo" add "$f"
  done
  git -C "$repo" commit -q -m "change $*"
  git -C "$repo" rev-parse HEAD
}
base="$(change main.go)"

# expect runs ci-changes.sh with the environment given and checks its run=.
expect() {
  local name="$1" want="$2" got
  shift 2
  got="$(cd "$repo" && env PATH="$work/bin:$PATH" GITHUB_REPOSITORY=o/r "$@" "$root/scripts/ci-changes.sh")"
  if [ "$(sed -n 's/^run=//p' <<<"$got")" != "$want" ]; then
    echo "FAIL $name: got $(tr '\n' ' ' <<<"$got"), want run=$want" >&2
    failed=1
  else
    echo "ok   $name: $(sed -n 's/^reason=//p' <<<"$got")"
  fi
}

docs="$(change docs/design/x.md README.md)"
expect "a pull request changing only documentation" false EVENT=pull_request BASE="$base" HEAD="$docs"
code="$(change internal/x.go)"
expect "a pull request changing code" true EVENT=pull_request BASE="$base" HEAD="$code"
tracker="$(change docs/tracker.json)"
expect "the tracker is documentation" false EVENT=pull_request BASE="$code" HEAD="$tracker"
expect "a push with no green run on main" true EVENT=push HEAD="$code"
expect "a push of documentation since the last green commit" false EVENT=push FAKE_GREEN="$code" HEAD="$tracker"
expect "documentation after code whose run was cancelled" true EVENT=push FAKE_GREEN="$docs" HEAD="$tracker"
expect "a last green commit that is not an ancestor" true EVENT=push FAKE_GREEN=deadbeefdeadbeefdeadbeefdeadbeefdeadbeef HEAD="$tracker"
# A manual run (the full suite on main, PO 2026-10-27) runs everything, even
# when only documentation changed since the base it is given.
expect "a manual run never skips" true EVENT=workflow_dispatch BASE="$code" HEAD="$tracker"
# erp-temporal's module, and the script that runs the static checks in
# every module, run them (scripts/each-module.sh, 06 §6.5).
temporal="$(change temporal/spiffeauth/x.go)"
expect "a pull request changing only erp-temporal's module" true EVENT=pull_request BASE="$tracker" HEAD="$temporal"
modules="$(change scripts/each-module.sh)"
expect "a pull request changing only each-module.sh" true EVENT=pull_request BASE="$temporal" HEAD="$modules"

# expect_out checks one more output line ($3=$4) for the change $2.
expect_out() {
  local name="$1" commit="$2" key="$3" want="$4" got
  got="$(cd "$repo" && env PATH="$work/bin:$PATH" GITHUB_REPOSITORY=o/r EVENT=pull_request BASE="$prev" HEAD="$commit" \
    "$root/scripts/ci-changes.sh" | sed -n "s/^$key=//p")"
  if [ "$got" != "$want" ]; then
    echo "FAIL $name: got $key=$got, want $want" >&2
    failed=1
  else
    echo "ok   $name: $key=$got"
  fi
}
prev="$(git -C "$repo" rev-parse HEAD)"
c="$(change internal/z.go)"
expect_out "Go code alone leaves the image checks out" "$c" images false
expect_out "Go code alone leaves the release scripts out" "$c" release false
prev="$c"
c="$(change .ko.yaml)"
expect_out "the image build's configuration runs the image checks" "$c" images true
prev="$c"
c="$(change scripts/sign-images.sh)"
expect_out "a signing script runs the image checks" "$c" images true
prev="$c"
c="$(change deploy/images/erp-analytics.Dockerfile)"
expect_out "erp-analytics's Dockerfile runs the image checks" "$c" images true
prev="$c"
c="$(change scripts/test-images.sh)"
expect_out "the image scripts' tests run the image checks" "$c" images true
prev="$c"
c="$(change scripts/free-disk.sh)"
expect_out "the runner's disk clean-up runs the image checks" "$c" images true
prev="$c"
c="$(change temporal/cmd/erp-temporal/main.go)"
expect_out "erp-temporal's command runs the image checks" "$c" images true
prev="$c"
c="$(change temporal/go.sum)"
expect_out "erp-temporal's modules run the image checks" "$c" images true
prev="$c"
c="$(change temporal/spiffeauth/x.go)"
expect_out "erp-temporal's packages alone leave the image checks out, as the platform's do" "$c" images false
prev="$c"
c="$(change cliff.toml)"
expect_out "the changelog's configuration runs the release scripts" "$c" release true
prev="$c"
c="$(change docs/x.md)"
expect_out "documentation runs neither" "$c" images false
expect_out "documentation outside deploy/ leaves the deploy checks out" "$c" deploy false
prev="$c"
c="$(change internal/y.go)"
expect_out "Go code alone leaves the deploy checks out" "$c" deploy false
expect_out "Go code alone leaves the promotion self-test out" "$c" promotion false
prev="$c"
c="$(change deploy/helm/erp-cell/values.yaml)"
expect_out "a chart runs the deploy checks" "$c" deploy true
prev="$c"
c="$(change deploy/environments/dev/dev1/release.json)"
expect_out "a promotion is not the deploy workflow's" "$c" deploy false
prev="$c"
c="$(change deploy/terraform/README.md)"
expect_out "documentation in deploy/ runs the deploy checks, as its path filter does" "$c" deploy true
prev="$c"
c="$(change temporal/main.go)"
expect_out "the workflow engine's module runs the deploy checks" "$c" deploy true
prev="$c"
c="$(change scripts/nats-checks.sh)"
expect_out "a deploy check's script runs the deploy checks" "$c" deploy true
prev="$c"
c="$(change scripts/lib/registry.sh)"
expect_out "the checks' shared library runs the deploy checks" "$c" deploy true
prev="$c"
c="$(change scripts/lib/upstream.sh)"
expect_out "the upstream list's reader runs the image checks, whose scan reads it" "$c" images true
expect_out "the upstream list's reader runs the deploy checks, whose mirror reads it" "$c" deploy true
prev="$c"
c="$(change .github/workflows/weekly.yml)"
expect_out "any workflow runs the deploy checks (actionlint)" "$c" deploy true
# The other files the deploy checks read (review:batch21): each starts them.
for input in .golangci.yml go.mod go.sum .ko.yaml release/signing-config.json; do
  prev="$c"
  c="$(change "$input")"
  expect_out "$input, which a deploy check reads, runs the deploy checks" "$c" deploy true
done
prev="$c"
c="$(change internal/x/go.mod release/cosign.pub scripts/ci-tools.sh)"
expect_out "a go.mod outside the root, another release file and the Go tools' pins leave the deploy checks out" "$c" deploy false
prev="$c"
c="$(change scripts/test-rollback-drill.sh)"
expect_out "a promotion check's test runs the promotion self-test" "$c" promotion true
expect_out "a promotion check's test is not the deploy workflow's" "$c" deploy false
prev="$c"
c="$(change .github/approvers)"
expect_out "the approvers run the promotion self-test" "$c" promotion true

# The deploy and promotion classes are deploy.yml's and
# promotion-self-test.yml's path filters: each path a filter lists is in
# the class, and one it excludes is not.
filter() { # filter WORKFLOW CLASS
  local pattern file want
  while read -r pattern; do
    file="${pattern#!}"
    file="${file//\*\*/x/y.tf}"
    want=true
    [ "$pattern" = "${pattern#!}" ] || want=false
    prev="$(git -C "$repo" rev-parse HEAD)"
    c="$(change "$file")"
    expect_out "$1's path $pattern ($file)" "$c" "$2" "$want"
  done < <(sed -n '/^    paths:/,/^[^ ]/s/^      - "\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' "$root/.github/workflows/$1")
}
filter deploy.yml deploy
filter promotion-self-test.yml promotion

# The screens' class (product owner 2026-12-09, ADR-0053 As built): a
# change to the web workspace's screens alone, with or without
# documentation, and nothing else. screens_is NAME WANT FILE... changes the
# files in one commit and checks screens= for it as a pull request.
screens_is() {
  local name="$1" want="$2"
  shift 2
  prev="$(git -C "$repo" rev-parse HEAD)"
  c="$(change "$@")"
  expect_out "$name" "$c" screens "$want"
}
screens_is "a template and its generated code are screens" true internal/web/ui/orders.templ internal/web/ui/orders_templ.go internal/web/ui/orders.go
expect_out "and the jobs still run, the screens' in place of the suite's" "$c" run true
screens_is "the stylesheet is a screen's" true internal/web/static/css/workspace.css
screens_is "the message catalog is a screen's" true internal/web/i18n/locales/en.json internal/web/i18n/keys.go
screens_is "the browser suite is a screen's" true internal/web/e2e/orders_test.go
screens_is "a new screen's handler and its test are screens" true internal/web/orders.go internal/web/orders_test.go internal/web/orders_stub_test.go
screens_is "the screens' routes and their operations' inventory are screens" true internal/web/routes.go internal/web/operations.go
screens_is "screens with documentation and the tracker are screens" true internal/web/orders.go docs/tracker.json docs/design/x.md README.md
screens_is "documentation alone is not the screens' class" false docs/design/x.md
expect_out "but documentation's own: nothing runs" "$c" run false
# The files of internal/web that hold its security and its wiring: each
# takes the full gates, alone and beside a screen, and each is a file the
# package has, so that a renamed one does not leave its guard behind.
for f in server.go signin.go oidc.go csrf.go config.go api.go assets.go home.go me.go refusal.go capture_relay.go approval_draft.go \
  signin_test.go oidc_test.go config_test.go approval_draft_test.go routes_guard_test.go stack_test.go web_test.go forward_test.go \
  inventory_test.go operations_test.go capture_deadline_test.go; do
  screens_is "internal/web/$f is not a screen" false "internal/web/$f"
  screens_is "internal/web/$f beside a screen is not screens-only" false internal/web/orders.go "internal/web/$f"
  if [ -f "$root/internal/web/$f" ]; then
    echo "ok   internal/web/$f is a file of the package"
  else
    echo "FAIL internal/web/$f: the guarded file is not in the package; bring ci-changes.sh's guarded pattern and this list in line" >&2
    failed=1
  fi
done
screens_is "a second file of a guarded kind is guarded by its name's beginning" false internal/web/signin_passkeys.go
screens_is "so is a new one named for sessions, cookies, authorization or security" false internal/web/session_cache.go
screens_is "(cookies)" false internal/web/cookie_consent.go
screens_is "(authorization)" false internal/web/auth.go
screens_is "(security)" false internal/web/security_headers_test.go
screens_is "(a second server file)" false internal/web/server_tls.go
screens_is "the session store is not a screen" false internal/web/session/session.go
screens_is "the pinned script is not a screen" false internal/web/static/vendor/htmx-2.0.11.min.js
screens_is "a static file outside the stylesheets is not a screen" false internal/web/static/x.js
screens_is "another directory of internal/web is not a screen" false internal/web/middleware/x.go
screens_is "a file of internal/web that is not Go is not a screen" false internal/web/Makefile
screens_is "erp-web's command is not a screen" false cmd/erp-web/main.go
for f in go.mod go.sum api/openapi.yaml db/migrations/000999_x.up.sql internal/ledger/x.go internal/webhooks/x.go internal/web.go \
  scripts/ci-changes.sh .github/workflows/ci.yml Makefile .golangci.yml temporal/x.go; do
  screens_is "$f beside a screen is not screens-only" false internal/web/ui/orders.templ "$f"
done
# A file moved into a screen's path, or into documentation, is still seen
# where it left: without --no-renames git names only where it arrived.
mkdir -p "$repo/internal/ledger" "$repo/docs"
seq 1 200 >"$repo/internal/ledger/moved.go"
seq 1 200 >"$repo/internal/ledger/retired.go"
git -C "$repo" add internal/ledger && git -C "$repo" commit -q -m "two files to move"
prev="$(git -C "$repo" rev-parse HEAD)"
git -C "$repo" mv internal/ledger/moved.go internal/web/ui/moved.go && git -C "$repo" commit -q -m "moved into a screen's path"
expect_out "code moved into a screen's path is not screens-only" "$(git -C "$repo" rev-parse HEAD)" screens false
prev="$(git -C "$repo" rev-parse HEAD)"
git -C "$repo" mv internal/ledger/retired.go docs/retired.md && git -C "$repo" commit -q -m "moved into documentation"
expect_out "code moved into documentation is not documentation alone" "$(git -C "$repo" rev-parse HEAD)" run true
expect_out "nor screens-only" "$(git -C "$repo" rev-parse HEAD)" screens false
# A deletion counts as a change of the path deleted.
prev="$(git -C "$repo" rev-parse HEAD)"
git -C "$repo" rm -q internal/web/server.go && git -C "$repo" commit -q -m "a guarded file deleted"
expect_out "a guarded file deleted is not screens-only" "$(git -C "$repo" rev-parse HEAD)" screens false
prev="$(git -C "$repo" rev-parse HEAD)"
git -C "$repo" rm -q internal/web/ui/moved.go && git -C "$repo" commit -q -m "a screen deleted"
expect_out "a screen deleted is screens-only" "$(git -C "$repo" rev-parse HEAD)" screens true
# The other events: a push compares with main's last green push, and the
# full runs, manual and nightly, run everything.
screen1="$(change internal/web/orders.go)"
screen2="$(change internal/web/ui/orders.templ)"
out_of() { (cd "$repo" && env PATH="$work/bin:$PATH" GITHUB_REPOSITORY=o/r "$@" "$root/scripts/ci-changes.sh" | tr '\n' ' '); }
is() {
  if [[ "$2" == *"$3"* ]]; then echo "ok   $1"; else echo "FAIL $1: got $2, want $3" >&2; failed=1; fi
}
is "a push of screens since the last green commit is screens-only" "$(out_of EVENT=push FAKE_GREEN="$screen1" HEAD="$screen2")" "run=true reason=only the web workspace's screens changed screens=true"
is "a push of screens after code whose run was cancelled is not" "$(out_of EVENT=push FAKE_GREEN="$base" HEAD="$screen2")" "screens=false"
is "a manual run is never screens-only" "$(out_of EVENT=workflow_dispatch BASE="$screen1" HEAD="$screen2")" "run=true reason=a manual run runs everything screens=false"
is "the nightly run runs everything" "$(out_of EVENT=schedule HEAD="$screen2")" "run=true reason=the nightly run runs everything screens=false"
is "the nightly run runs when the last green full runs are of earlier commits" "$(out_of EVENT=schedule FAKE_MANUAL="$screen1" FAKE_NIGHTLY="$base" HEAD="$screen2")" "run=true"
is "the nightly run is skipped when a manual full run of main's head is green" "$(out_of EVENT=schedule FAKE_MANUAL="$screen2" HEAD="$screen2")" "run=false reason=main has no commit since its last green full run screens=false"
is "and when a nightly one is" "$(out_of EVENT=schedule FAKE_MANUAL="$screen1" FAKE_NIGHTLY="$screen2" HEAD="$screen2")" "run=false"
is "a green push run of main's head does not skip the nightly run" "$(out_of EVENT=schedule FAKE_GREEN="$screen2" HEAD="$screen2")" "run=true"

# ci.yml's ci-ok, the one required check, on the classes this script
# writes: its step's script, taken from the workflow as it is written, is
# run on the results of a run's jobs. A job is rightly skipped only because
# of run and screens; skipped for any other reason, ci-ok fails.
awk '/^  ci-ok:/ { job = 1 } job && /^        run: \|/ { body = 1; next } body { sub(/^          /, ""); print }' "$root/.github/workflows/ci.yml" >"$work/ci-ok.sh"
ci_ok() { # ci_ok NAME pass|fail EVENT RUN SCREENS JOB=RESULT...
  local name="$1" want="$2" event="$3" run="$4" screens="$5" results="{" j got=fail
  shift 5
  for j in "$@"; do results+="\"${j%%=*}\":{\"result\":\"${j#*=}\"},"; done
  if RESULTS="${results%,}}" EVENT="$event" RUN="$run" SCREENS="$screens" bash -e "$work/ci-ok.sh" >/dev/null 2>&1; then got=pass; fi
  if [ "$got" = "$want" ]; then echo "ok   ci-ok: $name"; else echo "FAIL ci-ok: $name: got $got, want $want" >&2; failed=1; fi
}
[ -s "$work/ci-ok.sh" ] || { echo "FAIL ci-ok's step was not found in ci.yml" >&2; failed=1; }
always=(changes=success tracker=success signing=skipped release-scripts=skipped test=skipped)
none=(short=skipped shards=skipped race=skipped coverage-shard=skipped coverage=skipped fuzz=skipped)
suite=(short=success shards=success race=success coverage-shard=success coverage=success fuzz=success)
night=(changes=success tracker=success signing=success release-scripts=success short=skipped screens=skipped shards=success race=success coverage-shard=success coverage=success fuzz=success)
ci_ok "a screens-only pull request passes on its screens job" pass pull_request true true "${always[@]}" "${none[@]}" screens=success
ci_ok "and fails when that job was skipped" fail pull_request true true "${always[@]}" "${none[@]}" screens=skipped
ci_ok "and when it failed" fail pull_request true true "${always[@]}" "${none[@]}" screens=failure
ci_ok "a pull request of code passes on the suite's jobs" pass pull_request true false "${always[@]}" "${suite[@]}" screens=skipped
ci_ok "and fails with a job skipped though screens is false" fail pull_request true false "${always[@]}" "${suite[@]/race=success/race=skipped}" screens=skipped
ci_ok "the suite's jobs skipped without screens=true fail, a screens job passed or not" fail pull_request true false "${always[@]}" "${none[@]}" screens=success
ci_ok "an unset screens is not screens-only" fail pull_request true "" "${always[@]}" "${none[@]}" screens=success
ci_ok "documentation alone passes on changes and tracker" pass pull_request false false "${always[@]}" "${none[@]}" screens=skipped
ci_ok "a failed changes job fails whatever was skipped" fail pull_request "" "" changes=failure tracker=success "${none[@]}" screens=skipped
ci_ok "a push of screens passes on changes and tracker" pass push true true "${always[@]}" "${none[@]}" screens=skipped
ci_ok "a push of code needs fuzzing" fail push true false "${always[@]}" "${none[@]}" screens=skipped
ci_ok "the nightly run passes on the full run's jobs" pass schedule true false "${night[@]}" test=success
ci_ok "and fails without the test job" fail schedule true false "${night[@]}" test=skipped
ci_ok "the nightly run on a head already green passes on changes and tracker" pass schedule false false "${always[@]}" "${none[@]}" screens=skipped
ci_ok "a nightly run is never screens-only" fail schedule true true "${night[@]}" test=success
ci_ok "nor a manual one" fail workflow_dispatch true true "${night[@]}" test=success
ci_ok "an event ci-ok does not know fails" fail merge_group true false "${always[@]}" "${suite[@]}"

# A comparison git cannot make fails the script, so the step fails and the
# gate (run != 'false') does not skip anything.
if (cd "$repo" && EVENT=pull_request BASE="$base" HEAD=deadbeefdeadbeefdeadbeefdeadbeefdeadbeef "$root/scripts/ci-changes.sh") >/dev/null 2>&1; then
  echo "FAIL a comparison git cannot make: the script succeeded" >&2
  failed=1
else
  echo "ok   a comparison git cannot make fails the script"
fi
finished
exit "$failed"
