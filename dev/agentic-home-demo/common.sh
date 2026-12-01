#!/usr/bin/env bash
# Shared helpers for the agentic Home demo scripts. Source it, do not run it.

PMM_URL="${PMM_URL:-https://localhost}"
PMM_USER="${PMM_USER:-admin}"
PMM_PASSWORD="${PMM_PASSWORD:-admin}"

# Throwaway demo database credentials, fixed on purpose.
MYSQL_ROOT_PASSWORD="demo-root"
PG_PASSWORD="demo-pg"

MYSQL_SOURCE="mysql-prod-source"
# shellcheck disable=SC2034
MYSQL_REPLICA="mysql-prod-01"
PG_CONTAINER="pg-orders-02"

# pmm_api METHOD PATH [JSON_BODY]
# Calls PMM as the demo user; the credentials never appear on a command line.
pmm_api() {
  local method="$1" path="$2" body="${3:-}"
  local args=(-sk -X "$method" -K <(printf 'user = "%s:%s"\n' "$PMM_USER" "$PMM_PASSWORD"))
  if [[ -n "$body" ]]; then
    args+=(-H 'Content-Type: application/json' -d "$body")
  fi
  curl "${args[@]}" "${PMM_URL}${path}"
}

# pmm_api_status METHOD PATH [JSON_BODY]
# Same, but prints only the HTTP status code.
pmm_api_status() {
  local method="$1" path="$2" body="${3:-}"
  local args=(-sk -o /dev/null -w '%{http_code}' -X "$method" -K <(printf 'user = "%s:%s"\n' "$PMM_USER" "$PMM_PASSWORD"))
  if [[ -n "$body" ]]; then
    args+=(-H 'Content-Type: application/json' -d "$body")
  fi
  curl "${args[@]}" "${PMM_URL}${path}"
}

# mysql_exec CONTAINER SQL
mysql_exec() {
  docker exec -e "MYSQL_PWD=${MYSQL_ROOT_PASSWORD}" "$1" mysql -uroot -N -B -e "$2"
}

# pg_exec SQL
pg_exec() {
  docker exec -e "PGPASSWORD=${PG_PASSWORD}" "$PG_CONTAINER" psql -U postgres -d orders -At -c "$1"
}

# orders_index_count prints 1 when the index the load relies on exists, 0 otherwise.
orders_index_count() {
  mysql_exec "$MYSQL_SOURCE" "SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = 'shop' AND table_name = 'orders' AND index_name = 'idx_orders_customer'"
}

# create_orders_index restores the index the load relies on.
create_orders_index() {
  if [[ "$(orders_index_count)" == "0" ]]; then
    echo "Recreating index idx_orders_customer on shop.orders"
    mysql_exec "$MYSQL_SOURCE" "ALTER TABLE shop.orders ADD KEY idx_orders_customer (customer_id)"
  else
    echo "Index idx_orders_customer already present"
  fi
}

# close_held_pg_connections terminates the connections stage.sh holds open.
close_held_pg_connections() {
  echo "Closing held PostgreSQL connections"
  pg_exec "SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE application_name = 'demo-hold'" >/dev/null
}
