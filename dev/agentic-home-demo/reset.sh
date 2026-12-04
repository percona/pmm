#!/usr/bin/env bash
# Restores the demo state between takes and stages the problems again.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${HERE}/common.sh"

reset_home() {
  local ids id status
  ids=$(pmm_api GET /v1/home/views | python3 -c '
import json, sys
views = json.load(sys.stdin)["views"]
if not isinstance(views, list):
    sys.exit(1)
for v in views:
    print(v["id"])
') || {
    echo "Could not list the pinned answers; is PMM up and are PMM_USER/PMM_PASSWORD right?" >&2
    exit 1
  }
  echo "Deleting the pinned answers of ${PMM_USER}"
  for id in $ids; do
    status=$(pmm_api_status DELETE "/v1/home/views/${id}")
    echo "  ${id}: HTTP ${status}"
  done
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
