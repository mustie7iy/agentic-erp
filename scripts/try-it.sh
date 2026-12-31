#!/usr/bin/env bash
# Try the product on this machine (make try-it, docs/try-it.md): the pilot
# walkthrough's story of Maple Industries Canada told against a real
# erp-server, then the web workspace (erp-web) opened on the story's data
# for the story's people to sign in to in a browser. It runs
# scripts/walkthrough.sh with its own databases, ports and work directory,
# and keeps the story's text in story.log there.
#
# Sign-in goes the product's own way (ADR-0052 §5, ADR-0031): once the
# story has ended, a stand-in for the company's sign-in service
# (internal/platform/authn/authntest/signinstub: the tests' identity
# provider with a page to pick a person) is registered as the tenant's
# identity provider, with its web client, through the control plane
# (registerIdentityProvider), and the story's people are bound to it
# (bindPrincipal); erp-server, with a global directory as in production,
# projects the web client there, and erp-web finds it by its login code.
# Nothing in erp-server or erp-web is relaxed: they run with
# ERP_ENV=development, as the walkthrough's server does, and every
# listener is on this machine's loopback alone. The step-up before an
# access change (ADR-0031 As built: step-up) runs with production's rule,
# a recent sign-in with a second factor: the stand-in is registered with
# the amr value "mfa", and asks the person to confirm the second factor
# when the workspace signs them in again for one.
#
#   scripts/try-it.sh [start]   build, make the databases afresh, tell the story, then open the web workspace
#   scripts/try-it.sh stop      stop what start started
#   scripts/try-it.sh status    whether it runs, and its addresses
#   scripts/try-it.sh reset     stop, then drop the try-it databases
#   scripts/try-it.sh crawl     crawl every screen as each of the story's people, read-only (docs/try-it.md)
#   scripts/try-it.sh workspace TENANT   the walkthrough starts it once the story has ended (WALKTHROUGH_THEN)
#
#   DATABASE_URL    the PostgreSQL server (default make db-up's); its database part is replaced by TRY_IT_DB
#   TRY_IT_DB       the database (default tryit), and TRY_IT_DB_directory beside it, both made afresh
#                   on each start through the server's Docker container
#   TRY_IT_DIR      where the binaries, the story's files and the logs go (default ${TMPDIR:-/tmp}/erp-try-it)
#   TRY_IT_PORT     the first of the ports used, the API's (default 39180): it and the next eight (+8 the
#                   walkthrough's identity provider stand-in), then +10 the server's admin listener, +11 the sign-in stand-in, +12 the web workspace, +13 its admin
#   TRY_IT_PAUSE    none (default: the story runs through), tour (wait for Enter at the story's tour
#                   stops) or all (after every step); without a terminal it is none
#   TRY_IT_MODEL_KEY_FILE   the Claude API key's file (default ~/.config/erp-try-it/model-api-key): live mode
#   TRY_IT_MODEL_ENDPOINT   for scripts/test-try-it.sh and a lane's end-to-end check alone: a stand-in on this
#                   machine (http://127.0.0.1:PORT) in place of https://api.anthropic.com in live mode
#   TRY_IT_RUNNER_RENEW, TRY_IT_RUNNER_RETRY   the agents' runners' pass renewal and restart waits, in
#                   seconds (scripts/try-it/runners.sh; default 3000 and 10)
#   TRY_IT_LIVE_RUNNERS   the agents, by their subjects, whose runner live mode starts (default none): each run
#                   a person asks them for is then a real, paid call
#
# Once the story has ended, the agents whose answers the try-out has canned
# (scripts/try-it/agents: risk, access, integration monitoring, count
# planning, supplier invoice exceptions, collections) get a runner each (erp agent serve, ADR-0086 S3), so a run a
# person asks for on the Ask an agent screen ends with a canned
# recommendation of the model stand-in; stop stops them, and live mode
# starts those of TRY_IT_LIVE_RUNNERS alone (scripts/try-it/runners.sh, docs/try-it.md).
#
# Live mode (product owner 2026-12-16; ADR-0036 As built, the try-out on the
# real API) is off unless the key file exists. The story still runs on the
# model stand-in, at no cost and the same every time; once it has ended, the
# model's real price is recorded (scripts/try-it/model-prices.json, from
# that day, UTC) and erp-server is started again on the same data with
# https://api.anthropic.com and the key, the stand-in stopped
# (scripts/walkthrough/live.sh): what a person then does by hand that asks
# a model is a real call at the real price. The file must be the user's,
# readable by them alone (mode 600), and outside the repository and the
# try-out's directory. The key goes to erp-server as a file: reference
# alone: this script never reads it, so it is in no variable, command
# line, environment, log or output. Back to the stand-in: remove the file,
# then stop and start again.
#
# Needs bash 5, Go, jq, curl, openssl and Docker's PostgreSQL (make db-up).
if [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
  echo "$(basename "$0"): needs bash 5 or later, got $BASH_VERSION at $BASH (on macOS: brew install bash, with Homebrew's bin first on PATH)" >&2
  exit 1
fi
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
# shellcheck source=lib/on-exit.sh
. "$ROOT/scripts/lib/on-exit.sh"
SERVER_URL="${DATABASE_URL:-postgres://postgres:dev@localhost:55432/postgres?sslmode=disable}"
DB="${TRY_IT_DB:-tryit}"
DIRDB="${DB}_directory"
DIR="${TRY_IT_DIR:-${TMPDIR:-/tmp}/erp-try-it}"
DIR="${DIR%/}"
PORT="${TRY_IT_PORT:-39180}"
PID_FILE="$DIR/try-it.pid"
LOGIN_CODE=maple
KEY_FILE="${TRY_IT_MODEL_KEY_FILE:-$HOME/.config/erp-try-it/model-api-key}"
LIVE_KEY=''

# The story's tour stops (TRY_IT_PAUSE=tour), in its order (docs/try-it.md).
# shellcheck source=try-it/runners.sh
. "$ROOT/scripts/try-it/runners.sh"

TOUR='step_tenant step_procure step_invoices step_payment step_statement step_reports step_capture step_dunning step_sales_order step_screens_data step_close'

die() {
  echo "try-it: $*" >&2
  exit 1
}

# The try-out is development alone: its sign-in stand-in lets anyone at
# this machine sign in as anyone in the story, and reset drops databases.
# A shell whose ERP_ENV names another environment (production) is refused
# before anything is built, made or dropped; stop and status stay allowed.
case "${1:-start}" in
  stop | status) ;;
  *) [ "${ERP_ENV:-development}" = development ] || die "ERP_ENV is ${ERP_ENV}: the try-out runs only where ERP_ENV is development or unset" ;;
esac

[[ "$DB" =~ ^[a-z_][a-z0-9_]{0,40}$ ]] || die "TRY_IT_DB must be a plain lower-case name of at most 41 characters, not $DB"
[[ "$PORT" =~ ^[0-9]+$ ]] && [ "$PORT" -ge 1024 ] && [ "$PORT" -le 65000 ] || die "TRY_IT_PORT must be a port from 1024 to 65000, not $PORT"

# The database URLs: the server's, with TRY_IT_DB or the directory's for its database.
if [[ ! "$SERVER_URL" =~ ^(postgres(ql)?://)(([^:@/]+)(:[^@/]*)?@)?([^/:?]+)(:([0-9]+))?(/[^?]*)?(\?.*)?$ ]]; then
  die "DATABASE_URL is not a postgres:// URL"
fi
# The databases are dropped and made in the Docker container that publishes
# the URL's port on this machine, so the URL must name this machine, and the
# try-out never takes a database of the server's own (reset drops it).
case "${BASH_REMATCH[6]}" in
  localhost | 127.0.0.1) ;;
  *) die "DATABASE_URL must name this machine (localhost or 127.0.0.1), not ${BASH_REMATCH[6]}" ;;
esac
case "$DB" in
  postgres | template*) die "TRY_IT_DB must name a database of the try-out's own, not $DB" ;;
esac
DB_USER="${BASH_REMATCH[4]:-postgres}"
DB_PORT="${BASH_REMATCH[8]:-5432}"
DB_URL="${BASH_REMATCH[1]}${BASH_REMATCH[3]}${BASH_REMATCH[6]}${BASH_REMATCH[7]}/$DB${BASH_REMATCH[10]}"
DIR_URL="${BASH_REMATCH[1]}${BASH_REMATCH[3]}${BASH_REMATCH[6]}${BASH_REMATCH[7]}/$DIRDB${BASH_REMATCH[10]}"

API="127.0.0.1:$PORT"
ADMIN="127.0.0.1:$((PORT + 10))"
SIGNIN="127.0.0.1:$((PORT + 11))"
WEB="127.0.0.1:$((PORT + 12))"
WEB_ADMIN="127.0.0.1:$((PORT + 13))"
WEB_URL="https://$WEB"
OPERATOR=''
SIGNIN_PID=''
WEB_PID=''

# running is the walkthrough's process id when it runs, else nothing. The
# pid file outlives a run stopped by Ctrl-C, and the system may give its
# number to another program since: only a process running this script or
# the walkthrough it became counts, and a stale file is removed.
running() {
  local pid
  [ -s "$PID_FILE" ] || return 0
  pid=$(cat "$PID_FILE")
  if [[ "$pid" =~ ^[0-9]+$ ]] && ps -p "$pid" -o command= 2>/dev/null | grep -qE 'scripts/(walkthrough|try-it)\.sh'; then
    echo "$pid"
  else
    rm -f "$PID_FILE"
  fi
}

# container is the Docker container that publishes the database's port.
container() {
  command -v docker >/dev/null || return 0
  docker ps --filter "publish=$DB_PORT" --format '{{.Names}}' 2>/dev/null | head -1
}

# psql_in CONTAINER SQL runs SQL as the URL's user in the container.
psql_in() {
  docker exec -e PGOPTIONS='-c client_min_messages=warning' "$1" psql -X -q -U "$DB_USER" -d postgres -tAc "$2"
}

# drop_databases drops the try-out's databases.
drop_databases() {
  local c=$1 d
  for d in "$DB" "$DIRDB"; do
    psql_in "$c" "DROP DATABASE IF EXISTS $d WITH (FORCE)" || die "could not drop database $d in container $c"
  done
}

# live_key sets LIVE_KEY to the model key file's path when it exists, and
# refuses one that a link names, that is not this user's, that others may
# read (mode 600 alone), that is empty, that has other names (hard links),
# or that lies in the repository, any git work tree or the try-out's
# directory (copied, shared, committed or removed whole). It
# looks at the file and never reads it.
live_key() {
  local f=$KEY_FILE dir mode root links tdir
  if [ -n "${TRY_IT_MODEL_ENDPOINT:-}" ] && [[ ! "$TRY_IT_MODEL_ENDPOINT" =~ ^http://127\.0\.0\.1:[0-9]+$ ]]; then
    die "TRY_IT_MODEL_ENDPOINT is for the scripts' tests alone, a stand-in on this machine (http://127.0.0.1:PORT), not $TRY_IT_MODEL_ENDPOINT"
  fi
  [ -e "$f" ] || [ -L "$f" ] || return 0
  [[ "$f" = /* ]] || die "the model key file must be named by an absolute path, not $f"
  [ ! -L "$f" ] || die "the model key file $f is a link: put the key in the file itself"
  [ -f "$f" ] || die "the model key file $f is not a file"
  [ -O "$f" ] || die "the model key file $f is not yours: it must belong to $(id -un)"
  dir=$(cd "$(dirname "$f")" && pwd -P) || die "cannot reach the folder of the model key file $f"
  f="$dir/$(basename "$f")"
  root=$(cd "$ROOT" && pwd -P)
  case "$f" in
    "$root"/*) die "the model key file $f is in the repository ($root): put it outside, for example in ~/.config/erp-try-it/" ;;
  esac
  if [ -d "$DIR" ]; then
    tdir=$(cd "$DIR" && pwd -P)
    case "$f" in
      "$tdir"/*) die "the model key file $f is in the try-out's directory ($DIR), which start and reset clear: put it outside" ;;
    esac
  fi
  if git -C "$dir" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    die "the model key file $f is in a git work tree: put it outside every repository, for example in ~/.config/erp-try-it/"
  fi
  links=$(stat -c %h "$f" 2>/dev/null || stat -f %l "$f")
  [ "$links" = 1 ] || die "the model key file $f has $links names (hard links): keep the key in one file of its own"
  mode=$(stat -c %a "$f" 2>/dev/null || stat -f %Lp "$f")
  [ "$mode" = 600 ] || die "the model key file $f has mode $mode: it must be readable by you alone (chmod 600 $f)"
  [ -s "$f" ] || die "the model key file $f is empty"
  LIVE_KEY=$f
}

# fresh_databases makes the try-out's databases afresh: each start tells
# the story as a new company, whose sign-in service and login code an
# earlier one's would hold (identity.provider_taken).
fresh_databases() {
  local c d
  c=$(container)
  [ -n "$c" ] || die "no Docker container publishes port $DB_PORT (make db-up starts one)"
  drop_databases "$c"
  for d in "$DB" "$DIRDB"; do
    psql_in "$c" "CREATE DATABASE $d" || die "could not create database $d in container $c"
  done
  echo "try-it: made databases $DB and $DIRDB afresh in container $c"
}

build() {
  local name pkg
  echo "try-it: building the server, the web workspace, the command line and the stand-ins (the first time takes a few minutes)..."
  mkdir -p "$DIR/bin"
  for name in erp:cmd/erp erp-server:cmd/erp-server erp-web:cmd/erp-web signinstub:internal/platform/authn/authntest/signinstub \
    natsstub:internal/platform/natsbus/natstest/natsstub webhookstub:internal/platform/webhook/webhooktest/webhookstub \
    providerstub:internal/einvoicing/einvoicetest/providerstub wmsstub:internal/integration/wmstest/wmsstub \
    vaultstub:internal/platform/secrets/vaulttest/vaultstub modelstub:internal/llm/llmtest/modelstub \
    sftpstub:internal/platform/sftpclient/sftptest/sftpstub; do
    pkg=${name#*:}
    (cd "$ROOT" && go build -o "$DIR/bin/${name%%:*}" "./$pkg") || die "the build of $pkg failed"
  done
  # The walkthrough starts the workspace as one command (WALKTHROUGH_THEN).
  # shellcheck disable=SC2016 # "$@" belongs to the script written
  printf '#!/usr/bin/env bash\nexec %q workspace "$@"\n' "$ROOT/scripts/try-it.sh" >"$DIR/bin/workspace"
  chmod +x "$DIR/bin/workspace"
}

check_ports() {
  local p
  for p in $(seq "$PORT" $((PORT + 8))) $(seq $((PORT + 10)) $((PORT + 13))); do
    if (: <"/dev/tcp/127.0.0.1/$p") 2>/dev/null; then
      die "port $p is in use: stop what uses it (scripts/try-it.sh stop), or set TRY_IT_PORT to another free range"
    fi
  done
}

# web_secrets makes the web workspace's certificate for 127.0.0.1 (made
# here, so the browser warns once: no authority vouches for it), the key
# its sessions are sealed with, and the folder its client key goes in.
web_secrets() {
  rm -rf "$DIR/web"
  mkdir -p "$DIR/web/clients"
  chmod 700 "$DIR/web"
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 30 -subj /CN=127.0.0.1 \
    -addext subjectAltName=IP:127.0.0.1 -keyout "$DIR/web/tls.key" -out "$DIR/web/tls.crt" 2>/dev/null ||
    die "openssl could not make the web workspace's certificate"
  head -c 32 /dev/urandom | base64 >"$DIR/web/session.key"
  chmod 600 "$DIR/web/tls.key" "$DIR/web/session.key"
}

start() {
  local pid pause_all=0 pause_at=''
  pid=$(running)
  [ -z "$pid" ] || die "already running (process $pid): scripts/try-it.sh stop first"
  case "${TRY_IT_PAUSE:-none}" in
    all) pause_all=1 ;;
    tour) pause_at=$TOUR ;;
    none) ;;
    *) die "TRY_IT_PAUSE must be none, tour or all" ;;
  esac
  if [ ! -t 0 ]; then pause_all=0 pause_at=''; fi
  live_runners_named
  live_key
  if [ -n "$LIVE_KEY" ]; then
    cat <<EOF
try-it: LIVE MODE. The story runs on the model stand-in, at no cost; when it has ended, the try-out
  switches to the real Claude API, and what you then do that asks a model costs real money.
  The server will read the key from $LIVE_KEY (this script does not read it).
EOF
  fi
  check_ports
  mkdir -p "$DIR"
  fresh_databases
  build
  web_secrets
  "$DIR/bin/signinstub" -directory "$DIR_URL" || die "could not make the directory's schema in $DIRDB"
  rm -rf "$DIR/work"
  cat <<EOF

try-it: the story of Maple Industries Canada starts now, told step by step (half an hour to an hour).
  Its text is kept in $DIR/story.log
  When it ends, this window prints the address to open in your browser (docs/try-it.md).
  Stop: Ctrl-C here, or scripts/try-it.sh stop in another window.

EOF
  # Without the key file nothing of live mode is passed on, whatever the
  # shell holds: the try-out runs as it always has.
  unset WALKTHROUGH_MODEL_LIVE WALKTHROUGH_MODEL_LIVE_KEY WALKTHROUGH_MODEL_LIVE_PRICES TRY_IT_LIVE_KEY_FILE
  if [ -n "$LIVE_KEY" ]; then
    export WALKTHROUGH_MODEL_LIVE="${TRY_IT_MODEL_ENDPOINT:-https://api.anthropic.com}" WALKTHROUGH_MODEL_LIVE_KEY="file:$LIVE_KEY" \
      WALKTHROUGH_MODEL_LIVE_PRICES="$ROOT/scripts/try-it/model-prices.json" TRY_IT_LIVE_KEY_FILE="$LIVE_KEY"
  fi
  echo $$ >"$PID_FILE"
  # erp-server with a global directory, as in production: it projects the
  # web client the workspace step registers there (ADR-0052 G8).
  export ERP_DIRECTORY_URL="$DIR_URL" ERP_CELL_API_URL="http://$API" ERP_CELL_CONTROL_URL="http://$ADMIN" ERP_CELL_REGION=ca-central
  export DATABASE_URL="$DB_URL" WALKTHROUGH_DIR="$DIR/work" WALKTHROUGH_BIN="$DIR/bin" WALKTHROUGH_KEEP=1 \
    WALKTHROUGH_THEN="$DIR/bin/workspace" WALKTHROUGH_PAUSE="$pause_all" WALKTHROUGH_PAUSE_AT="$pause_at" \
    WALKTHROUGH_API_ADDR="$API" WALKTHROUGH_ADMIN_ADDR="$ADMIN" \
    WALKTHROUGH_MODEL_ADDR="127.0.0.1:$((PORT + 1))" WALKTHROUGH_SFTP_ADDR="127.0.0.1:$((PORT + 2))" \
    WALKTHROUGH_NATS_ADDR="127.0.0.1:$((PORT + 3))" WALKTHROUGH_HOOK_ADDR="127.0.0.1:$((PORT + 4))" \
    WALKTHROUGH_PROVIDER_ADDR="127.0.0.1:$((PORT + 5))" WALKTHROUGH_WMS_ADDR="127.0.0.1:$((PORT + 6))" \
    WALKTHROUGH_VAULT_ADDR="127.0.0.1:$((PORT + 7))" WALKTHROUGH_SIGNIN_ADDR="127.0.0.1:$((PORT + 8))"
  # The walkthrough takes this process's id (in the pid file), so stop
  # reaches it, and its own exit handling stops the server, the stand-ins
  # and the workspace.
  exec > >(tee "$DIR/story.log") 2>&1
  exec "$ROOT/scripts/walkthrough.sh"
}

# control METHOD PATH [BODY [HEADER...]] calls the control plane as the
# try-out's operator and prints the answer; a refusal stops the workspace.
control() {
  local method=$1 path=$2 body=${3:-} status h
  shift $(($# < 3 ? $# : 3))
  local args=(-sS -o "$DIR/control.json" -w '%{http_code}' -X "$method" -H "Authorization: Bearer $OPERATOR" -H 'Content-Type: application/json')
  for h in "$@"; do args+=(-H "$h"); done
  if [ -n "$body" ]; then args+=(--data-binary "$body"); fi
  status=$(curl "${args[@]}" "http://$ADMIN/control/v1$path") || die "the control plane did not answer $method $path"
  case "$status" in
    2??) cat "$DIR/control.json" ;;
    *) die "the control plane refused $method $path with $status: $(cat "$DIR/control.json")" ;;
  esac
}

# wait_for URL waits up to a minute for URL to answer.
wait_for() {
  local i
  for i in $(seq 1 120); do
    if curl -skf "$1" >/dev/null 2>&1; then return 0; fi
    sleep 0.5
  done
  die "$1 did not answer within a minute ($i checks)"
}

# register TENANT registers the sign-in stand-in as the tenant's identity
# provider with erp-web's client and prints the provider's id. Its amr
# value "mfa" is how its tokens prove a second factor, which a step-up
# needs (the stand-in's second-factor page).
register() {
  local body
  body=$(jq -n --arg is "http://$SIGNIN" --arg code "$LOGIN_CODE" --arg ref "file:$DIR/web/clients/$LOGIN_CODE.pem" \
    '{issuer: $is, audience: "erp-api", amr_values: ["mfa"],
      web_client: {client_id: "erp-web", auth_method: "private_key_jwt", credential_ref: $ref, login_code: $code, scope: "openid erp-api"}}')
  control POST "/tenants/$1/identity-providers" "$body" "Idempotency-Key: try-it-$1" | jq -r .id
}

# bind_people TENANT PROVIDER binds the story's people (humans with a
# subject, active) to the provider and writes the stand-in's people file;
# the walkthrough's development passes are theirs no more.
bind_people() {
  local tenant=$1 provider=$2 principals='[]' page next='' id subject version
  while :; do
    page=$(control GET "/tenants/$tenant/principals?binding=all&page_size=200${next:+&page_token=$next}")
    principals=$(jq -c --argjson acc "$principals" '$acc + [.items[] | select(.kind == "human" and .status == "active" and .external_subject != null)]' <<<"$page")
    next=$(jq -r '.next_page_token // empty' <<<"$page")
    [ -n "$next" ] || break
  done
  while IFS=$'\t' read -r id subject version; do
    control POST "/tenants/$tenant/principals/$id:bind" "$(jq -n --arg p "$provider" --arg s "$subject" '{identity_provider_id: $p, subject: $s}')" \
      "If-Match: \"$version\"" >/dev/null
  done < <(jq -r '.[] | [.id, .external_subject, .version] | @tsv' <<<"$principals")
  jq -c --arg t "$tenant" '{tenant_id: $t, people: [.[] | {subject: .external_subject, name: .display_name}]}' <<<"$principals" >"$DIR/people.json"
}

# workspace TENANT opens the web workspace on the story's tenant: the
# sign-in stand-in registered as its identity provider, the people bound
# to it, and erp-web. It runs until it is stopped: the walkthrough stops
# it with the server, and it stops the two it started.
workspace() {
  local tenant=$1 provider
  [[ "$tenant" =~ ^[0-9a-f-]{36}$ ]] || die "workspace: want the tenant's id, not $tenant"
  on_exit 'stop_runners; kill $SIGNIN_PID $WEB_PID 2>/dev/null || true' # either may have exited already
  trap 'finished; exit 0' TERM # the walkthrough stops it so; started with &, it ignores Ctrl-C's INT, which stops the walkthrough
  OPERATOR=$(ERP_ADMIN_URL="http://$ADMIN" "$DIR/bin/erp" token -subject try-it) || die "no operator pass from the development issuer"
  rm -f "$DIR/signin.url" "$DIR/people.json"
  "$DIR/bin/signinstub" -addr "$SIGNIN" -web "$WEB_URL" -key "$DIR/web/clients/$LOGIN_CODE.pem" -people "$DIR/people.json" \
    -ready "$DIR/signin.url" >"$DIR/signin.log" 2>&1 &
  SIGNIN_PID=$!
  wait_for "http://$SIGNIN/.well-known/openid-configuration"
  provider=$(register "$tenant")
  bind_people "$tenant" "$provider"
  ERP_ENV=development ERP_WEB_ADDR="$WEB" ERP_WEB_ADMIN_ADDR="$WEB_ADMIN" ERP_WEB_PUBLIC_URL="$WEB_URL" ERP_WEB_API_URL="http://$API" \
    ERP_WEB_PUBLIC_CERT="file:$DIR/web/tls.crt" ERP_WEB_PUBLIC_KEY="file:$DIR/web/tls.key" ERP_WEB_DIRECTORY_URL="$DIR_URL" \
    ERP_WEB_SESSION_KEY="file:$DIR/web/session.key" ERP_WEB_CLIENT_CREDENTIALS="file:$DIR/web/clients/" \
    "$DIR/bin/erp-web" >"$DIR/web.log" 2>&1 &
  WEB_PID=$!
  wait_for "http://$WEB_ADMIN/livez"
  cat <<EOF

━━ The web workspace is open
   In your browser, open   $WEB_URL/login/$LOGIN_CODE
   The browser first warns that the connection is not private: its certificate was made on this Mac for
   the try-out. Continue to the site (Chrome: Advanced, then Proceed; Safari: Show Details, then visit
   this website). Then choose who you are, for example Carla Controller ($(jq '.people | length' "$DIR/people.json") people can sign in).
   The tour of the screens is in docs/try-it.md. Stop with Ctrl-C here, or scripts/try-it.sh stop.

EOF
  invoice_journey
  live_banner
  start_runners "$tenant"
  wait "$WEB_PID"
  finished
}

# invoice_journey says where the document is that a person captures in the
# browser (docs/demo-script.md, Journey 1; the story writes it), and that
# the invoice's page asks the exceptions agent about it once its match
# held it (ADR-0086).
invoice_journey() {
  cat <<EOF
━━ A supplier's invoice to capture in the browser (as Alex Payables; docs/demo-script.md, Journey 1)
     $DIR/work/TY-7002.pdf
   Once its match has put it on hold, "Ask the agent" on its page has the invoice exceptions agent look at it.

EOF
}

# live_banner says, in live mode, that the try-out now calls the real API.
live_banner() {
  [ -n "${WALKTHROUGH_MODEL_LIVE:-}" ] || return 0
  cat <<EOF
━━ The try-out is now LIVE on the real Claude API ($WALKTHROUGH_MODEL_LIVE)
   What you do by hand that asks a model (capturing an invoice from its document, an agent's run) is a real
   call at Claude Opus 5.5's price from today (scripts/try-it/model-prices.json), and costs real money on the
   key's account; the story's own calls were made on the stand-in and cost nothing. Administration, AI policy
   shows the month's spending against Maple's cap.
   The server read the key from   ${TRY_IT_LIVE_KEY_FILE:-}
   Back to the stand-in: remove that file, then scripts/try-it.sh stop and make try-it again.

EOF
}

stop() {
  local pid i
  stop_runners # first, while the server they settle their runs with still runs
  pid=$(running)
  if [ -z "$pid" ]; then
    echo "try-it: not running"
    rm -f "$PID_FILE"
    return
  fi
  kill -TERM "$pid"
  for i in $(seq 1 100); do
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.2
  done
  if kill -0 "$pid" 2>/dev/null; then
    die "process $pid has not stopped after 20 seconds ($i checks); it is still running"
  fi
  rm -f "$PID_FILE"
  echo "try-it: stopped"
}

status() {
  local pid
  pid=$(running)
  if [ -z "$pid" ]; then
    echo "try-it: not running"
    return
  fi
  echo "try-it: running (process $pid), databases $DB and $DIRDB, the story's text in $DIR/story.log"
  if curl -sf "http://$ADMIN/readyz" >/dev/null; then echo "  the server answers at http://$API"; else echo "  the server is starting"; fi
  if [ -s "$DIR/work/model.live" ]; then
    echo "  LIVE: its model calls go to $(cat "$DIR/work/model.live") and cost real money"
  fi
  runners_status
  if curl -sf "http://$WEB_ADMIN/livez" >/dev/null; then
    echo "  the web workspace is open: $WEB_URL/login/$LOGIN_CODE"
  elif [ -s "$DIR/people.json" ]; then
    echo "  the web workspace has stopped: see $DIR/web.log and $DIR/signin.log"
  else
    echo "  the web workspace opens once the story has ended (if the story has ended, see $DIR/story.log)"
  fi
}

reset() {
  local c
  stop
  c=$(container)
  [ -n "$c" ] || die "no Docker container publishes port $DB_PORT: drop databases $DB and $DIRDB yourself"
  drop_databases "$c"
  rm -rf "$DIR/work" "$DIR/web"
  echo "try-it: dropped databases $DB and $DIRDB"
}

# crawl runs the screens' crawl (internal/web/e2e's TestCrawlTryOut,
# ADR-0052 As built 2026-12-16) against the running try-out: it signs in
# through the sign-in stand-in as each person of people.json in turn and
# follows every link the workspace shows them, GET alone, never sending a
# form, so the story's data is left as it is. Its findings go to
# $DIR/crawl.txt; it fails when there is one. The test runs with no
# database of its own (DATABASE_URL empty: pgtest makes none).
crawl() {
  curl -sf "http://$WEB_ADMIN/livez" >/dev/null || die "the web workspace is not open: start the try-out and wait for its address"
  [ -s "$DIR/people.json" ] || die "no people to sign in as yet: $DIR/people.json is missing"
  echo "try-it: crawling $WEB_URL as each of the story's people; the findings go to $DIR/crawl.txt"
  (cd "$ROOT" && DATABASE_URL='' ERP_CRAWL_URL="$WEB_URL" ERP_CRAWL_LOGIN="$LOGIN_CODE" ERP_CRAWL_PEOPLE="$DIR/people.json" \
    ERP_CRAWL_CA="$DIR/web/tls.crt" ERP_CRAWL_REPORT="$DIR/crawl.txt" \
    go test -count=1 -timeout 60m -run '^TestCrawlTryOut$' -v ./internal/web/e2e)
}

case "${1:-start}" in
  start) start ;;
  stop) stop ;;
  status) status ;;
  reset) reset ;;
  crawl) crawl ;;
  workspace)
    [ $# -eq 2 ] || die "usage: scripts/try-it.sh workspace TENANT (the walkthrough starts it)"
    workspace "$2"
    ;;
  *) die "usage: scripts/try-it.sh [start|stop|status|reset|crawl]" ;;
esac
