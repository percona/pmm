#!/usr/bin/env bash
# Continuous load on the source: lookups by customer_id (they use idx_orders_customer) and inserts.
set -u

while true; do
  mysql -h mysql-prod-source -uroot shop -e "
    SELECT COUNT(*), SUM(total) FROM orders WHERE customer_id = $((RANDOM % 5000));
    SELECT id, total FROM orders WHERE customer_id = $((RANDOM % 5000)) ORDER BY id DESC LIMIT 10;
    INSERT INTO orders (customer_id, total, note) VALUES ($((RANDOM % 5000)), $((RANDOM % 500)), 'load');
  " >/dev/null 2>&1 || sleep 2
  sleep 0.2
done
