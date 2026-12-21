# PostgreSQL Instance Summary

This dashboard shows a detailed overview of a single PostgreSQL instance, monitor its performance metrics, and dive deep into query activity.

This is essential for database administrators who need to troubleshoot specific PostgreSQL services, analyze query performance, investigate connection issues, or monitor database activity patterns. 

Start here when you need to focus on one specific PostgreSQL instance, investigate slow queries, check connection usage, or analyze database-specific performance trends.

![PMM_PostgreSQL_Instance_Summary](../../images/PMM_PostgreSQL_Instance_Summary.png)

## Service
Shows essential information about your PostgreSQL instance including service name, version, uptime in days, and the server hostname. The server name is clickable to navigate to detailed node monitoring. This gives you quick access to basic instance identification and health information.

## Connections
Shows current connection counts with total open connections and currently active connections highlighted. Monitor this to ensure you're not approaching connection limits. High connection counts may indicate connection pooling issues or application problems.

## Slow Queries
Shows the count of queries that exceeded your configured slow query threshold over the selected time range. Focus on reducing this number, considering that high slow query counts indicate performance problems that need query optimization or indexing improvements.

## Connections Overview
Shows connection trends over time broken down by connection state (active, idle, etc.) with a total connections line. Watch for spikes in total connections or unusual patterns. Sudden increases may indicate application issues or connection leaks.

## Connections per Database
Shows the distribution of connections across different databases in your PostgreSQL instance as a donut chart. 

Use this to identify which databases consume the most connections. Uneven distribution may indicate workload imbalances or specific database issues.

## QPS (Queries Per Second)
Shows the top 5 databases by transaction commit rate, indicating query throughput. Monitor this to understand your workload patterns. Consistent QPS indicates steady performance while spikes may require investigation.

## Number of Locks
Shows current lock counts by lock type and database over time. Watch for lock spikes or sustained high lock counts as these can indicate lock contention issues, long-running transactions, or deadlock situations that need attention.

## Tuples
Shows tuple operation rates (fetched, returned, inserted, updated, deleted) as horizontal bar gauges. Use this to understand your database activity patterns. High fetch-to-return ratios may indicate inefficient queries reading more data than needed.

## Queries
Shows a detailed table of recent queries with execution times, sorted by performance. Focus optimization efforts on queries with the highest execution times. This table helps you identify specific slow queries that need indexing or rewriting for better performance.

## Top 10 Biggest Databases
Shows the ten databases that use the most disk space on the instance. PMM measures the sizes for this table at the low [metrics resolution](../../configure-pmm/metrics_res.md), because measuring every database is expensive on an instance with many databases.

Starting with PMM 3.13.0, the table doesn't include `template0`, `template1`, or the `rdsadmin`, `cloudsqladmin` and `azure_maintenance` databases that cloud providers use for administration. For a service that an older PMM Client monitors, the table keeps showing them until you upgrade that PMM Client.

To use database sizes in your own dashboards and alerts, query the `pg_custom_database_size_custom_bytes` metric.

## Service Summary
Shows the [`pt-pg-summary`](https://docs.percona.com/percona-toolkit/pt-pg-summary.html) report for the selected PostgreSQL service. This panel needs the [Editor or Admin role](../../admin/roles/index.md) and shows **Access denied** to Viewers.
