#!/usr/bin/env bash
# Tests scripts/try-it.sh's refusals, each before it builds, makes, drops or
# starts anything (tryitship review round 1): an environment other than
# development, a database or server the try-out must not take, and a port
# out of range. The commands that only look (stop, status) stay allowed.
# Then its live mode (product owner 2026-12-16): a model key file it must
# refuse, refused before anything is made; and, in a copy of the scripts
# with stand-ins for Docker, go, the walkthrough and the binaries, that
# without the key file nothing of live mode reaches the walkthrough, and
# that with it erp-server is started again on the endpoint with the key's
# file: reference, the real price recorded from today, and the key's text
# in no output, log, file or environment of the try-out.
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
  env TRY_IT_DIR="$work/dir" DATABASE_URL='postgres://postgres@localhost:1/none' TRY_IT_MODEL_KEY_FILE="$work/no-key" "${@:1:$#-1}" "$root/scripts/try-it.sh" "${!#}" 2>"$work/err" >/dev/null || status=$?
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
  if out=$(env TRY_IT_DIR="$work/dir" DATABASE_URL='postgres://postgres@localhost:1/none' TRY_IT_MODEL_KEY_FILE="$work/no-key" ERP_ENV=production "$root/scripts/try-it.sh" "$cmd" 2>&1) && [ "$out" = "try-it: not running" ]; then
    echo "ok   ERP_ENV=production allows $cmd"
  else
    echo "FAIL ERP_ENV=production allows $cmd: got $out, want try-it: not running" >&2
    failed=1
  fi
done

# Live mode: a key file the try-out must refuse. The key is fake: no test
# has or looks for a real one, and nothing here calls the real API.
fake_key="sk-ant-fake-$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')"
mkdir -p "$work/config"
key="$work/config/model-api-key"
printf '%s\n' "$fake_key" >"$key"
chmod 600 "$key"
cp "$key" "$work/config/open-key"
chmod 644 "$work/config/open-key"
: >"$work/config/empty-key"
chmod 600 "$work/config/empty-key"
ln -s "$key" "$work/config/linked-key"
ln -s "$root" "$work/repo-link"
cp -p "$key" "$work/config/first-name"
ln "$work/config/first-name" "$work/config/second-name"
mkdir -p "$work/other-repo"
git -C "$work/other-repo" init -q
cp -p "$key" "$work/other-repo/model-api-key"
refused "a key file others may read" "it must be readable by you alone" TRY_IT_MODEL_KEY_FILE="$work/config/open-key" start
refused "an empty key file" "is empty" TRY_IT_MODEL_KEY_FILE="$work/config/empty-key" start
refused "a key file that is a link" "is a link" TRY_IT_MODEL_KEY_FILE="$work/config/linked-key" start
refused "a key file in the repository" "is in the repository" TRY_IT_MODEL_KEY_FILE="$root/scripts/try-it/model-prices.json" start
refused "a key file in the repository through a link" "is in the repository" TRY_IT_MODEL_KEY_FILE="$work/repo-link/scripts/try-it/model-prices.json" start
refused "a key file with another name" "hard links" TRY_IT_MODEL_KEY_FILE="$work/config/second-name" start
refused "a key file in another git work tree" "in a git work tree" TRY_IT_MODEL_KEY_FILE="$work/other-repo/model-api-key" start
mkdir -p "$work/existing-dir"
status=0
env TRY_IT_DIR="$work/existing-dir" DATABASE_URL='postgres://postgres@localhost:1/none' TRY_IT_MODEL_KEY_FILE="$work/other-repo/model-api-key" \
  "$root/scripts/try-it.sh" start >/dev/null 2>"$work/err" || status=$?
if [ "$status" != 1 ] || ! grep -q "in a git work tree" "$work/err" || [ -n "$(ls "$work/existing-dir")" ]; then
  echo "FAIL a key file in another git work tree, the try-out's directory there: got status $status, $(cat "$work/err")" >&2
  failed=1
else
  echo "ok   a key file in another git work tree, the try-out's directory there"
fi
refused "an endpoint other than a stand-in on this machine" "for the scripts' tests alone" TRY_IT_MODEL_KEY_FILE="$key" TRY_IT_MODEL_ENDPOINT=https://api.example.com start
mkdir -p "$work/tryit-dir"
cp -p "$key" "$work/tryit-dir/model-api-key"
status=0
env TRY_IT_DIR="$work/tryit-dir" DATABASE_URL='postgres://postgres@localhost:1/none' TRY_IT_MODEL_KEY_FILE="$work/tryit-dir/model-api-key" \
  "$root/scripts/try-it.sh" start >/dev/null 2>"$work/err" || status=$?
if [ "$status" != 1 ] || ! grep -q "is in the try-out's directory" "$work/err" || [ "$(ls "$work/tryit-dir")" != model-api-key ]; then
  echo "FAIL a key file in the try-out's directory: got status $status, $(cat "$work/err"), want 1 and nothing made" >&2
  failed=1
else
  echo "ok   a key file in the try-out's directory"
fi

# fake_root DIR copies the scripts start runs into DIR, with stand-ins: on
# PATH for docker (a container that takes every command) and go (which
# builds the stand-in binaries of fakes/ by their names, others exiting
# 0), and in place of scripts/walkthrough.sh one that writes what it was
# given and, in live mode, starts a stand-in erp-server and switches it
# with the real scripts/walkthrough/live.sh. The stand-in erp-server
# writes its environment and answers /readyz on its admin address; its
# prices load keeps the file it was given.
fake_root() {
  local r=$1
  mkdir -p "$r/scripts/lib" "$r/scripts/walkthrough" "$r/scripts/try-it" "$r/shim" "$r/fakes" "$r/out"
  cp "$root/scripts/try-it.sh" "$r/scripts/"
  cp "$root/scripts/lib/on-exit.sh" "$r/scripts/lib/"
  cp "$root/scripts/walkthrough/live.sh" "$r/scripts/walkthrough/"
  cp "$root/scripts/try-it/model-prices.json" "$r/scripts/try-it/"
  cat >"$r/shim/docker" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = ps ]; then echo fake-postgres; fi
EOF
  cat >"$r/shim/go" <<'EOF'
#!/usr/bin/env bash
out=''
while [ $# -gt 0 ]; do
  if [ "$1" = -o ]; then out=$2; fi
  shift
done
if [ -f "$FAKE_ROOT/fakes/$(basename "$out")" ]; then
  cp "$FAKE_ROOT/fakes/$(basename "$out")" "$out"
else
  printf '#!/usr/bin/env bash\nexit 0\n' >"$out"
fi
chmod +x "$out"
EOF
  cat >"$r/fakes/erp-server" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = prices ]; then
  cp "$4" "$FAKE_ROOT/out/prices.json"
  echo "1 prices recorded by $6"
  exit 0
fi
env | sort >"$FAKE_ROOT/out/server.env"
mkdir -p "$FAKE_ROOT/out/www"
: >"$FAKE_ROOT/out/www/readyz"
exec python3 -m http.server --bind 127.0.0.1 --directory "$FAKE_ROOT/out/www" "${ERP_ADMIN_ADDR##*:}"
EOF
  cat >"$r/fakes/erp" <<'EOF'
#!/usr/bin/env bash
echo "pass-of-${!#}"
EOF
  cat >"$r/scripts/walkthrough.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
{ env | grep -E '^(WALKTHROUGH_MODEL_LIVE|TRY_IT_LIVE_KEY_FILE)' || true; } | sort >"$FAKE_ROOT/out/walkthrough.env"
echo "the story, told on the model stand-in"
[ -n "${WALKTHROUGH_MODEL_LIVE:-}" ] || exit 0
fail() { echo "walkthrough: $*" >&2; exit 1; }
BIN=$WALKTHROUGH_BIN WORK=$WALKTHROUGH_DIR ADMIN_ADDR=$WALKTHROUGH_ADMIN_ADDR TENANT=00000000-0000-4000-8000-000000000001
mkdir -p "$WORK/tokens"
printf '%s' "$TENANT" >"$WORK/tokens/carla.tenant"
export ERP_ADMIN_ADDR=$ADMIN_ADDR ERP_MODEL_API_KEY=walkthrough ERP_MODEL_ENDPOINT="http://$WALKTHROUGH_MODEL_ADDR"
"$BIN/erp-server" >"$WORK/server.log" 2>&1 &
SERVER_PID=$!
sleep 600 &
MODEL_PID=$!
stand_in=$MODEL_PID
for _ in $(seq 1 100); do curl -sf "http://$ADMIN_ADDR/readyz" >/dev/null && break; sleep 0.1; done
. "$ROOT/scripts/walkthrough/live.sh"
model_live
if kill -0 "$stand_in" 2>/dev/null; then echo "the model stand-in still runs"; else echo "the model stand-in stopped"; fi
echo "carla's pass: $(cat "$WORK/tokens/carla")"
kill "$SERVER_PID"
wait "$SERVER_PID" 2>/dev/null || true
EOF
  chmod +x "$r/shim/docker" "$r/shim/go" "$r/fakes/erp-server" "$r/fakes/erp" "$r/scripts/walkthrough.sh"
}

# start_fake NAME ENV... starts the try-out of the copy in $work/NAME with
# ENV, on ports no try-out uses, and keeps its output in out/start.log.
start_fake() {
  local r="$work/$1" port=$((50000 + RANDOM % 10000))
  shift
  fake_root "$r"
  env PATH="$r/shim:$PATH" FAKE_ROOT="$r" TRY_IT_DIR="$r/tryit" TRY_IT_PORT="$port" ERP_ENV=development \
    DATABASE_URL='postgres://postgres@localhost:1/none' "$@" "$r/scripts/try-it.sh" start </dev/null >"$r/out/start.log" 2>&1
  # The story's text goes through tee, which may still be writing.
  for _ in $(seq 1 50); do grep -q "the story, told" "$r/tryit/story.log" 2>/dev/null && break; sleep 0.1; done
}

# check NAME CONDITION... reports the check NAME: ok when CONDITION holds.
check() {
  local name=$1
  shift
  if "$@"; then echo "ok   $name"; else
    echo "FAIL $name" >&2
    failed=1
  fi
}

# Without the key file the try-out runs as before, whatever the shell
# holds: nothing of live mode reaches the walkthrough.
start_fake plain TRY_IT_MODEL_KEY_FILE="$work/config/none" WALKTHROUGH_MODEL_LIVE=https://api.example.com WALKTHROUGH_MODEL_LIVE_KEY=file:/x ||
  check "the try-out without a key file starts" false
check "without a key file nothing of live mode reaches the walkthrough" test ! -s "$work/plain/out/walkthrough.env"
check "without a key file no server is started again" test ! -e "$work/plain/out/server.env"
check "without a key file the try-out says nothing of live mode" bash -c '! grep -q LIVE "$1"' _ "$work/plain/out/start.log"

# With the key file: the switch after the story.
mkdir -p "$work/key folder"
cp -p "$key" "$work/key folder/model-api-key"
start_fake live TRY_IT_MODEL_KEY_FILE="$work/key folder/model-api-key" TRY_IT_MODEL_ENDPOINT=http://127.0.0.1:1234 || check "the try-out with a key file starts" false
real_key="$(cd "$work/key folder" && pwd -P)/model-api-key"
out="$work/live/out"
check "the walkthrough is given the endpoint" grep -qx 'WALKTHROUGH_MODEL_LIVE=http://127.0.0.1:1234' "$out/walkthrough.env"
check "the walkthrough is given the key's file: reference" grep -qx "WALKTHROUGH_MODEL_LIVE_KEY=file:$real_key" "$out/walkthrough.env"
check "erp-server is started again on the endpoint" grep -qx 'ERP_MODEL_ENDPOINT=http://127.0.0.1:1234' "$out/server.env"
check "erp-server is started again with the key's file: reference" grep -qx "ERP_MODEL_API_KEY=file:$real_key" "$out/server.env"
check "the model stand-in is stopped" grep -qx 'the model stand-in stopped' "$work/live/tryit/story.log"
check "the story's people get passes from the restarted server" grep -qx 'carla.s pass: pass-of-carla' "$work/live/tryit/story.log"
check "the try-out says it goes live and where the key is read from" grep -q "LIVE MODE.*" "$out/start.log"
check "the try-out names the key file's path" grep -q "read the key from $real_key" "$out/start.log"
want_prices=$(jq -cn --arg day "$(date -u +%F)" '[{model: "claude-opus-5-5", effective_from: $day, currency: "USD", input: "4.00", output: "20.00", cache_write: "5.00", cache_read: "0.20"}]')
got_prices=$(jq -c . "$out/prices.json" 2>/dev/null || true)
if [ "$got_prices" = "$want_prices" ]; then echo "ok   the confirmed price is recorded from today (UTC), its notes left out"; else
  echo "FAIL the confirmed price: got $got_prices, want $want_prices" >&2
  failed=1
fi
check "the try-out marks itself live" test -s "$work/live/tryit/work/model.live"
# The fake key's text, in no output, log, file or environment of the
# try-out: its directory, what start printed, the walkthrough's and the
# server's environments.
check "the key's text is in no output, log, file or environment" bash -c '! grep -rqF -- "$1" "$2" "$3"' _ "$fake_key" "$work/live/tryit" "$out"

finished
exit "$failed"
