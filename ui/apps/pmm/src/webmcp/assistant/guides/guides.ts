export const GUIDE_TOPICS = [
  'slow_query',
  'replication_lag',
  'connections',
  'locks',
  'memory',
  'disk',
] as const;
export type GuideTopic = (typeof GUIDE_TOPICS)[number];

// Each names PMM's own tools, metrics and alert thresholds, and stays short: the model reads it in the middle of an answer.
export const GUIDES: Record<GuideTopic, string> = {
  slow_query: `1. With a queryid, go to step 3. Otherwise pmm_problems for the service: source query lists what got slower in the last 15 minutes.
2. pmm_top_queries by service_id, order_by load, limit 5, with columns: MySQL rows_examined, rows_sent, no_index_used, tmp_disk_tables; PostgreSQL shared_blks_read, temp_blks_written, rows_sent; MongoDB docs_examined, docs_returned.
3. pmm_query_detail now and for the same hour a day before: more calls, or slower calls?
4. pmm_get_explain, then pmm_get_schema with info_types all. PostgreSQL has plans only with pg_stat_monitor and pgsm_enable_query_plan=on; without one, say so and use the numbers.
Conclude:
- Over 100 rows or documents examined per one sent (except to count or sum), and a scan in the plan (type ALL, Seq Scan, COLLSCAN): an index is missing, or the filter can't use one (a function or a cast on the column).
- An index exists and isn't used: old statistics, or most rows match.
- tmp_disk_tables or temp_blks_written: a sort or a join that doesn't fit in memory.
- Same plan and rows, higher latency: the server is busy, so load the guide memory, disk or locks.
Draw: the query block, and top_queries if no query was named.
Recommend: the exact index statement (MySQL: ALTER TABLE t ADD INDEX i (c), ALGORITHM=INPLACE, LOCK=NONE; PostgreSQL: CREATE INDEX CONCURRENTLY i ON t (c)) or the rewritten query. An index costs disk and slows writes: check the existing ones for one to extend first.`,

  replication_lag: `1. pmm_service_health of the replica: replication_lag in seconds. no_data on MySQL means that it is no replica or that its SQL thread stopped. A PostgreSQL primary shows 0.
2. pmm_query_metrics over the last hours, for one service_name:
- MySQL: mysql_slave_status_seconds_behind_source (_master before 8.4), mysql_slave_status_replica_io_running and mysql_slave_status_replica_sql_running (slave_ instead of replica_ before 8.4; 1 is running), mysql_slave_status_sql_delay (a delay set on purpose), mysql_slave_status_relay_log_space.
- PostgreSQL: pg_replication_is_replica, pg_replication_lag_seconds; on the primary pg_replication_slots_active (0 is a slot that keeps WAL for nobody and fills the disk).
- MongoDB: mongodb_mongod_replset_member_replication_lag{state="SECONDARY"} by name; oplog window in hours: (mongodb_mongod_replset_oplog_head_timestamp - mongodb_mongod_replset_oplog_tail_timestamp) / 3600.
3. Writes when the lag started: pmm_top_queries of the primary, order_by rows_affected on MySQL, wal_bytes on PostgreSQL.
Conclude:
- A thread is stopped: replication is broken, not slow. PMM has no error text; ask for SHOW REPLICA STATUS.
- Relay log space grows with the lag: the replica applies too slowly (one big transaction, few workers, slow disk). If it doesn't: the source or the network.
- MongoDB: PMM's alert templates fire at 600 s of lag and under 24 h of oplog; lag near the window means a full resync.
Draw: timeseries of the lag. Recommend: smaller transactions, more parallel workers (replica_parallel_workers), or a faster disk.`,

  connections: `1. pmm_service_health: threads_connected and max_connections, or connections; threads_running on MySQL.
2. pmm_query_metrics over the last hours, for one service_name:
- MySQL: mysql_global_status_threads_connected / on (service_name) mysql_global_variables_max_connections; mysql_global_status_max_used_connections (since the restart); increase(mysql_global_status_connection_errors_total{error="max_connections"}[1h]): clients refused.
- PostgreSQL: sum by (state) (pg_stat_activity_count) against pg_settings_max_connections; pg_stat_activity_max_tx_duration{state="idle in transaction"} in seconds.
- MongoDB: mongodb_connections by state: current, available, active.
3. Who uses them: pmm_client_connections (MySQL, PostgreSQL; now). total_connections on MySQL names who opened many since the restart; a monitoring user's is high normally. If refused or empty: pmm_top_queries by username. PostgreSQL history: sum by (usename) (pg_stat_activity_count).
Conclude:
- PMM's alert templates fire at 80% of the maximum. Refused clients are an outage, whatever the average.
- Many connected and few running: idle clients or pools that are too large.
- Many running, and slower queries: work piles up behind slow queries or locks; load the guide slow_query or locks.
- idle in transaction for minutes: the application doesn't commit; it holds locks and stops vacuum.
Draw: timeseries of connections with the maximum as threshold.
Recommend: a smaller pool or a pooler (ProxySQL, PgBouncer) before a higher max_connections, which costs memory per session and needs a restart on PostgreSQL. For idle in transaction: idle_in_transaction_session_timeout.`,

  locks: `1. pmm_query_metrics over the last hours, for one service_name:
- MySQL: rate(mysql_global_status_innodb_row_lock_time[5m]) / 1000 is the average number of sessions that wait for a row lock; increase(mysql_info_schema_innodb_metrics_lock_lock_deadlocks_total[1h]); increase(mysql_info_schema_innodb_metrics_lock_lock_timeouts_total[1h]).
- PostgreSQL: sum by (mode) (pg_locks_count): accessexclusivelock blocks every reader; sum by (datname) (increase(pg_stat_database_deadlocks[1h])); max by (state) (pg_stat_activity_max_tx_duration) in seconds.
- MongoDB: mongodb_mongod_global_lock_current_queue by type (reader, writer); mongodb_mongod_wiredtiger_concurrent_transactions_available_tickets by txn_rw: PMM's alert templates fire under 50.
2. Queries that wait: pmm_top_queries, order_by lock_time on MySQL; order_by avg_query_time on the others, for writes.
3. pmm_get_schema of their tables, info_types indexes: an UPDATE or DELETE without an index locks every row it reads.
Conclude: waits that start with one long transaction are its fault, not that of the queries that wait. Deadlocks now and then are normal; the application must retry. A steady rate means that it takes locks in different orders.
PMM doesn't record who blocks whom. If it happens now, give the user the query: MySQL SELECT * FROM sys.innodb_lock_waits; PostgreSQL SELECT pid, pg_blocking_pids(pid), state, query FROM pg_stat_activity WHERE cardinality(pg_blocking_pids(pid)) > 0;
Draw: timeseries of the lock time or the deadlocks.
Recommend: shorter transactions, the missing index, DDL outside peak hours.`,

  memory: `1. pmm_service_health: memory_available (percent), buffer_pool_miss_ratio, cache_hit_ratio.
2. The memory limit, by node_name: node_memory_MemTotal_bytes. With node_type="container" in its labels it is the host's: the limit is container_spec_memory_limit_bytes, only with Kubernetes monitoring (0 or near 2^63 is none). Else PMM can't see it: say so, call the host's an upper bound, and give the command cat /sys/fs/cgroup/memory.max in the container. Steady swap-in, rate(node_vmstat_pswpin[5m]), means that memory is short.
3. For the service_name:
- MySQL: mysql_global_variables_innodb_buffer_pool_size, mysql_global_status_innodb_buffer_pool_bytes_data (how full), sum(mysql_info_schema_table_size{component!="data_free"}) (the data), mysql_global_variables_max_connections.
- PostgreSQL: pg_settings_shared_buffers_bytes, pg_settings_work_mem_bytes, pg_settings_max_connections, rate(pg_stat_database_temp_bytes[5m]).
- MongoDB: mongodb_mongod_wiredtiger_cache_bytes{type="total"}, mongodb_mongod_wiredtiger_cache_max_bytes.
Conclude:
- MySQL miss ratio over 1% with high disk reads: too small, or a query scans it out (guide slow_query). Not full, or larger than the data: more gains nothing.
- PostgreSQL temp bytes: work_mem is too small. MongoDB cache over 95%: too small.
Draw: timeseries of the available memory.
Recommend: name the limit, the current setting and a new value. Cache + memory per connection x max_connections + 20% must fit the limit.
- MySQL: SET PERSIST innodb_buffer_pool_size (8.0 and later), online.
- PostgreSQL: ALTER SYSTEM SET shared_buffers, 25% of the limit, and restart. work_mem is per sort.
- MongoDB: cacheSizeGB, by default 50% of the memory less 1 GB.`,

  disk: `1. pmm_service_health: min_space_available (percent), disk_read_latency and disk_write_latency (seconds). no_data: a remote service, whose disk PMM can't see.
2. Space, with the node_name from pmm_inventory: node_filesystem_avail_bytes{fstype!~"tmpfs|overlay|squashfs"} / node_filesystem_size_bytes by mountpoint; predict_linear(node_filesystem_avail_bytes[6h], 86400) < 0 is full within a day.
3. What takes it, for the service_name:
- MySQL: topk(5, sum by (schema, table) (mysql_info_schema_table_size)), sum(mysql_binlog_size_bytes).
- PostgreSQL: topk(5, pg_custom_database_size_custom_bytes), topk(5, pg_stat_user_tables_n_dead_tup), pg_replication_slots_active == 0 (keeps WAL).
- MongoDB: mongodb_dbstats_dataSize, mongodb_dbstats_indexSize by database; mongodb_dbstats_fsUsedSize / mongodb_dbstats_fsTotalSize: PMM's alert template fires at 85%.
4. Speed: rate(node_disk_io_time_seconds_total[5m]) by device (1 is busy all the time), rate(node_disk_io_time_weighted_seconds_total[5m]) is the queue. Queries that read most: pmm_top_queries order_by rows_examined on MySQL, shared_blks_read on PostgreSQL, docs_examined on MongoDB.
Conclude: latency over 0.02 s with a queue over 1 is a saturated disk. Busy with low latency is not.
Draw: bars of the largest tables or databases, or timeseries of the free space.
Recommend: for space, what to remove and how much it frees: old binary logs (binlog_expire_logs_seconds), an inactive slot, dead rows (VACUUM only makes them reusable). Never delete files by hand. For speed, the query that reads most.`,
};
