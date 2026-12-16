# shellcheck shell=bash
# The try-out's switch to the real model provider (scripts/try-it.sh's live
# mode, product owner 2026-12-16; ADR-0036 As built), sourced by
# scripts/walkthrough.sh once its story has ended, and by
# scripts/test-try-it.sh. The story itself runs on the model stand-in, so
# loading the demo data costs nothing and is told the same way every time;
# afterwards model_live records the model's real price, stops erp-server
# and the stand-in, and starts erp-server again on the same database and
# with the same settings but the provider's endpoint and its key.
#
# The key goes to erp-server as a file: reference alone (ERP_MODEL_API_KEY,
# a secret reference, ADR-0036): nothing here reads the file, so the key is
# in no variable, argument, environment, log or output of the try-out;
# erp-server reads it at start and sends it to the endpoint alone.
#
#   WALKTHROUGH_MODEL_LIVE          the provider's endpoint (https://api.anthropic.com)
#   WALKTHROUGH_MODEL_LIVE_KEY      the key's reference: file: and an absolute path, never the key
#   WALKTHROUGH_MODEL_LIVE_PRICES   the prices to record (erp-server prices load's fields; others
#                                   are left out), each from the switch's day in UTC, the day by
#                                   which the gateway picks the price in force (ADR-0036)
#
# Uses the walkthrough's BIN, WORK, ADMIN_ADDR, TENANT, SERVER_PID and
# MODEL_PID, and its fail.

# model_live switches the running try-out to the provider (see above). The
# calls of the story keep the cost they were recorded at, nothing: the
# gateway prices a call when it makes it, and the real price is in force
# from the switch's day alone.
model_live() {
  local endpoint=${WALKTHROUGH_MODEL_LIVE:-} ref=${WALKTHROUGH_MODEL_LIVE_KEY:-} prices=${WALKTHROUGH_MODEL_LIVE_PRICES:-} day i
  [[ "$endpoint" =~ ^https?://[^[:space:]]+$ ]] || fail "WALKTHROUGH_MODEL_LIVE must be the provider's http(s) URL, not ${endpoint:-nothing}"
  # A reference, never a value: a key in the environment is readable by
  # anyone who may list this user's processes' environments.
  [[ "$ref" =~ ^file:/[^[:space:]]+$ ]] || fail "WALKTHROUGH_MODEL_LIVE_KEY must be a file: reference to an absolute path"
  [ -s "$prices" ] || fail "WALKTHROUGH_MODEL_LIVE_PRICES names no file of prices (${prices:-nothing})"
  day=$(date -u +%F)
  jq --arg day "$day" '[.[] | {model, effective_from: $day, currency, input, output, cache_write, cache_read}]' "$prices" >"$WORK/live-prices.json" 2>"$WORK/live-prices.out" ||
    fail "$prices is not a JSON list of prices ($(cat "$WORK/live-prices.out"))"
  "$BIN/erp-server" prices load -file "$WORK/live-prices.json" -by try-it >"$WORK/live-prices.out" 2>&1 ||
    fail "the model's price from $day was not recorded ($(cat "$WORK/live-prices.out"))"
  model_live_stop SERVER_PID
  model_live_stop MODEL_PID
  export ERP_MODEL_ENDPOINT="$endpoint" ERP_MODEL_API_KEY="$ref"
  "$BIN/erp-server" >>"$WORK/server.log" 2>&1 &
  SERVER_PID=$!
  for i in $(seq 1 240); do
    if curl -sf "http://$ADMIN_ADDR/readyz" >/dev/null; then break; fi
    kill -0 "$SERVER_PID" 2>/dev/null || fail "erp-server exited when it was started again on $endpoint"
    sleep 0.25
  done
  curl -sf "http://$ADMIN_ADDR/readyz" >/dev/null || fail "erp-server is not ready on $endpoint after a minute ($i checks)"
  model_live_tokens
  printf '%s\n' "$endpoint" >"$WORK/model.live"
}

# model_live_stop VAR stops the process whose id VAR holds and empties VAR,
# so the walkthrough's cleanup does not stop it again.
model_live_stop() {
  local -n pid=$1
  [ -n "$pid" ] || return 0
  kill "$pid" 2>/dev/null || true # it may have exited already: then there is nothing to stop
  wait "$pid" 2>/dev/null || true # its exit status after a kill says nothing about the switch
  pid=''
}

# model_live_tokens mints the story's tenant's passes again: the
# development issuer's key is made at start, so the restarted server
# refuses the ones the story minted (the walkthrough's last lines name
# them for a look around).
model_live_tokens() {
  local f subject
  for f in "$WORK"/tokens/*.tenant; do
    [ -e "$f" ] && [ "$(cat "$f")" = "$TENANT" ] || continue
    subject=$(basename "$f" .tenant)
    "$BIN/erp" token -tenant "$TENANT" -subject "$subject" >"$WORK/tokens/$subject" 2>"$WORK/live-token.err" ||
      fail "no pass for $subject from the restarted server ($(cat "$WORK/live-token.err"))"
  done
}
