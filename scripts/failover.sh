#!/usr/bin/env bash
# The database failover rehearsal (ADR-0040, T41c), weekly in the nfr job:
# a PostgreSQL 17 primary, a streaming replica of it and PgBouncer in
# transaction mode in front of the primary, all in Docker, and
# TestResilienceDatabaseFailover run against them. The package database is
# created and migrated on the primary directly (the migration runner holds a
# session lock, which PgBouncer's transaction mode cannot carry); the stack
# connects through PgBouncer. The test restarts the primary as a standby,
# promotes the replica and repoints PgBouncer (PAUSE, RELOAD, RESUME).
# The containers and the network are removed on exit (with the package
# database, which pgtest then fails to drop on the former primary, now a
# standby: its "drop it by hand" warning is expected here).
set -euo pipefail
cd "$(dirname "$0")/.."
PREFIX="erp-failover-$$"
# The tag's multi-platform index, so Docker takes the image of the host's
# platform: deploy/images/upstream.txt pins the linux/arm64 image the cells'
# Graviton nodes run, which the amd64 runners of the weekly nfr job cannot
# run natively (the configuration's permissions below were the other cause
# of its refused connections).
PGBOUNCER_IMAGE="ghcr.io/cloudnative-pg/pgbouncer:1.26.1-202611251233-trixie@sha256:9f648625e11f67f5171f1edd31648c7d02a1a4a5e1b8adf7d4a9db30dce8c22b"
# The host ports lie below 32768, outside the ephemeral ranges the kernel
# picks a connection's local port from (Linux 32768-60999, macOS
# 49152-65535). In the 55460s an outgoing connection could hold one: the
# weekly nfr run of 14 December (49210109669) could not publish PgBouncer
# on 55462, "address already in use", moments after Docker pulled its
# image, though nothing in the job listens there. 25460-25462 were chosen
# as unused by the job and the repository (December 2026).
PRIMARY_PORT="${ERP_FAILOVER_PRIMARY_PORT:-25460}"
REPLICA_PORT="${ERP_FAILOVER_REPLICA_PORT:-25461}"
BOUNCER_PORT="${ERP_FAILOVER_PGBOUNCER_PORT:-25462}"
dir="$(mktemp -d)"

cleanup() {
  docker rm -f "$PREFIX-primary" "$PREFIX-replica" "$PREFIX-pgbouncer" >/dev/null 2>&1 || true
  docker network rm "$PREFIX" >/dev/null 2>&1 || true
  rm -rf "$dir"
}
# shellcheck source=scripts/lib/on-exit.sh
. scripts/lib/on-exit.sh
on_exit cleanup

ready() { # container port
  for _ in $(seq 1 120); do
    if docker exec "$1" pg_isready -q -h 127.0.0.1 -p 5432 -U postgres; then return 0; fi
    sleep 0.5
  done
  echo "failover: $1 did not become ready" >&2
  docker logs "$1" >&2
  exit 1
}

docker network create "$PREFIX" >/dev/null
docker run -d --name "$PREFIX-primary" --network "$PREFIX" -p "$PRIMARY_PORT:5432" \
  -e POSTGRES_PASSWORD=dev postgres:17 \
  -c wal_level=replica -c max_wal_senders=5 -c max_connections=300 >/dev/null
ready "$PREFIX-primary"
docker exec "$PREFIX-primary" bash -c 'echo "host replication all all scram-sha-256" >> "$PGDATA/pg_hba.conf"'
docker exec "$PREFIX-primary" psql -q -U postgres -c 'SELECT pg_reload_conf()' >/dev/null

# The replica: a base backup of the primary, streaming from it (-R).
docker run -d --name "$PREFIX-replica" --network "$PREFIX" -p "$REPLICA_PORT:5432" \
  --user postgres -e PGPASSWORD=dev -e PGDATA=/var/lib/postgresql/data/pgdata --entrypoint bash postgres:17 -c \
  "pg_basebackup -h $PREFIX-primary -U postgres -D \"\$PGDATA\" -R -X stream && chmod 700 \"\$PGDATA\" && exec postgres -c hot_standby=on -c max_connections=300" >/dev/null
ready "$PREFIX-replica"

# PgBouncer reads its database host from this file; the test rewrites it
# to the replica's and reloads.
cat >"$dir/pgbouncer.ini" <<EOF
[databases]
* = host=$PREFIX-primary port=5432
[pgbouncer]
listen_addr = 0.0.0.0
listen_port = 6432
pool_mode = transaction
auth_type = scram-sha-256
auth_file = /etc/pgbouncer/userlist.txt
admin_users = postgres
default_pool_size = 40
max_client_conn = 1000
ignore_startup_parameters = extra_float_digits
EOF
echo '"postgres" "dev"' >"$dir/userlist.txt"
# The image runs PgBouncer as its own user (pgbouncer, uid 998), not the
# owner of these files, so the directory must be searchable and the files
# readable by others. mktemp -d makes the directory 0700: on Linux PgBouncer
# stopped at once with 'could not load file "/etc/pgbouncer/pgbouncer.ini":
# Permission denied', and every weekly nfr run's failover step was refused
# on PgBouncer's port (Docker Desktop's file sharing on macOS ignores the
# mode, so the rehearsal passed on a laptop).
chmod 755 "$dir"
chmod 644 "$dir"/*
docker run -d --name "$PREFIX-pgbouncer" --network "$PREFIX" -p "$BOUNCER_PORT:6432" \
  -v "$dir:/etc/pgbouncer" "$PGBOUNCER_IMAGE" >/dev/null

# Wait until PgBouncer answers; when it stops or never answers, fail with
# its own log, so the cause is named here and not as a refused connection
# in the test.
bouncer_ready() {
  for _ in $(seq 1 60); do
    if docker exec "$PREFIX-primary" pg_isready -q -h "$PREFIX-pgbouncer" -p 6432; then return 0; fi
    if [ "$(docker inspect -f '{{.State.Running}}' "$PREFIX-pgbouncer")" != true ]; then
      echo "failover: PgBouncer stopped" >&2
      break
    fi
    sleep 0.5
  done
  echo "failover: PgBouncer did not accept connections on $PREFIX-pgbouncer:6432; its log:" >&2
  docker logs "$PREFIX-pgbouncer" >&2
  exit 1
}
bouncer_ready

DATABASE_URL="postgres://postgres:dev@localhost:$PRIMARY_PORT/postgres?sslmode=disable" \
ERP_TEST_POOLER_HOST="localhost:$BOUNCER_PORT" \
ERP_FAILOVER_PRIMARY_URL="postgres://postgres:dev@localhost:$PRIMARY_PORT/postgres?sslmode=disable" \
ERP_FAILOVER_REPLICA_URL="postgres://postgres:dev@localhost:$REPLICA_PORT/postgres?sslmode=disable" \
ERP_FAILOVER_PGBOUNCER_URL="postgres://postgres:dev@localhost:$BOUNCER_PORT/pgbouncer?sslmode=disable&default_query_exec_mode=simple_protocol" \
ERP_FAILOVER_PGBOUNCER_INI="$dir/pgbouncer.ini" \
ERP_FAILOVER_REPLICA_HOST="$PREFIX-replica" \
ERP_FAILOVER_PRIMARY_CONTAINER="$PREFIX-primary" \
  go test -count=1 -v -timeout 10m ./internal/nfr -run '^TestResilienceDatabaseFailover$'
finished
