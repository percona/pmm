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

# register_service SERVICE_NAME TYPE PARAMS_JSON
# Registers the service on the pmm-agent inside pmm-server through the API: that
# agent's pmm-admin has no PMM credentials of its own.
register_service() {
  local name="$1" type="$2" params="$3"
  if pmm_api GET /v1/inventory/services | grep -qE "\"service_name\": *\"${name}\""; then
    echo "${name} already registered in PMM"
    return
  fi
  echo "Registering ${name} in PMM"
  local response
  response=$(pmm_api POST /v1/management/services \
    "{\"${type}\": {\"pmm_agent_id\": \"pmm-server\", \"node_id\": \"pmm-server\", \"service_name\": \"${name}\", ${params}}}")
  if [[ "$response" != *'"service_id"'* ]]; then
    echo "Registering ${name} failed: ${response}" >&2
    return 1
  fi
}

register_services() {
  register_service "$MYSQL_REPLICA" mysql \
    "\"address\": \"${MYSQL_REPLICA}\", \"port\": 3306, \"username\": \"pmm\", \"password\": \"demo-pmm\", \"qan_mysql_perfschema\": true"
  register_service mysql-prod-source mysql \
    "\"address\": \"${MYSQL_SOURCE}\", \"port\": 3306, \"username\": \"pmm\", \"password\": \"demo-pmm\", \"qan_mysql_perfschema\": true"
  register_service "$PG_CONTAINER" postgresql \
    "\"address\": \"${PG_CONTAINER}\", \"port\": 5432, \"database\": \"orders\", \"username\": \"postgres\", \"password\": \"${PG_PASSWORD}\", \"qan_postgresql_pgstatements_agent\": true"
}

start_databases
connect_pmm_server
start_replication
register_services
echo "Done. Let the load run for at least 20 minutes before running stage.sh."
