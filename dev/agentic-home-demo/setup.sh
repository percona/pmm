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

# The image's pmm-managed boots first on a new volume and stores these credentials in a format the branch build cannot read.
repair_pmm_postgresql() {
  local service_id agents type agent_id status
  service_id=$(pmm_api GET /v1/inventory/services | python3 -c '
import json, sys
for items in json.load(sys.stdin).values():
    for s in items:
        if s.get("service_name") == "pmm-server-postgresql":
            print(s["service_id"])
            sys.exit()
')
  if [[ -z "$service_id" ]]; then
    echo "pmm-server-postgresql not found in PMM; nothing to repair"
    return
  fi
  agents=$(pmm_api GET "/v1/inventory/agents?service_id=${service_id}" | python3 -c '
import json, sys
for kind, items in json.load(sys.stdin).items():
    if kind in ("postgres_exporter", "qan_postgresql_pgstatements_agent"):
        for a in items:
            print(kind, a["agent_id"])
')
  while read -r type agent_id; do
    [[ -n "$type" ]] || continue
    status=$(pmm_api_status PUT "/v1/inventory/agents/${agent_id}" \
      "{\"${type}\": {\"username\": \"pmm-managed\", \"password\": \"pmm-managed\"}}")
    if [[ "$status" != "200" ]]; then
      echo "Re-storing the credentials of ${type} ${agent_id} failed: HTTP ${status}" >&2
      return 1
    fi
    echo "Re-stored the credentials of ${type} ${agent_id}"
  done <<<"$agents"
}

# The image's pmm-managed, built from main, migrates a new volume first, past this branch's
# migration 130, so the table of pinned and shared answers is created here when it is missing.
repair_home_views() {
  local present
  present=$(docker exec pmm-server psql -U pmm-managed -d pmm-managed -At -c "SELECT to_regclass('home_views') IS NOT NULL")
  if [[ "$present" == "t" ]]; then
    echo "Table home_views already present"
    return
  fi
  echo "Creating table home_views, which this branch's migration 130 would have created"
  docker exec -i pmm-server psql -U pmm-managed -d pmm-managed -v ON_ERROR_STOP=1 -q <<'SQL'
CREATE TABLE home_views (
  id VARCHAR NOT NULL,
  user_id INTEGER NOT NULL,
  user_login VARCHAR NOT NULL,
  kind VARCHAR NOT NULL,
  title VARCHAR NOT NULL,
  spec JSONB NOT NULL,
  range_from TIMESTAMP,
  range_to TIMESTAMP,
  position INTEGER,
  created_at TIMESTAMP NOT NULL,
  updated_at TIMESTAMP NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX home_views_user_kind_idx ON home_views (user_id, kind);
SQL
}

start_databases
connect_pmm_server
start_replication
register_services
repair_pmm_postgresql
repair_home_views
echo "Done. Let the load run for at least 20 minutes before running stage.sh."
