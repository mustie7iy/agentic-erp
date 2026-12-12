#!/usr/bin/env bash
# Merges pull request $1 with a merge commit once both halves of the hybrid
# check passed for its current head (06 §6.5), so no merge depends on
# someone remembering to look:
#   - GitHub's check: ci-ok succeeded on the head commit;
#   - the local gates: scripts/ci-local.sh left a passing report for the
#     head's tree, and the head contains main as it is now, so the merge
#     holds exactly the tree the report tested. The report is posted on
#     the pull request as the record, unless an earlier run of this script
#     posted it already. A light report (make ci-local-light) left the race
#     suite, the coverage gate and fuzzing to GitHub, so it counts only
#     when every ci-ok run of the head was a run of that very commit in
#     which the race shards, the coverage shards, the coverage gate and
#     fuzzing each ran and succeeded (the pull request's run, or a manual
#     run of the branch, which runs them too). The jobs' conclusions are
#     read from the run, not inferred from ci-ok: a skipped job reads as
#     passed to a required check. They may be skipped only for a change
#     scripts/ci-changes.sh, run here on the same commits, calls
#     documentation alone. A screens report (make ci-local-screens,
#     product owner 2026-12-09) ran the screens' gates alone, so it counts
#     only for a change scripts/ci-changes.sh, run here on the same
#     commits, calls screens-only (or documentation alone): for anything
#     else, a backend change above all, it is refused, whatever the report
#     or GitHub's run say. And it counts only when every ci-ok run of the
#     head was a run of that very commit in which the screens job and
#     every part of the screens-race jobs (scripts/screens-race.sh) ran
#     and succeeded; a light report on a screens-only change is held to the
#     same jobs, in place of the race, coverage and fuzz jobs GitHub rightly
#     skipped. The class is this checkout's scripts/ci-changes.sh's, main's,
#     never the pull request's own copy;
#   - main is not red, and its full run is not under way (the red-main rule,
#     06 §6.5): the latest push run on main that finished without being
#     cancelled succeeded, and the latest full run (the manual one the
#     coordinator starts after each batch) finished green. A full run still
#     queued or in progress refuses the merge as a red one does (10-11 Nov
#     2026: a batch merged while the run on the batch before it was still
#     going, and that run then failed). The full runs are the manual ones
#     and, since 2026-12-09, the nightly one (schedule); the latest of
#     either is the one read. While the latest is the nightly run, queued
#     or in progress, a screens-only pull request (by scripts/ci-changes.sh,
#     run here) merges all the same, judged by the full run before it (the screens
#     merge several times a day, and would otherwise stall each night for
#     the run's length); a red run before it still refuses, and so does a
#     manual run under way, for every pull request; an answer about the
#     full runs with a line that is not a run, in a status GitHub has,
#     refuses the merge. A full run counts as green when it
#     succeeded, or when its ci-ok never ran (it is absent or has no
#     conclusion) and the jobs ci-ok requires of a manual run each ran and
#     succeeded (changes, tracker, shards, every race and coverage shard,
#     coverage, fuzz and test) with every other job succeeded or skipped
#     (11 Nov: an outage left ci-ok unqueued and GitHub called the run
#     failed). A job that is missing is not green: the outage that keeps
#     ci-ok from starting can keep another late job from starting. --fix-forward as
#     the second argument merges regardless: the pull request that repairs
#     main is the one thing that merges while main is red;
#   - a pull request changing deploy/environments (or carrying the
#     promotion workflow's jobs): every one of those passed or was skipped
#     on the head (the checks, the production approval, the images), and
#     where an approver must approve, promotion-approvals.sh still finds
#     the approval now, so a later change request or dismissal counts
#     (ADR-0035).
# The merge names the head it checked, so a push in between fails it.
set -euo pipefail
pr="${1:?usage: merge-pr.sh <pull request number> [--fix-forward]}"
fix_forward=false
case "${2:-}" in
"") ;;
--fix-forward) fix_forward=true ;;
*)
  echo "usage: merge-pr.sh <pull request number> [--fix-forward]" >&2
  exit 2
  ;;
esac
GH="${GH:-gh}"
# The workflow whose ci-ok says which jobs a manual run must run; tests
# name another.
CI_WORKFLOW="${CI_WORKFLOW:-$(dirname "$0")/../.github/workflows/ci.yml}"

# One call, so the checks read are the head's. A head can carry several
# ci-ok runs (a re-run, a reopened pull request): every one must pass.
read -r head state promotion < <($GH pr view "$pr" --json headRefOid,statusCheckRollup,files --jq '.headRefOid + " " +
  ([.statusCheckRollup[] | select(.name == "ci-ok") | (.conclusion // "") | if . == "" then "PENDING" else . end]
   | if length == 0 then "MISSING" elif all(. == "SUCCESS") then "SUCCESS" else map(select(. != "SUCCESS"))[0] end) + " " +
  (if any(.files[]; .path | startswith("deploy/environments/")) or any(.statusCheckRollup[]; .workflowName == "promotion") then
    ([.statusCheckRollup[] | select(.workflowName == "promotion") | (.conclusion // "") | if . == "" then "PENDING" else . end]
     | if length == 0 then "MISSING" elif all(. == "SUCCESS" or . == "SKIPPED") then "SUCCESS" else map(select(. != "SUCCESS" and . != "SKIPPED"))[0] end)
   else "NONE" end)')
if [ "$state" != SUCCESS ]; then
  echo "merge-pr: ci-ok on $head is $state, not SUCCESS" >&2
  exit 1
fi
if [ "$promotion" != SUCCESS ] && [ "$promotion" != NONE ]; then
  echo "merge-pr: the promotion workflow on $head is $promotion, not SUCCESS" >&2
  exit 1
fi
repo="$($GH repo view --json nameWithOwner --jq .nameWithOwner)"

# jobs RUN prints "name<TAB>conclusion" for every job of a run's latest
# attempt; a job without a conclusion yet reads as PENDING.
jobs_of() {
  $GH api --paginate "repos/$repo/actions/runs/$1/jobs?per_page=100" --jq '.jobs[] | .name + "\t" + (.conclusion // "PENDING")'
}

# main_is_green fails, saying why, while main is red or its full run is
# still going (see the top). With "screens" as $1, the nightly run under
# way is passed over for the full run before it.
main_is_green() {
  local push full id status conclusion event jobs bad required runs
  push="$($GH run list --repo "$repo" --workflow ci.yml --branch main --event push --limit 20 --json status,conclusion \
    --jq '[.[] | select(.status == "completed" and .conclusion != "cancelled")][0].conclusion // "none"')" || push=unreadable
  if [ "$push" != success ] && [ "$push" != none ]; then
    echo "merge-pr: main is red: its latest finished push run ended $push; only the fix forward merges (--fix-forward)" >&2
    return 1
  fi
  # The full runs of both events, latest first: a run's id grows with
  # its start, so the ids order the manual and the nightly runs together.
  runs=""
  for event in workflow_dispatch schedule; do
    full="$($GH run list --repo "$repo" --workflow ci.yml --branch main --event "$event" --limit 5 \
      --json databaseId,status,conclusion --jq '.[] | "\(.databaseId) \(.status) \(.conclusion // "" | if . == "" then "none" else . end)"')" || {
      echo "merge-pr: main's full runs could not be read" >&2
      return 1
    }
    [ -z "$full" ] || runs+="$(sed "s/\$/ $event/" <<<"$full")"$'\n'
  done
  runs="$(sort -rn <<<"$runs" | sed '/^$/d')"
  # Every line is a run with a status GitHub has, or nothing is trusted: a
  # line that is not one would sort last, or read as a run still going,
  # and be passed over (review:uigate).
  if [ -n "$runs" ] && grep -qvE '^[0-9]+ (completed|queued|in_progress|waiting|requested|pending) [a-z_]+ (workflow_dispatch|schedule)$' <<<"$runs"; then
    echo "merge-pr: main's full runs could not be read" >&2
    return 1
  fi
  if [ "${1:-}" = screens ]; then
    # The nightly run under way does not hold up the screens: the run
    # before it is the one judged.
    while read -r id status conclusion event; do
      [ "$event" = schedule ] && [ "$status" != completed ] || break
      echo "merge-pr: main's nightly full run ($id) is $status; a screens-only pull request merges meanwhile, on the full run before it"
      runs="$(sed 1d <<<"$runs")"
    done <<<"$runs"
  fi
  if [ -z "$runs" ]; then
    return 0
  fi
  read -r id status conclusion event <<<"$(head -1 <<<"$runs")" || true # a line that does not read leaves them empty, refused below
  if ! [[ "$id" =~ ^[0-9]+$ ]] || [ -z "$status" ] || [ -z "$conclusion" ] || [ -z "$event" ]; then
    echo "merge-pr: main's full runs could not be read" >&2
    return 1
  fi
  if [ "$status" = completed ] && [ "$conclusion" = success ]; then
    return 0
  fi
  if [ "$status" != completed ]; then
    echo "merge-pr: main's latest full run ($id) is $status: wait for it, since nothing merges on top of a batch whose full run has not finished; only the fix forward merges (--fix-forward)" >&2
    return 1
  fi
  # Not a success by GitHub's word. It is still green when ci-ok never ran
  # and the run did what ci-ok would have asked of it: each job a manual
  # run must run (ci.yml's ci-ok) is there and succeeded, a matrix's every
  # shard, and any other job succeeded or was skipped. A ci-ok that ran
  # (failed, cancelled, timed out), a required job missing or skipped, or
  # any job failed, cancelled or unfinished, is red.
  # The list is ci-ok's own, read from the workflow rather than copied
  # here, so a job ci-ok comes to require is required here too.
  required="$(sed -n "s/^ *workflow_dispatch:\*) required='\(\[.*\]\)' ;;\$/\1/p" "$CI_WORKFLOW" | jq -r 'join(" ")')" || required=""
  if [ -z "$required" ] || [ "$(wc -l <<<"$required" | tr -d ' ')" != 1 ]; then
    echo "merge-pr: main's latest full run ($id) ended $conclusion, and the jobs ci-ok requires of a manual run could not be read from $CI_WORKFLOW" >&2
    return 1
  fi
  jobs="$(jobs_of "$id")" || jobs=$'unreadable\tunreadable'
  bad="$(awk -F'\t' -v list="$required" '
    BEGIN { n = split(list, required, " ") }
    $1 == "ci-ok" { if ($2 != "PENDING") print $1 ": " $2; next }
    {
      name = $1
      sub(/ [(].*$/, "", name) # a shard, "race (3)", is its matrix job
      must = 0
      for (i = 1; i <= n; i++) if (name == required[i]) { must = 1; seen[name] = 1 }
      if ($2 != "success" && !(!must && $2 == "skipped")) print $1 ": " $2
    }
    END { for (i = 1; i <= n; i++) if (!(required[i] in seen)) print required[i] ": missing" }' <<<"$jobs")"
  if [ -z "$bad" ]; then
    echo "merge-pr: main's latest full run ($id) ended $conclusion without its ci-ok having run; every job it requires ran and is green, so it counts as green"
    return 0
  fi
  echo "merge-pr: main is red: its latest full run ($id) ended $conclusion ($(tr '\n' ' ' <<<"$bad" | sed 's/ $//')); only the fix forward merges (--fix-forward)" >&2
  return 1
}

# github_held_the_gates fails unless every ci-ok run of the head is a run
# of the head commit in which the gates the report leaves to GitHub ran
# and succeeded (or, for documentation alone, were skipped): for a
# screens-only change the screens job and the screens-race matrix's
# parts, for any other the race, coverage
# and fuzz jobs a light report leaves out.
github_held_the_gates() {
  local runs run sha jobs docs=false rc=0 gate gates
  # Every ci-ok must name its run: one that names none is not passed over
  # because another names one.
  runs="$($GH pr view "$pr" --json statusCheckRollup --jq '[.statusCheckRollup[] | select(.name == "ci-ok") | (.detailsUrl // "")
    | (capture("/actions/runs/(?<run>[0-9]+)") // {run: "none"}) | .run] | unique | .[]')" || runs=""
  if [ -z "$runs" ] || grep -qx none <<<"$runs"; then
    echo "merge-pr: no GitHub run found behind ci-ok on $head" >&2
    return 1
  fi
  [ "$kind" != documentation ] || docs=true
  # A matrix's jobs are named "race (3)", and a matrix skipped whole is one
  # job named "race"; the coverage gate is "coverage". These four are the
  # gates the light form leaves out (scripts/ci-local.sh), not ci-ok's list.
  gates=('^race( [(]|$)' '^coverage-shard( [(]|$)' '^coverage$' '^fuzz$')
  [ "$kind" != screens ] || gates=('^screens$' '^screens-race( [(]|$)')
  for run in $runs; do
    sha="$($GH api "repos/$repo/actions/runs/$run" --jq .head_sha)" || sha=unreadable
    if [ "$sha" != "$head" ]; then
      echo "merge-pr: ci-ok's run $run is a run of $sha, not of $head" >&2
      rc=1
      continue
    fi
    jobs="$(jobs_of "$run")" || jobs="" # no job read: every gate missing, refused below
    for gate in "${gates[@]}"; do
      if ! awk -F'\t' -v gate="$gate" -v docs="$docs" '
          $1 ~ gate { n++; if ($2 != "success" && !(docs == "true" && $2 == "skipped")) bad = 1 }
          END { exit !(n > 0 && !bad) }' <<<"$jobs"; then
        echo "merge-pr: run $run did not hold the gate the report leaves to GitHub: jobs matching $gate are $(awk -F'\t' -v gate="$gate" '$1 ~ gate { printf "%s%s: %s", sep, $1, $2; sep = ", " } END { if (!sep) printf "missing" }' <<<"$jobs")" >&2
        rc=1
      fi
    done
  done
  return "$rc"
}

git fetch -q origin "$head" main
# The head must contain main as it is now. The local gates run on the
# head's tree, not on GitHub's merge of the head into main; on a head that
# contains main the merge's tree is the head's, so the report vouches for
# what main will hold, by gates (ci-local.sh, the checks it runs, the tools
# the workflows pin) at main's latest version.
if ! git merge-base --is-ancestor origin/main "$head"; then
  echo "merge-pr: $head does not contain origin/main ($(git rev-parse --short origin/main)): rebase on main and run make ci-local again" >&2
  exit 1
fi
# What the change is, by this checkout's scripts/ci-changes.sh (main's
# copy, as the script is run from an up-to-date main; never the pull
# request's own): documentation alone, the screens alone, or code. A class
# that cannot be established is code.
kind=code
classes="$(EVENT=pull_request BASE="$(git merge-base origin/main "$head")" HEAD="$head" "$(dirname "$0")/ci-changes.sh")" || classes=""
if [ "$(sed -n 's/^run=//p' <<<"$classes")" = false ]; then
  kind=documentation
elif [ "$(sed -n 's/^screens=//p' <<<"$classes")" = true ]; then
  kind=screens
fi
tree="$(git rev-parse "$head^{tree}")"
report="$(CDPATH='' cd "$(git rev-parse --git-common-dir)" && pwd)/ci-local/$tree.md"
form="$(sed -n 2p "$report" 2>/dev/null || true)"
if [ "$fix_forward" = true ]; then
  echo "merge-pr: --fix-forward: merging whatever main's runs say"
elif [ "$kind" = screens ]; then
  main_is_green screens
else
  main_is_green
fi
if [ "$promotion" = SUCCESS ]; then
  approval="$(mktemp)"
  APPROVAL_OUT="$approval" "$(dirname "$0")/promotion-checks.sh" origin/main "$head" >/dev/null
  if grep -q '^production$' "$approval"; then
    GH_TOKEN="$($GH auth token)" "$(dirname "$0")/promotion-approvals.sh" "$repo" "$pr" "$head"
  fi
  rm -f "$approval"
fi
if ! head -1 "$report" 2>/dev/null | grep -qx "ci-local PASS tree $tree"; then
  echo "merge-pr: no passing scripts/ci-local.sh report for tree $tree (head $head)" >&2
  exit 1
fi
# A report without the line is from before the forms: it ran everything.
if grep -q '^Form: screens' <<<"$form"; then
  # The screens' gates vouch for the screens alone: no other change merges
  # on them, whatever GitHub's run says.
  if [ "$kind" = code ]; then
    echo "merge-pr: the report for tree $tree is a screens report, and scripts/ci-changes.sh does not call this change screens-only: run make ci-local or make ci-local-light" >&2
    exit 1
  fi
  if ! github_held_the_gates; then
    echo "merge-pr: the report for tree $tree is a screens report: GitHub's run must have held the screens and screens-race jobs on $head" >&2
    exit 1
  fi
elif grep -q '^Form: light' <<<"$form"; then
  if ! github_held_the_gates; then
    echo "merge-pr: the report for tree $tree is light: run make ci-local (the full form), or let GitHub's run hold the race, coverage and fuzz gates on $head (for a screens-only change, its screens and screens-race jobs)" >&2
    exit 1
  fi
elif ! grep -Eq '^(Form: full)?$' <<<"$form"; then
  echo "merge-pr: the report for tree $tree names a form this script does not know: $form" >&2
  exit 1
fi
comments="$($GH pr view "$pr" --json comments --jq '.comments[].body')"
if ! grep -qx "ci-local PASS tree $tree" <<<"$comments"; then
  $GH pr comment "$pr" --body-file "$report"
fi
$GH pr merge "$pr" --merge --match-head-commit "$head"
