# The try-out's stand-in runners (docs/try-it.md, ADR-0086 As built:
# the try-out's runners): once the story has ended, scripts/try-it.sh
# workspace puts the canned agent scripts (scripts/try-it/agents) where the
# model stand-in reads them and starts one `erp agent serve` per agent type
# they answer for, each with its agent's own pass from the development
# issuer, the way the story mints the agents' passes. A run a person asks
# for on the ask-an-agent screen is then picked up and ends with the
# script's canned recommendation, never a model's. The other agents get no
# runner: a run of theirs stays waiting for one.
#
# A runner holds the pass it is given and renews none (ADR-0086 As built
# S3 item 6); the development issuer's passes last an hour. So each
# runner's keeper mints a new pass and starts the runner again: before the
# pass ends (TRY_IT_RUNNER_RENEW seconds after the start, 50 minutes by
# default; the runner stops after its run in hand), and after the runner
# stopped by itself (an ended pass's 401; TRY_IT_RUNNER_RETRY seconds
# later, 10 by default). How an operator keeps a long-lived runner's pass
# current in a pilot is still the product owner's question.
#
# In live mode no runner is started unless the person who starts the
# try-out names its agent in TRY_IT_LIVE_RUNNERS (ap-agent, collections-agent
# and count-agent for docs/demo-script.md, Journeys 1, 3 and 5): each run is a real, paid call. The
# model answers it, no canned script. live_runners says how to name one and
# how to start one by hand.
#
# Needs DIR, ROOT, API and ADMIN of scripts/try-it.sh.
#
# shellcheck shell=bash

# The agents the canned scripts answer for, by the subject of the agent
# that runs them: risk (risk), access (access-roles, access-sod and
# access-review, one type), integration (integration-monitor), count
# (count-plan; docs/demo-script.md, Journey 5), the invoice exceptions agent (invoices, on the one held
# invoice a person asks about from its page: docs/demo-script.md, Journey 1)
# and the collections agent (collections; Journey 3 there).
RUNNER_AGENTS='risk-agent access-agent integration-agent count-agent ap-agent collections-agent'
RUNNERS_PID="$DIR/runners.pid"

# live_runners_named refuses a TRY_IT_LIVE_RUNNERS that names an agent
# without a runner in the try-out; start asks it before the story, not half
# an hour later.
live_runners_named() {
  local subject
  [[ "${TRY_IT_LIVE_RUNNERS:-}" =~ ^[a-z\ -]*$ ]] || die "TRY_IT_LIVE_RUNNERS must name agents among: $RUNNER_AGENTS"
  for subject in ${TRY_IT_LIVE_RUNNERS:-}; do
    case " $RUNNER_AGENTS " in
      *" $subject "*) ;;
      *) die "TRY_IT_LIVE_RUNNERS must name agents among: $RUNNER_AGENTS (not $subject)" ;;
    esac
  done
}

# start_runners TENANT installs the agent scripts for the model stand-in
# and starts the runners of the tenant's agents, each kept by its own
# process, whose id, start time and agent go to runners.pid; in live mode
# it installs no script and starts those of TRY_IT_LIVE_RUNNERS alone.
start_runners() {
  local tenant=$1 renew=${TRY_IT_RUNNER_RENEW:-3000} retry=${TRY_IT_RUNNER_RETRY:-10} live=${TRY_IT_LIVE_RUNNERS:-}
  [[ "$renew" =~ ^[0-9]+$ ]] && [ "$renew" -ge 1 ] || die "TRY_IT_RUNNER_RENEW must be a whole number of seconds, not $renew"
  [[ "$retry" =~ ^[0-9]+(\.[0-9]+)?$ ]] || die "TRY_IT_RUNNER_RETRY must be a number of seconds, not $retry"
  live_runners_named
  stop_runners # a workspace stopped outright may have left its own
  if [ -n "${WALKTHROUGH_MODEL_LIVE:-}" ]; then
    keep_runners "$tenant" "$renew" "$retry" "$live"
    live_runners "$tenant" "$live"
    return 0
  fi
  rm -rf "$DIR/work/model-agents.new" "$DIR/work/model-agents"
  cp -R "$ROOT/scripts/try-it/agents" "$DIR/work/model-agents.new"
  mv "$DIR/work/model-agents.new" "$DIR/work/model-agents" # whole, at once: the stand-in reads it at each request
  keep_runners "$tenant" "$renew" "$retry" "$RUNNER_AGENTS"
  cat <<EOF
━━ Agents answer on the stand-in: their runners pick up the runs people ask for (Ask an agent)
   The risk, access (roles, segregation of duties, access review), integration monitoring, count planning and
   supplier invoice exceptions agents answer with the try-out's canned recommendation, not a model's; the others'
   runs wait for a runner (docs/try-it.md). The runners' logs are in $DIR/runners.
   The collections agent answers with the worklist's own figures and canned advice (docs/demo-script.md, Journey 3).

EOF
}

# keep_runners TENANT RENEW RETRY SUBJECTS starts a keeper for each of the
# agents, none for an empty list.
keep_runners() {
  local tenant=$1 renew=$2 retry=$3 subject pid
  [ -n "${4// /}" ] || return 0
  mkdir -p "$DIR/runners"
  : >"$RUNNERS_PID"
  for subject in $4; do
    keep_runner "$tenant" "$subject" "$renew" "$retry" &
    pid=$!
    printf '%s\t%s\t%s\n' "$pid" "$(started "$pid")" "$subject" >>"$RUNNERS_PID"
  done
}

# started PID is the process's start time, which tells it from a later
# process given the same id.
started() { ps -p "$1" -o lstart= 2>/dev/null | tr -s ' ' || true; }

# keep_runner TENANT SUBJECT RENEW RETRY keeps one runner of the agent
# SUBJECT running with a pass of its own, minted anew before it ends and
# after the runner stopped, until it is stopped (TERM), when it stops the
# runner, which settles its run in hand first.
keep_runner() {
  local tenant=$1 subject=$2 renew=$3 retry=$4 log="$DIR/runners/$2.log" pass rpid='' spid=''
  on_exit_none
  trap '[ -z "$spid" ] || kill "$spid" 2>/dev/null; if [ -n "$rpid" ]; then kill -TERM "$rpid" 2>/dev/null; wait "$rpid" 2>/dev/null; fi; exit 0' TERM
  while :; do
    if pass=$(ERP_ADMIN_URL="http://$ADMIN" "$DIR/bin/erp" token -tenant "$tenant" -subject "$subject" 2>>"$log"); then
      echo "try-it: $(date -u +%FT%TZ) a new pass for $subject: the runner starts" >>"$log"
      ERP_API_URL="http://$API" ERP_AGENT_TOKEN="$pass" "$DIR/bin/erp" agent serve >>"$log" 2>&1 &
      rpid=$!
      sleep "$renew" &
      spid=$!
      wait -n "$rpid" "$spid" || true # either ends: which one is asked below
      if kill -0 "$rpid" 2>/dev/null; then
        echo "try-it: $(date -u +%FT%TZ) the pass is renewed before it ends: the runner stops after its run in hand" >>"$log"
        kill -TERM "$rpid" 2>/dev/null || true # it may have stopped meanwhile
      else
        kill "$spid" 2>/dev/null || true # the runner stopped: its timer is no longer needed
      fi
      wait "$rpid" 2>/dev/null || true # its status is in its log
      wait "$spid" 2>/dev/null || true
      rpid='' spid=''
    else
      echo "try-it: $(date -u +%FT%TZ) no pass for $subject from the development issuer" >>"$log"
    fi
    sleep "$retry" &
    spid=$!
    wait "$spid" || true
    spid=''
  done
}

# stop_runners stops the runners' keepers runners.pid names, each only
# while it is the process that was started (its start time), and waits up
# to 30 seconds each for the run in hand to be settled.
stop_runners() {
  local pid start subject i
  [ -s "$RUNNERS_PID" ] || return 0
  while IFS=$'\t' read -r pid start subject; do
    if [[ "$pid" =~ ^[0-9]+$ ]] && [ "$(started "$pid")" = "$start" ]; then
      kill -TERM "$pid" 2>/dev/null || true # it may have stopped meanwhile
      for i in $(seq 1 150); do
        kill -0 "$pid" 2>/dev/null || break
        sleep 0.2
      done
      if kill -0 "$pid" 2>/dev/null; then echo "try-it: the runner of $subject (process $pid) has not stopped after $i checks" >&2; fi
    fi
  done <"$RUNNERS_PID"
  rm -f "$RUNNERS_PID"
}

# runners_status says which runners run.
runners_status() {
  local pid start subject
  [ -s "$RUNNERS_PID" ] || return 0
  while IFS=$'\t' read -r pid start subject; do
    if [ "$(started "$pid")" = "$start" ]; then
      echo "  the runner of $subject runs (process $pid; log $DIR/runners/$subject.log)"
    else
      echo "  the runner of $subject has stopped (see $DIR/runners/$subject.log)"
    fi
  done <"$RUNNERS_PID"
}

# live_runners TENANT SUBJECTS says, in live mode, which runners were
# started and that they cost, or that none was, how to name one, and how an
# operator starts one by hand.
live_runners() {
  if [ -n "${2// /}" ]; then
    cat <<EOF
━━ LIVE agent runners: $2
   Each run a person asks one of them for (Ask an agent) is answered by the real model and spends real model money
   on the key's account, up to the agent's own monthly budget. Their logs are in $DIR/runners.
EOF
  else
    cat <<EOF
━━ No agent runner is started in live mode: each run it picked up would be a real call at the real price.
   A run asked for in the browser (Ask an agent, Ask the agent on a held invoice's page, or Ask the agent what to
   count on Counts due) waits for its agent's runner. To have the try-out start one, name its agent when you start it, for example
   TRY_IT_LIVE_RUNNERS='ap-agent collections-agent count-agent' (docs/demo-script.md, Journeys 1, 3 and 5).
EOF
  fi
  cat <<EOF
   To start another agent's by hand, for example the risk agent's, from $DIR/work:
     ERP_AGENT_TOKEN=\$(ERP_ADMIN_URL=http://$ADMIN ../bin/erp token -tenant $1 -subject risk-agent) \\
       ERP_API_URL=http://$API ../bin/erp agent serve
   Each run it takes spends real model money on the key's account. Stop it with Ctrl-C (after its run in hand).

EOF
}
