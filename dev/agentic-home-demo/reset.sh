#!/usr/bin/env bash
# Restores the demo state between takes and stages the problems again.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${HERE}/common.sh"

reset_home() {
  local user_id status
  user_id=$(pmm_api GET /graph/api/user | sed -n 's/^{"id":\([0-9]*\),.*/\1/p')
  if [[ -z "$user_id" ]]; then
    echo "Could not read the Grafana user id; is PMM up and are PMM_USER/PMM_PASSWORD right?" >&2
    exit 1
  fi
  echo "Deleting the personal Home dashboard pmm-home-u${user_id}"
  status=$(pmm_api_status DELETE "/graph/api/dashboards/uid/pmm-home-u${user_id}")
  echo "  HTTP ${status} (404 means it was already gone)"
  echo "Recreating the personal Home"
  status=$(pmm_api_status POST /v1/home/ensure '{}')
  echo "  HTTP ${status}"
}

restart_replica_sql_thread() {
  echo "Starting the SQL thread on ${MYSQL_REPLICA}"
  mysql_exec "$MYSQL_REPLICA" "START REPLICA SQL_THREAD"
}

reset_home
create_orders_index
restart_replica_sql_thread
close_held_pg_connections
"${HERE}/stage.sh"
