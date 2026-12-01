#!/usr/bin/env bash
# Brings up the demo databases and registers them in PMM. Run it once, after
# `make env-up`. Safe to re-run.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${HERE}/common.sh"

start_databases() {
  echo "Starting the demo databases and load"
  docker compose -f "${HERE}/docker-compose.yml" up -d --wait mysql-prod-source mysql-prod-01 pg-orders-02
  docker compose -f "${HERE}/docker-compose.yml" up -d
}

connect_pmm_server() {
  echo "Attaching the pmm-server container to the pmm-demo network"
  docker network connect pmm-demo pmm-server 2>/dev/null || true
}

start_replication() {
  local configured
  configured=$(mysql_exec "$MYSQL_REPLICA" "SELECT COUNT(*) FROM performance_schema.replication_connection_configuration")
  if [[ "$configured" != "0" ]]; then
    echo "Replication already configured on ${MYSQL_REPLICA}"
    return
  fi
  echo "Pointing ${MYSQL_REPLICA} at ${MYSQL_SOURCE}"
  mysql_exec "$MYSQL_REPLICA" "CHANGE REPLICATION SOURCE TO SOURCE_HOST='${MYSQL_SOURCE}', SOURCE_USER='repl', SOURCE_PASSWORD='demo-repl', SOURCE_AUTO_POSITION=1, GET_SOURCE_PUBLIC_KEY=1; START REPLICA"
}

# pmm_admin_add_if_missing SERVICE_NAME ARGS...
pmm_admin_add_if_missing() {
  local name="$1"
  shift
  if docker exec pmm-server pmm-admin list | grep -q "[[:space:]]${name}[[:space:]]"; then
    echo "${name} already registered in PMM"
    return
  fi
  echo "Registering ${name} in PMM"
  docker exec pmm-server pmm-admin add "$@" --service-name="$name"
}

register_services() {
  pmm_admin_add_if_missing "$MYSQL_REPLICA" mysql \
    --username=pmm --password=demo-pmm --host="$MYSQL_REPLICA" --port=3306 --query-source=perfschema
  pmm_admin_add_if_missing mysql-prod-source mysql \
    --username=pmm --password=demo-pmm --host="$MYSQL_SOURCE" --port=3306 --query-source=perfschema
  pmm_admin_add_if_missing "$PG_CONTAINER" postgresql \
    --username=postgres --password="$PG_PASSWORD" --host="$PG_CONTAINER" --port=5432 \
    --database=orders --query-source=pgstatements
}

start_databases
connect_pmm_server
start_replication
register_services
echo "Done. Let the load run for at least 20 minutes before running stage.sh."
