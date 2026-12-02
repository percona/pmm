#!/usr/bin/env bash
# Stages the problems the Home shows: a stopped replica, PostgreSQL near
# max_connections, a QAN regression, a failing Advisor and, optionally, an
# alert. Idempotent. Run it once the load has been running for 20+ minutes.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${HERE}/common.sh"

ADVISOR_CHECK="mysql_test_database"
ALERT_FOLDER_UID="pmm-demo-alerts"
ALERT_NAME="Demo: MySQL replication SQL thread"
# Share of max_connections to hold; the template alerts above 80%.
PG_HOLD_PERCENT=90

stop_replica_sql_thread() {
  echo "Stopping the SQL thread on ${MYSQL_REPLICA}"
  mysql_exec "$MYSQL_REPLICA" "STOP REPLICA SQL_THREAD"
}

hold_pg_connections() {
  local max others held want i
  max=$(pg_exec "SHOW max_connections")
  others=$(pg_exec "SELECT count(*) FROM pg_stat_activity WHERE datname = 'orders' AND application_name <> 'demo-hold'")
  held=$(pg_exec "SELECT count(*) FROM pg_stat_activity WHERE application_name = 'demo-hold'")
  want=$(( (max * PG_HOLD_PERCENT + 99) / 100 - others - held ))
  if (( want <= 0 )); then
    echo "PostgreSQL already at or above ${PG_HOLD_PERCENT}% of max_connections (${max})"
    return
  fi
  echo "Holding ${want} more PostgreSQL connections (max_connections=${max}, others=${others}, held=${held})"
  for ((i = 0; i < want; i++)); do
    docker exec -d -e "PGPASSWORD=${PG_PASSWORD}" -e PGAPPNAME=demo-hold "$PG_CONTAINER" \
      psql -U postgres -d orders -c "SELECT pg_sleep(86400)"
  done
}

drop_orders_index() {
  if [[ "$(orders_index_count)" == "0" ]]; then
    echo "Index idx_orders_customer already dropped"
    return
  fi
  echo "Dropping index idx_orders_customer on shop.orders (lookups by customer_id now scan the table)"
  mysql_exec "$MYSQL_SOURCE" "ALTER TABLE shop.orders DROP KEY idx_orders_customer"
}

# The mysql_test_database Advisor fails on any database named test or test_%.
fail_advisor() {
  local status
  echo "Creating database test_demo on ${MYSQL_REPLICA} for the ${ADVISOR_CHECK} Advisor"
  mysql_exec "$MYSQL_REPLICA" "SET sql_log_bin = 0; CREATE DATABASE IF NOT EXISTS test_demo"
  echo "Starting the ${ADVISOR_CHECK} check"
  status=$(pmm_api_status POST /v1/advisors/checks:start "{\"names\": [\"${ADVISOR_CHECK}\"]}")
  echo "  HTTP ${status} (a 4xx here usually means a run is already in progress)"
}

# Prints yes or no; fails unless the response is a JSON list of rules.
alert_rule_exists() {
  local body
  body=$(pmm_api GET /graph/api/v1/provisioning/alert-rules) || return 1
  printf '%s' "$body" | ALERT_NAME="$ALERT_NAME" ALERT_FOLDER_UID="$ALERT_FOLDER_UID" python3 -c '
import json, os, sys
try:
    rules = json.load(sys.stdin)
except ValueError:
    sys.exit(1)
if not isinstance(rules, list):
    sys.exit(1)
found = any(
    isinstance(r, dict)
    and r.get("title") == os.environ["ALERT_NAME"]
    and r.get("folderUID") == os.environ["ALERT_FOLDER_UID"]
    for r in rules
)
print("yes" if found else "no")
'
}

create_alert_rule() {
  local status exists
  echo "Creating alert rule from pmm_mysql_replication_sql_running"
  status=$(pmm_api_status GET "/graph/api/folders/${ALERT_FOLDER_UID}")
  if [[ "$status" == "200" ]]; then
    echo "  folder ${ALERT_FOLDER_UID} already exists"
  else
    status=$(pmm_api_status POST /graph/api/folders "{\"uid\": \"${ALERT_FOLDER_UID}\", \"title\": \"Demo\"}")
    if [[ "$status" != "200" ]]; then
      echo "  creating folder ${ALERT_FOLDER_UID} failed: HTTP ${status}" >&2
      return 1
    fi
    echo "  folder ${ALERT_FOLDER_UID} created"
  fi
  exists=$(alert_rule_exists) || {
    echo "  listing alert rules failed or returned something unexpected; not creating '${ALERT_NAME}'" >&2
    return 1
  }
  if [[ "$exists" == "yes" ]]; then
    echo "  rule '${ALERT_NAME}' already exists"
    return
  fi
  status=$(pmm_api_status POST /v1/alerting/rules "{
    \"template_name\": \"pmm_mysql_replication_sql_running\",
    \"name\": \"${ALERT_NAME}\",
    \"group\": \"demo\",
    \"folder_uid\": \"${ALERT_FOLDER_UID}\",
    \"params\": [],
    \"for\": \"60s\",
    \"interval\": \"60s\",
    \"severity\": \"SEVERITY_CRITICAL\"
  }")
  if [[ "$status" != "200" ]]; then
    echo "  creating rule '${ALERT_NAME}' failed: HTTP ${status}" >&2
    return 1
  fi
  echo "  rule '${ALERT_NAME}' created"
}

stop_replica_sql_thread
hold_pg_connections
drop_orders_index
fail_advisor
create_alert_rule
echo "Staged. GET /v1/home/problems should list all four within about 5 minutes."
