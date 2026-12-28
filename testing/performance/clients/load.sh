#!/usr/bin/env bash
# Runs on the client VM. One MySQL, PostgreSQL and MongoDB, each with a light workload, and N
# pmm-client containers that monitor them, a third each.
# The DB load stays light on purpose: what stresses PMM is the number of agents.
#   load.sh start <first> <count> | upgrade
set -euo pipefail
cd /root/perf || exit 1
# Read, not sourced: the PMM password in this file may hold characters the shell would expand.
DB_PASSWORD=$(sed -n 's/^DB_PASSWORD=//p' run.env)
CLIENT_IMAGE=$(sed -n 's/^CLIENT_IMAGE=//p' run.env)
W=/root/perf/clients/workload

db_up() {
  docker network inspect perf >/dev/null 2>&1 || docker network create perf >/dev/null
  mkdir -p init/mysql init/pg; chmod 755 init init/mysql init/pg
  cat >init/mysql/pmm.sql <<SQL
CREATE USER 'pmm'@'%' IDENTIFIED BY '$DB_PASSWORD' WITH MAX_USER_CONNECTIONS 1000;
GRANT SELECT, PROCESS, REPLICATION CLIENT, RELOAD, BACKUP_ADMIN ON *.* TO 'pmm'@'%';
SQL
  cat >init/pg/pmm.sql <<SQL
CREATE USER pmm WITH PASSWORD '$DB_PASSWORD';
GRANT pg_monitor TO pmm;
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
SQL
  chmod 644 init/mysql/pmm.sql init/pg/pmm.sql
  for i in percona/percona-server:8.0 postgres:16 percona/percona-server-mongodb:7.0; do docker pull -q "$i" >/dev/null; done
  run() { docker run -d --network perf --restart unless-stopped --log-opt max-size=20m --log-opt max-file=2 "$@" >/dev/null; }
  run --name mysql -e MYSQL_ROOT_PASSWORD="$DB_PASSWORD" -v /root/perf/init/mysql:/docker-entrypoint-initdb.d:ro \
    percona/percona-server:8.0 --max-connections=2000
  run --name postgres -e POSTGRES_PASSWORD="$DB_PASSWORD" -v /root/perf/init/pg:/docker-entrypoint-initdb.d:ro \
    postgres:16 -c shared_preload_libraries=pg_stat_statements -c pg_stat_statements.track=all \
    -c pg_stat_statements.max=10000 -c max_connections=2000
  run --name mongo percona/percona-server-mongodb:7.0 --profile 2 --slowms 0 --wiredTigerCacheSizeGB 1
  run --name load-mysql -e DB_PASSWORD="$DB_PASSWORD" -v $W:/w:ro --entrypoint bash percona/percona-server:8.0 /w/mysql.sh
  run --name load-pg -e DB_PASSWORD="$DB_PASSWORD" -v $W:/w:ro --entrypoint bash postgres:16 /w/pg.sh
  run --name load-mongo -v $W:/w:ro --entrypoint mongosh percona/percona-server-mongodb:7.0 --quiet --host mongo /w/mongo.js
}

client_run() { # name node db
  docker run -d --name "$1" --hostname "$2" --network perf --restart unless-stopped --env-file run.env \
    --log-opt max-size=10m --log-opt max-file=2 \
    -e NODE_NAME="$2" -e DB="$3" -v "$1:/usr/local/percona/pmm/config" \
    -v /root/perf/clients/entrypoint.sh:/perf-entrypoint.sh:ro --entrypoint /bin/sh \
    "$CLIENT_IMAGE" /perf-entrypoint.sh >/dev/null
}

cmd_start() {
  local first=$1 count=$2 i db
  db_up
  docker pull -q "$CLIENT_IMAGE" >/dev/null
  : >containers.tsv
  for i in $(seq "$first" $((first + count - 1))); do
    case $((i % 3)) in 1) db=mysql ;; 2) db=postgresql ;; 0) db=mongodb ;; esac
    printf '%s\t%s\t%s\n' "$(printf 'pc%03d' "$i")" "$(printf 'pc-%03d' "$i")" "$db" >>containers.tsv
  done
  # Staggered, so the server sees a ramp rather than every agent registering at once.
  while IFS=$'\t' read -r name node db; do client_run "$name" "$node" "$db"; sleep 1; done <containers.tsv
  echo "$count clients started on $CLIENT_IMAGE"
}

cmd_upgrade() {
  docker pull -q "$CLIENT_IMAGE" >/dev/null
  while IFS=$'\t' read -r name node db; do
    docker rm -f "$name" >/dev/null; client_run "$name" "$node" "$db"; sleep 1
  done <containers.tsv
  echo "$(wc -l <containers.tsv) clients recreated on $CLIENT_IMAGE"
}

case ${1:-} in
  start) cmd_start "$2" "$3" ;;
  upgrade) cmd_upgrade ;;
  *) echo "usage: load.sh start <first> <count> | upgrade" >&2; exit 2 ;;
esac
