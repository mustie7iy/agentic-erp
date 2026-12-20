#!/usr/bin/env bash
# Decides whether CI's jobs beyond the secret scan have to run for this
# event (06 §6.5) and writes run=true|false and reason=... for
# GITHUB_OUTPUT. They are skipped when only documentation changed (docs/,
# Markdown files): no test of the suite reads it; secret scanning, and the
# tracker's own check (docs/tracker_test.go, ci.yml's tracker job), run on
# every event regardless. Anything it cannot establish runs them. When they run,
# it also writes images=true|false and release=true|false: whether the
# image reproducibility gate and the signing round trip, and the release
# scripts' tests, have to run, which they do when their inputs changed
# (the weekly run does them regardless). It always writes deploy=true|false
# and promotion=true|false: whether a change reaches the deploy workflow's
# paths (deploy.yml's on.push.paths, kept equal to the pattern below) or
# the promotion self-test's (promotion-self-test.yml), documentation
# included, as those workflows' path filters count it. scripts/ci-local.sh
# runs those checks on the same classes, before a merge.
#
# It always writes screens=true|false as well (product owner 2026-12-09,
# ADR-0053 As built): true when the jobs run and every changed path is one
# of the web workspace's screens, or documentation beside them. Such a
# change takes the screens' lighter gates (ci.yml's screens and
# screens-race jobs, make ci-local-screens) in place of the suite's; scripts/merge-pr.sh accepts a
# screens report only for a change this script, run there on the same
# commits, calls screens-only. A screen's path is one of
#   internal/web/ui/, internal/web/static/css/, internal/web/i18n/,
#   internal/web/e2e/, or a Go file directly in internal/web
# but not the files of internal/web that hold its security and its wiring,
# which take the full gates like any other code (the guarded pattern
# below): the server and its headers (server), sign-in and its cookies
# (signin, oidc), the CSRF checks (csrf), the configuration (config), the
# API client and the person's token (api), the static files and the pinned
# script (assets), the API's 401 and step-up (home), who the person is and
# what the person may (me; the navigation's rows and their permissions
# are a screen's file, internal/web/ui/nav.go, which operations_test's
# TestNavigationAgainstTheContract holds to the contract), the refusals' common path (refusal), the
# upload relay (capture_relay), the sealed draft cookies (approval_draft),
# their tests, and the tests that hold every screen to the rules: the
# routes' guards (routes_guard_test), the test stack (stack_test), the
# headers and scripts (web_test), the forwarded address (forward_test), the
# operations' inventory against the contract (inventory_test,
# operations_test), the listener's deadlines (capture_deadline_test) and
# the browser suite's harness with its pinned axe-core
# (e2e/e2e_test.go, e2e/testdata/).
# A file whose name begins like the first of those groups (server, signin,
# oidc, csrf, config, session, auth, security, cookie) is guarded too, so
# that a second file of the kind is not a screen by default (a naming
# convention, which the batch's review backs up: a file named otherwise is
# a screen). A go.mod, go.sum or go.work anywhere is not a screen, nor is
# a change that reaches the deploy or promotion classes below. Everything
# else is not a screen: internal/web/session/, internal/web/static/vendor/
# (the pinned htmx), internal/web/static/js/ (the design system's own
# script, ADR-0085: a script the pages run takes the full gates), any
# other directory of internal/web, cmd/erp-web,
# go.mod and go.sum, and every path outside internal/web. The comparison
# lists both names of a renamed file (--no-renames), so code moved into a
# screen's or a documentation path is still seen where it left.
#
# EVENT is pull_request, push, workflow_dispatch (a manual run, which
# runs everything) or schedule (the nightly full run on main, which runs
# everything unless main's newest full run finished green on main's head),
# BASE the commit to compare with
# (the pull request's base), HEAD the commit under test
# (default HEAD). A push to main is compared with the last commit whose
# push run on main passed, not with the commit before it: a newer push
# cancels a running one (ci.yml), so a documentation merge right after a
# code merge would otherwise skip the only push run (fuzzing, signing, the
# release scripts) the code would get; the full suite runs on demand. GH
# (default gh) and GITHUB_REPOSITORY find that run; tests replace GH.
set -euo pipefail
event="${EVENT:?EVENT: pull_request, push, workflow_dispatch or schedule}"
head="${HEAD:-$(git rev-parse HEAD)}"
base="${BASE:-}"
GH="${GH:-gh}"

images=true
release=true
deploy=true
promotion=true
screens=false
decide() {
  echo "run=$1"
  echo "reason=$2"
  if [ "$1" = true ]; then echo "screens=$screens"; else echo "screens=false"; fi
  echo "deploy=$deploy"
  echo "promotion=$promotion"
  if [ "$1" = true ]; then
    echo "images=$images"
    echo "release=$release"
  else
    echo "images=false"
    echo "release=false"
  fi
  exit 0
}

# changed prints true when a changed file (of $2, default all) matches the
# pattern $1.
changed() {
  if grep -Eq "$1" <<<"${2-$files}"; then echo true; else echo false; fi
}

# A manual run, the full suite the coordinator starts on main after each
# batch of merges (PO 2026-10-27), runs everything whatever changed: it is
# the only run of the full suite main gets.
if [ "$event" = workflow_dispatch ]; then
  decide true "a manual run runs everything"
fi
# The nightly run (product owner 2026-12-09) is the full suite too, on
# main's head. It is skipped only when the newest full run on main besides
# this one, manual or nightly, by the runs' ids, finished green on that
# very commit: a night without a merge would test the same tree again. Not
# when some earlier run of the commit was green: a later manual run of it
# that failed, or is still going, is the one scripts/merge-pr.sh's
# red-main rule must go on reading, and a skipped nightly run, green on
# changes and tracker alone, would come to stand before it
# (review:uigate). Runs that cannot be read, or a line that is not a run,
# run everything.
if [ "$event" = schedule ]; then
  fulls=""
  for full in workflow_dispatch schedule; do
    lines="$($GH run list --repo "${GITHUB_REPOSITORY:?}" --workflow ci.yml --branch main --event "$full" --limit 5 \
      --json databaseId,status,conclusion,headSha --jq '.[] | "\(.databaseId) \(.status) \(.conclusion // "" | if . == "" then "none" else . end) \(.headSha)"')" ||
      decide true "the nightly run runs everything (main's full runs could not be read)"
    [ -z "$lines" ] || fulls+="$lines"$'\n'
  done
  fulls="$(sed '/^$/d' <<<"$fulls" | grep -vE "^${GITHUB_RUN_ID:-none} " || true)"
  if [ -n "$fulls" ] && grep -qvE '^[0-9]+ [a-z_]+ [a-z_]+ [0-9a-f]{40}$' <<<"$fulls"; then
    decide true "the nightly run runs everything (main's full runs could not be read)"
  fi
  if [ "$(sort -rn <<<"$fulls" | head -1 | cut -d' ' -f2-)" = "completed success $head" ]; then
    decide false "main has no commit since its last full run, which is green"
  fi
  decide true "the nightly run runs everything"
fi
if [ "$event" = push ]; then
  base="$($GH run list --repo "${GITHUB_REPOSITORY:?}" --workflow ci.yml --branch main --event push \
    --status success --limit 1 --json headSha --jq '.[0].headSha // empty')" || base=""
  if [ -n "$base" ] && ! git merge-base --is-ancestor "$base" "$head" 2>/dev/null; then
    decide true "the last green commit on main is not an ancestor"
  fi
fi
if [ -z "$base" ] || [[ "$base" =~ ^0+$ ]] || ! git cat-file -e "${base}^{commit}" 2>/dev/null; then
  decide true "no base commit to compare with"
fi
if [ "$event" = pull_request ]; then
  files="$(git diff --name-only --no-renames "${base}...${head}")"
else
  files="$(git diff --name-only --no-renames "$base" "$head")"
fi
images="$(changed '^(go\.(mod|sum)|temporal/(go\.(mod|sum)|cmd/)|\.ko\.yaml|\.dockerignore|deploy/images/|Makefile|cmd/|release/|scripts/(image|test-images|lib/sbom-root|lib/upstream|lib/module-go|lib/on-exit|sign|verify-image|provenance|free-disk)|\.github/workflows/(ci|weekly)\.yml)')"
release="$(changed '^(scripts/(next-version|changelog|test-release-scripts)\.sh|cliff\.toml|Makefile|\.github/workflows/(ci|release|weekly)\.yml)')"
# deploy.yml's paths: deploy/ but its environments (promotion.yml's), the
# scripts it runs, temporal/, scripts/lib/ and the workflows it lints; and
# the other files those scripts read: the lint rules temporal-checks.sh
# applies (.golangci.yml), the module whose nats-server nats-checks.sh
# builds (go.mod, go.sum), and the ko configuration provenance.sh and the
# signing configuration sign-images.sh read in test-mirror-images.sh. Not
# scripts/ci-tools.sh: the golangci-lint it builds for ci-local.sh's run of
# temporal-checks.sh (its temporal/ directory's) is held equal to
# deploy.yml's (ci-local-tools.sh), so changing it changes a workflow too.
deploy="$(changed '^(deploy/|temporal/|scripts/lib/|scripts/(deploy-checks|helm-checks|admission-checks|mirror-images|test-mirror-images|sign-images|verify-image|provenance|nats-checks|temporal-checks)\.sh$|\.golangci\.yml$|go\.(mod|sum)$|\.ko\.yaml$|release/signing-config\.json$|\.github/workflows/)' "$(grep -v '^deploy/environments/' <<<"$files" || true)")"
promotion="$(changed '^(scripts/(promotion-checks|test-promotion-checks|promotion-approvals|test-promotion-approvals|verify-image|rollback-drill|test-rollback-drill|restore-drill|test-restore-drill)\.sh|\.github/approvers|\.github/workflows/promotion(-self-test|-review)?\.yml)$')"
code="$(grep -Ev '^docs/|\.md$' <<<"$files" || true)"
if [ -n "$files" ] && [ -z "$code" ]; then
  decide false "only documentation changed"
fi
# The screens' class (the top): every path a screen's or documentation,
# and none of internal/web's guarded files.
# Guarded whatever the letters' case, as a file system that folds case
# would read the name; and a Go module's or workspace's file anywhere, a
# screen's directory included: one in internal/web/e2e would take the
# browser suite out of ./internal/web/... unseen (review:uigate). A change
# that reaches the deploy workflow's or the promotion self-test's paths
# (documentation under deploy/, say) is not screens-only either: the
# screens' gates do not run those checks.
screen='^(docs/|internal/web/(ui|static/css|i18n|e2e)/|internal/web/[^/]+\.go$)|\.md$'
guarded='^internal/web/((server|signin|oidc|csrf|config|session|auth|security|cookie)[^/]*|(api|assets|home|me|refusal|capture_relay|approval_draft)(_test)?|(routes_guard|stack|web|forward|inventory|operations|capture_deadline)_test)\.go$|^internal/web/e2e/(e2e_test\.go$|testdata/)|(^|/)go\.(mod|sum|work(\.sum)?)$'
if [ -n "$files" ] && [ "$deploy" = false ] && [ "$promotion" = false ] &&
  [ -z "$(grep -Ev "$screen" <<<"$files" || true)" ] && [ -z "$(grep -Ei "$guarded" <<<"$files" || true)" ]; then
  screens=true
  decide true "only the web workspace's screens changed"
fi
decide true "code changed"
