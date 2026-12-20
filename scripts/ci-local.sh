#!/usr/bin/env bash
# The full gates on this machine, before a pull request's light GitHub check
# (06 §6.5): every check GitHub runs on main (on a push and on demand),
# plus the shuffled race runs of 07 §7.7, at the versions CI pins
# (scripts/ci-tools.sh, scripts/ci-local-tools.sh). The path-conditional
# ones (the images, the signing round trip, the release scripts, the
# deploy workflow, the promotion self-test) run on the classes
# scripts/ci-changes.sh gives GitHub, so a change skips here exactly what
# main's push run skips, except the image reproducibility gate: no push run
# holds it (main's manual runs build twice every time, as does the weekly
# images job, on Sundays and on a dispatch of all or images), so here it
# runs on the same classes. A skipped step is listed as skip with its reason.
# Every step runs even after one fails, so one run shows every failure;
# each step's output is kept in its own log.
#
# What only a Linux runner does differently is recorded in 06 §6.5: the
# images are built for linux/amd64 alone, as pull requests always built
# them (the weekly run builds both platforms), and the registry, PostgreSQL
# and Temporal are local rather than service containers.
#
# It writes a report named after the tree it tested to
# $(git rev-parse --git-common-dir)/ci-local/<tree>.md, shared by every
# worktree. scripts/merge-pr.sh merges only a pull request whose head tree
# has a passing report, and posts it there. The tree must be committed and
# should be rebased on the latest main: the report vouches for exactly this
# tree, and the breaking-change check compares with main.
#
# Three forms (PO 2026-11-10 and 2026-12-09; CI_LOCAL_FORM, default full):
#   full   every gate, as above: `make ci-local`.
#   light  every gate but the three GitHub now runs on each pull request as
#          parallel jobs (ci.yml's race, coverage and fuzz jobs): the race
#          suite three times shuffled, the whole-repository coverage gate
#          and fuzzing, 79 of the full form's 133 minutes on this machine
#          (batch 65): `make ci-local-light`. In their place the suite runs
#          once, whole, without the race detector, in short mode as the
#          coverage gate and GitHub's short job run it (the instrumented
#          run takes under ten minutes here), and then the two things short
#          mode skips that the race step used to hold: the walkthrough
#          (cmd/erp's TestWalkthrough, every slice's acceptance evidence)
#          and the browser suite (internal/web/e2e). So this platform, the
#          walkthrough and the browser suite are still held on the author's
#          machine before a merge. The suite is not cut down to the changed
#          packages: the whole of it fits, and a selection would be one
#          more thing to get wrong. It is not run without -short either:
#          that would add internal/nfr's load and soak tests, which time
#          the machine and fail beside the lanes (they run weekly). The
#          static checks, the budgets (never on a pull request's runner:
#          shared runners are too noisy to time), the images and the deploy
#          checks run as in the full form.
#   screens  for a change to the web workspace's screens alone (product
#          owner 2026-12-09, ADR-0053 As built): `make ci-local-screens`.
#          It refuses to run, exit 2, unless scripts/ci-changes.sh calls
#          this tree's change against main screens-only (or documentation
#          alone). Such a change reaches no package but internal/web/...,
#          whose only importer is cmd/erp-web, so its gates are the static
#          checks of the whole tree (format, vet, the whole-tree lint, of
#          which the lint of changed code is a part, staticcheck, gosec,
#          the secret scan, the generated code, templ's included), the
#          tracker's and the layout's tests, the tests of internal/web/...
#          and cmd/erp-web with the race detector, once, shuffled, the
#          browser suite among them (internal/web/e2e, which fails rather
#          than skips without a browser), 100% statement coverage of
#          internal/web/... by its own tests (scripts/coverage.sh of), the
#          budget tests of internal/web (scripts/budgets.sh of: its pages'
#          100 KB and 30 ms, which batches 116 and 117 went over unseen
#          while this form left every budget to the nightly run), the
#          build, and the scripts' own tests. Left to main's nightly full
#          run: the rest of the suite and its three shuffled race runs,
#          the whole-repository coverage gate, fuzzing, govulncheck, the
#          contract checks, the schema tests, the walkthrough, the other
#          packages' budgets and the images.
# The report's second line names the form; scripts/merge-pr.sh merges on a
# light report only when the pull request's own GitHub run held the three
# gates the light form leaves out, and on a screens report only for a
# change scripts/ci-changes.sh, run there, calls screens-only, whose
# GitHub run held the screens and screens-race jobs.
#
# Needs PostgreSQL (make db-up, max_connections 300), the Temporal CLI and,
# for the image steps, Docker with buildx.
set -euo pipefail
cd "$(dirname "$0")/.."
export DATABASE_URL="${DATABASE_URL:-postgres://postgres:dev@localhost:55432/postgres?sslmode=disable}"
# The latency budgets at CI's scale (docs/testing.md): this machine runs
# the lanes' suites beside this one, so it is no quieter than a runner.
# The budgets at scale 1 are checked in a cell-sized environment (06 §6.5).
export ERP_BUDGET_SCALE="${ERP_BUDGET_SCALE:-2}"
# The web workspace's browser suite runs, never skips (internal/web/e2e):
# ERP_E2E_BROWSER names the Chromium when it is not in a usual place.
export ERP_E2E_REQUIRE_BROWSER="${ERP_E2E_REQUIRE_BROWSER:-true}"
# Kept equal to GITLEAKS_VERSION in .github/workflows/ci.yml.
GITLEAKS_MODULE=github.com/zricethezav/gitleaks/v8@v8.30.1
form="${CI_LOCAL_FORM:-full}"
case "$form" in full | light | screens) ;; *)
  echo "ci-local: CI_LOCAL_FORM is $form, not full, light or screens" >&2
  exit 2
  ;;
esac

if [ -n "$(git status --porcelain)" ]; then
  echo "ci-local: commit or stash your changes first; the report vouches for a committed tree" >&2
  exit 2
fi
# The workflow tests start the Temporal CLI's development server: the
# version CI pins, installed and checked by hash as CI's jobs do, first on
# the path, so the local gates and CI run one CLI rather than whatever
# temporal a machine has (PO 2026-12-02). A failed install stops here:
# without the CLI the workflow tests skip.
temporal_dir="$(./scripts/install-temporal-cli.sh)" || {
  echo "ci-local: the pinned Temporal CLI could not be installed (scripts/install-temporal-cli.sh); without it the workflow tests skip" >&2
  exit 2
}
export PATH="$temporal_dir:$PATH"
head="$(git rev-parse HEAD)"
tree="$(git rev-parse "HEAD^{tree}")"
tools="$(./scripts/ci-tools.sh)"
./scripts/ci-local-tools.sh "$tools" >/dev/null
if [ "$(cat "$tools/.gitleaks.version" 2>/dev/null || true)" != "$GITLEAKS_MODULE" ]; then
  GOBIN="$tools" go install "$GITLEAKS_MODULE"
  echo "$GITLEAKS_MODULE" >"$tools/.gitleaks.version"
fi
export PATH="$tools:$PATH"
# temporal/'s analysers, built with its Go 1.27, which each-module.sh runs
# there (scripts/ci-tools.sh, ADR-0035).
export MODULE_TOOLS="$tools"
# The gates run as CI's jobs do: setup-go installs the root's toolchain
# and sets GOTOOLCHAIN=local, so the go command never switches to the
# release a go.mod asks for. Here GOTOOLCHAIN names the root's release
# (scripts/lib/module-go.sh), which likewise never switches: a step that
# reaches temporal/ without its own Go fails here as on GitHub, where
# with the default auto it switched silently and passed (main's run
# 50559378625, review:batch136). Set after the tools are built, which
# keep their own toolchains (scripts/ci-tools.sh).
# shellcheck source=scripts/lib/module-go.sh
. scripts/lib/module-go.sh
GOTOOLCHAIN="$(module_go .)"
export GOTOOLCHAIN
git fetch -q origin main
base="$(git merge-base origin/main HEAD)"
# The classes GitHub's jobs and workflows are skipped by, for this tree as
# a pull request against main.
classes="$(EVENT=pull_request BASE="$base" HEAD="$head" ./scripts/ci-changes.sh)"
class() { sed -n "s/^$1=//p" <<<"$classes"; }
# The screens form is for the screens alone: anything else, a backend
# change above all, takes the full or the light form. Refused before any
# gate runs and before a report is written.
if [ "$form" = screens ] && [ "$(class screens)" != true ] && [ "$(class run)" != false ]; then
  echo "ci-local: the screens form is for a change to the web workspace's screens alone, and scripts/ci-changes.sh does not call this one screens-only ($(class reason); its header lists the screens' paths): run make ci-local or make ci-local-light" >&2
  exit 2
fi

logs="$(CDPATH= cd "$(git rev-parse --git-common-dir)" && pwd)/ci-local/$tree"
rm -rf "$logs" && mkdir -p "$logs"
results=""
failed=0

# step runs one gate, its output in its own log, and records the outcome.
# bash ignores set -e inside an if, so a function it runs must return its
# failures itself rather than rely on stopping at the first.
step() {
  local name="$1" start status
  shift
  start=$(date +%s)
  if "$@" >"$logs/$name.log" 2>&1; then status=ok; else status=FAIL; failed=1; fi
  printf '%-5s %-11s %5ss\n' "$status" "$name" $(($(date +%s) - start)) | tee -a "$logs/summary"
  results+="| $name | $status | $(($(date +%s) - start)) s |"$'\n'
}

# when CLASS NAME CMD... runs step NAME when scripts/ci-changes.sh puts
# this change in CLASS, and lists it as skipped otherwise.
when() {
  local cls="$1" name="$2"
  shift 2
  if [ "$(class "$cls")" = false ]; then
    printf '%-5s %-11s %5s\n' skip "$name" "" | tee -a "$logs/summary"
    results+="| $name | skip | no $cls change |"$'\n'
  else
    step "$name" "$@"
  fi
}

# race_suite runs the suite three times shuffled with the race detector,
# without the walkthrough and the browser suite, which the full form runs
# apart (below). The packages are go list's less the browser suite's, so
# a new package is in it without anyone naming it.
race_suite() {
  local browser pkgs
  browser="$(go list ./internal/web/e2e)" && pkgs="$(go list ./... | grep -vxF "$browser")" || return 1
  # shellcheck disable=SC2086 # go list's packages, one per line: one word each
  go test -race -shuffle=on -count=3 -timeout 60m -skip '^TestWalkthrough$' $pkgs
}

breaking() {
  local spec rc=0
  for spec in openapi control directory; do
    if git cat-file -e "origin/main:api/$spec.yaml" 2>/dev/null; then
      git show "origin/main:api/$spec.yaml" >"$logs/base-$spec.yaml" || return 1
      oasdiff breaking --fail-on ERR --deprecation-days-stable=365 --err-ignore api/breaking-accepted.txt "$logs/base-$spec.yaml" "api/$spec.yaml" || rc=1
    fi
  done
  # Events change only additively within a .vN (ADR-0041).
  if git cat-file -e "origin/main:api/asyncapi.yaml" 2>/dev/null; then
    git show "origin/main:api/asyncapi.yaml" >"$logs/base-asyncapi.yaml" || return 1
    go run ./cmd/eventcompat "$logs/base-asyncapi.yaml" api/asyncapi.yaml || rc=1
  fi
  # No value leaves an open enumeration (x-extensible-enum), which oasdiff
  # does not read (ci:batch65), in any contract compared above.
  for spec in openapi control directory asyncapi; do
    if [ -f "$logs/base-$spec.yaml" ]; then
      go run ./cmd/enumcompat api/breaking-accepted.txt "$logs/base-$spec.yaml" "api/$spec.yaml" || rc=1
    fi
  done
  return "$rc"
}

# builder makes sure of the buildx builder that exports OCI archives
# (erp-analytics), which CI's jobs create as erp-images.
builder() {
  docker buildx inspect erp-images >/dev/null 2>&1 || docker buildx create --name erp-images --driver docker-container >/dev/null
}

# images builds the images twice with private caches and builders when
# their inputs changed (as CI's test job does on every manual run), once
# otherwise.
images() {
  if [ "$(class images)" = false ]; then
    builder && KO_PLATFORMS=linux/amd64 BUILDX_BUILDER=erp-images make images
  else
    KO_PLATFORMS=linux/amd64 make images-reproducible
  fi
}

# signing runs the signing round trip against a registry:2 container, the
# image CI's job runs as a service, on a free port of this machine.
signing() {
  local id port rc=0
  builder || return 1
  id="$(docker run -d --rm -p 127.0.0.1::5000 registry:2.8.3)" || return 1
  port="$(docker port "$id" 5000/tcp | head -1 | sed 's/.*://')"
  for _ in $(seq 1 50); do curl -sf "http://localhost:$port/v2/" >/dev/null && break; sleep 0.2; done
  KO_PLATFORMS=linux/amd64 BUILDX_BUILDER=erp-images COSIGN="$tools/cosign" make signing-roundtrip SIGNING_REGISTRY="localhost:$port/erp" || rc=1
  # A container left behind costs memory, not a wrong result; --rm
  # removes it once stopped.
  docker rm -f "$id" >/dev/null || true
  return "$rc"
}

step format bash -c 'test -z "$(gofmt -l .)" || { gofmt -l .; exit 1; }'
step vet go vet ./...
# Another lint on this machine (an editor hook, another worktree) holds
# golangci-lint's lock: wait for it rather than fail.
step lint-all make lint-all GOLANGCI=golangci-lint LINT_FLAGS=--allow-serial-runners
# These three in every Go module, temporal/ included (scripts/each-module.sh).
step staticcheck ./scripts/each-module.sh staticcheck ./...
if [ "$form" != screens ]; then # the modules a screens-only change cannot change (go.mod, go.sum)
  step govulncheck ./scripts/each-module.sh ./scripts/vulncheck.sh govulncheck
fi
step gosec ./scripts/each-module.sh gosec -quiet -exclude=G104,G115,G304,G107 -exclude-dir=api/gen ./...
step secrets gitleaks git --redact --no-banner --log-opts="--no-merges $base..HEAD" .
step generate bash -c 'make generate && git diff --exit-code -- api/gen internal/web && test -z "$(git status --porcelain -- api/gen internal/web)"'
if [ "$form" = screens ]; then
  # The screens' gates (the top). The tracker's and the layout's tests by
  # name: a screen's change comes with its tracker items, and the import
  # rules hold internal/web to the packages it may use.
  step tracker go test -count=1 ./docs
  step layout go test -count=1 ./internal/layout
  # internal/web/... and its one importer, with the race detector, once,
  # shuffled; not short, so the browser suite runs (ERP_E2E_REQUIRE_BROWSER
  # above: it fails without a browser).
  # In the parts GitHub's screens-race jobs run (scripts/screens-race.sh,
  # cisplit3), one after another, each go test with its own -timeout 30m:
  # one go test of the whole was stopped at 30 minutes in the browser suite
  # (1806 s, batch 122's gate, 13 December). Every part runs; the step
  # fails when one did or none ran. `check` first: the parts partition the
  # whole.
  step web ./scripts/screens-race.sh run-all
  step web-cover ./scripts/coverage.sh of ./internal/web/...
  # The pages' budgets (ADR-0052 §10: 100 KB of HTML, 30 ms besides the
  # API's time), which the race run above skips: a screen's change is what
  # makes a page heavier.
  step web-budgets ./scripts/budgets.sh of internal/web
  step build make build
  step skip-rules bash -c './scripts/test-ci-changes.sh && ./scripts/test-each-module.sh && ./scripts/test-vulncheck.sh && ./scripts/test-on-exit.sh && ./scripts/test-try-it.sh && ./scripts/test-ci-shards.sh && ./scripts/test-coverage-gate.sh && ./scripts/test-budget-times.sh && ./scripts/test-merge-pr.sh && ./scripts/test-screens-race.sh && ./scripts/ci-shards.sh check && ./scripts/screens-race.sh check'
else
  step contract vacuum lint -r api/vacuum-ruleset.yaml -b -q -d api/openapi.yaml api/control.yaml api/directory.yaml api/model.yaml
  step breaking breaking
  step schema go test -count=1 ./db
  # Every tracker item names its source (07 §7.5): a documentation-only change
  # skips GitHub's suite, so the check runs here by name as well.
  step tracker go test -count=1 ./docs
  # Three shuffled runs with the race detector: CI's single race run and the
  # order dependence 07 §7.7 asks for, in one pass. Three runs of a package
  # take three times go test's default limit of 10 minutes: the schema
  # tests, which migrate up and down again and again, took longer than
  # that on a busy machine without hanging. By batch 6 (2026-10-22) the
  # ledger and payments packages took over 30 minutes for their three runs on
  # a loaded machine, so the limit, which only guards against a hang, is 60.
  # The walkthrough (cmd/erp's TestWalkthrough) runs once, apart, as in
  # GitHub's race jobs (scripts/ci-shards.sh's ONCE, product owner
  # 2026-11-30): it builds erp and erp-server without the race detector, so
  # its three runs were three identical runs of the same binaries.
  # The browser suite (internal/web/e2e) runs apart as well, in the race
  # plan's parts, one go test each, as GitHub's race jobs run it
  # (scripts/ci-shards.sh run package): one run of it without the race
  # detector took 1783 to 1910 s in the light form's last three reports
  # (19-20 December), so its three race runs in one go test were far past
  # the 60 minutes, where each part's are planned to fit go test's 45.
  # The parts run one after another, after the suite: some 3 to 4.5 hours
  # of the full form here (one run 30 minutes, three with the race
  # detector at 2 to 3 times that), as the step's time in the report shows.
  if [ "$form" = full ]; then
    step race race_suite
    step browser ./scripts/ci-shards.sh run package internal/web/e2e
    step walkthrough go test -race -shuffle=on -count=1 -timeout 60m -run '^TestWalkthrough$' ./cmd/erp
  else
    # The light form's one run of the suite (see the top): GitHub's race jobs
    # hold the race detector and the order, so these hold this platform, the
    # walkthrough and the browser suite. The walkthrough has the full form's
    # 60 minutes: its story of 170 steps took 25 to 37 minutes on a busy
    # machine by 2026-12-06, when batch 112 S's gate stopped at 30 without a
    # hang; the limit only names a hung run.
    step suite go test -short -count=1 -timeout 60m ./...
    step walkthrough go test -count=1 -timeout 60m -run '^TestWalkthrough' ./cmd/erp
    # The browser suite in its parts (scripts/screens-race.sh, cisplit3),
    # without the race detector as before, now shuffled as the parts run:
    # one go test of it was stopped at 30 minutes (1830 s, cisplit2's own
    # gate on 13 December).
    step browser env SCREENS_RACE_DETECTOR=0 ./scripts/screens-race.sh run-all browser
  fi
  step budgets ./scripts/budgets.sh
  if [ "$form" = full ]; then
    step coverage ./scripts/coverage.sh
    step fuzz make fuzz FUZZTIME=30s
  fi
  step build make build
  step skip-rules bash -c './scripts/test-ci-changes.sh && ./scripts/test-each-module.sh && ./scripts/test-vulncheck.sh && ./scripts/test-on-exit.sh && ./scripts/test-try-it.sh && ./scripts/test-ci-shards.sh && ./scripts/test-coverage-gate.sh && ./scripts/test-budget-times.sh && ./scripts/test-merge-pr.sh && ./scripts/test-screens-race.sh && ./scripts/ci-shards.sh check && ./scripts/screens-race.sh check'
  # The images (ADR-0032): built twice and compared when their inputs
  # changed, otherwise once, then scanned; linux/amd64, as pull requests
  # built them on GitHub.
  when run image-tools ./scripts/test-images.sh
  when run images images
  when run image-scan make image-scan
  when images signing signing
  when release releases env GIT_CLIFF="$tools/git-cliff" ./scripts/test-release-scripts.sh
  # The deploy workflow's jobs (deploy.yml), with its pinned tools.
  when deploy infra ./scripts/deploy-checks.sh
  when deploy helm ./scripts/helm-checks.sh
  when deploy mirror ./scripts/test-mirror-images.sh
  when deploy nats ./scripts/nats-checks.sh
  when deploy temporal env GOLANGCI="$tools/temporal/golangci-lint" ./scripts/temporal-checks.sh
  when promotion promotion bash -c './scripts/test-promotion-checks.sh && ./scripts/test-promotion-approvals.sh && ./scripts/test-rollback-drill.sh && ./scripts/test-restore-drill.sh'
fi

# A commit, checkout or edit during the run would leave gates having tested
# something else than the tree the report names.
if [ -n "$(git status --porcelain)" ] || [ "$(git rev-parse "HEAD^{tree}")" != "$tree" ]; then
  echo "FAIL  the worktree changed during the run" | tee -a "$logs/summary"
  results+="| unchanged tree | FAIL | |"$'\n'
  failed=1
fi
verdict=PASS
[ "$failed" = 0 ] || verdict=FAIL
report="$logs.md"
{
  echo "ci-local $verdict tree $tree"
  # Read by scripts/merge-pr.sh: a light report needs GitHub's race,
  # coverage and fuzz jobs on the pull request's head.
  if [ "$form" = light ]; then
    echo "Form: light (without the race suite three times shuffled, the coverage gate and fuzzing, which GitHub runs on the pull request)"
  elif [ "$form" = screens ]; then
    echo "Form: screens (the web workspace's screens alone: the static checks, internal/web's tests with the race detector and its coverage; the rest of the suite runs nightly on main)"
  else
    echo "Form: full"
  fi
  echo
  echo "Commit $head on $(go env GOOS)/$(go env GOARCH), $(go env GOVERSION), compared with main at $(git rev-parse --short origin/main), budgets at scale $ERP_BUDGET_SCALE; path classes (scripts/ci-changes.sh): $(grep -E '^(run|screens|images|release|deploy|promotion)=' <<<"$classes" | tr '\n' ' ' | sed 's/ $//')."
  echo
  echo "| Gate | Result | Time |"
  echo "|---|---|---|"
  printf '%s' "$results"
} >"$report"
echo "ci-local $verdict tree $tree ($form form, report $report, logs $logs)"
exit "$failed"
