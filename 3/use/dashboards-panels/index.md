> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Dashboards overview

Dashboards are a compilation of visualizations, including charts and metrics, that enable you to view performance metrics from node to single query for multiple databases in a centralized location.

A dashboard is a group of one or more panels organized and arranged into rows. Panels refer to individual components or visual elements that display specific data or visualizations within the dashboard’s layout. These panels are the building blocks that collectively form a dashboard, providing a means to present and visualize data in various formats. Dashboards are grouped into folders. You can customize these by renaming them or creating new ones.

Dashboards provide insightful and actionable data, enabling you to gain an overview of your system status quickly. These dashboards enable you to drill down into specific time frames, apply filters, and analyze data trends for troubleshooting and performance optimization. Customizable dashboards and real-time alerting facilitate seamless monitoring of database performance.

## Available dashboards

Performance Monitoring and Management (PMM) offers a range of dashboards you can access. Some of these dashboards are as follows:

**Insight**

| Dashboard                                                                                                                                                         | Description                                                           |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| [Advanced Data Exploration](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-advanced-data-exploration.md)             | Explore and analyze metrics with custom queries                       |
| [Home Dashboard](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-home.md)                                             | Overview of monitored environments and quick access to key dashboards |
| [Prometheus Exporter Status](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-prometheus-exporter-status.md)           | Monitor exporter health and availability                              |
| [Prometheus Exporters Overview](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-prometheus-exporters-overview.md)     | Resource usage (CPU, memory) across all exporters                     |
| [VictoriaMetrics](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-victoriametrics.md)                                 | VictoriaMetrics performance and storage metrics                       |
| [VictoriaMetrics Agents Overview](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-victoriametrics-agents-overview.md) | VictoriaMetrics agents status and data collection                     |

**PMM**

| Dashboard                                                                                                                           | Description                                   |
| ----------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------- |
| [PMM Inventory](https://docs.percona.com/percona-monitoring-and-management/3/use/dashboard-inventory.md)                            | Manage monitored services, nodes, and agents  |
| [Environment Overview](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-env-overview.md) | High-level view of all monitored environments |
| [Environment Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-env-overview.md)  | Aggregated metrics across environments        |

**OS**

| Dashboard                                                                                                                                           | Description                                             |
| --------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------- |
| [CPU Utilization Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-cpu-utilization-details.md)   | CPU usage, load averages, and core utilization          |
| [Disk Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-disk-details.md)                         | Disk I/O, latency, and space utilization                |
| [Network Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-network-details.md)                   | Network traffic, errors, and interface statistics       |
| [Memory Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-memory-details.md)                     | Memory usage, swap, and caching                         |
| [Node Temperature Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-node-temperature-details.md) | Hardware temperature monitoring                         |
| [Nodes Compare](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-nodes-compare.md)                       | Side-by-side comparison of multiple nodes               |
| [Nodes Overview](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-nodes-overview.md)                     | Summary view of all monitored nodes                     |
| [Node Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-node-summary.md)                         | System information and resource usage for a single node |
| [NUMA Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-numa-details.md)                         | NUMA node memory allocation and performance             |
| [Processes Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-processes-details.md)               | Process-level CPU, memory, and I/O metrics              |

**MySQL**

| Dashboard                                                                                                                                                                       | Description                                              |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| [MySQL Amazon Aurora Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-amazon-aurora-details.md)                       | Aurora-specific metrics and replication                  |
| [MySQL Command/Handler Counters Compare](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-command-handler-counters-compare.md) | Compare command execution patterns across instances      |
| [MySQL InnoDB Compression Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-innodb-compression-details.md)             | InnoDB compression efficiency and performance            |
| [MySQL InnoDB Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-innodb-details.md)                                     | InnoDB storage engine metrics and buffer pool statistics |
| [MySQL MyISAM/Aria Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-myisam-aria-details.md)                           | MyISAM and Aria storage engine performance               |
| [MySQL MyRocks Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-myrocks-details.md)                                   | MyRocks storage engine metrics                           |
| [MySQL Instance Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-instance-summary.md)                                 | MySQL instance health and performance overview           |
| [MySQL Instances Compare](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-instances-compare.md)                               | Compare metrics across multiple MySQL instances          |
| [MySQL Instances Overview](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-instances-overview.md)                             | Summary of all monitored MySQL instances                 |
| [MySQL Wait Event Analyses Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-wait-event-analyses-details.md)           | Identify and analyze wait events and bottlenecks         |
| [MySQL Performance Schema Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-performance-schema-details.md)             | Performance Schema instrumentation and metrics           |
| [MySQL Query Response Time Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-query-response-time-details.md)           | Query response time distribution analysis                |
| [MySQL Replication Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-replication-summary.md)                           | Replication status, lag, and topology                    |
| [MySQL Group Replication Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-group-replication-summary.md)               | Group replication health and performance                 |
| [MySQL Table Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-table-details.md)                                       | Table-level statistics and performance                   |
| [MySQL User Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mysql-user-details.md)                                         | User connection and activity monitoring                  |

**MongoDB**

| Dashboard                                                                                                                                                 | Description                                                   |
| --------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| [MongoDB Collection Overview](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-collection_overview.md) | Collection-level statistics                                   |
| [MongoDB Oplog Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-oplog-details.md)             | Oplog operations and replication                              |
| [MongoDB ClusterSync Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-clustersync-details.md) | Percona ClusterSync for MongoDB lag, throughput, and HA roles |
| [MongoDB Cluster Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-cluster-summary.md)         | Sharded cluster health and performance overview               |
| [MongoDB Instance Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-instance-summary.md)       | MongoDB instance metrics and operations                       |
| [MongoDB Instances Compare](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-instances-compare.md)     | Compare metrics across MongoDB instances                      |
| [MongoDB ReplSet Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-replset-summary.md)         | Replica set health, lag, and member status                    |
| [MongoDB InMemory Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-inmemory-details.md)       | InMemory storage engine performance                           |
| [MongoDB MMAPv1 Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-mmapv1-details.md)           | MMAPv1 storage engine metrics                                 |
| [MongoDB WiredTiger Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-mongodb-wiredtiger-details.md)   | WiredTiger storage engine performance and caching             |

**PostgreSQL**

| Dashboard                                                                                                                                                     | Description                                     |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| [PostgreSQL Instances Overview](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-postgresql-instances-overview.md) | High-level overview of all PostgreSQL instances |
| [PostgreSQL Instance Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-postgresql-instance-summary.md)     | PostgreSQL instance health and performance      |
| [PostgreSQL Instances Compare](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-postgresql-instances-compare.md)   | Compare metrics across PostgreSQL instances     |

**Valkey/Redis**

| Dashboard                                                                                                                                                   | Description                                          |
| ----------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- |
| [Valkey/Redis Overview](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-overview.md)               | Deployment health and performance summary            |
| [Valkey/Redis Clients](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-clients.md)                 | Client connections and blocked clients               |
| [Valkey/Redis Cluster Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-cluster-details.md) | Cluster topology and replication offsets             |
| [Valkey/Redis Command Details](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-command-detail.md)  | Command throughput and latency patterns              |
| [Valkey/Redis Load](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-load.md)                       | Workload distribution and I/O threading              |
| [Valkey/Redis Memory](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-memory.md)                   | Memory usage and eviction patterns                   |
| [Valkey/Redis Network](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-network.md)                 | Network bandwidth and traffic patterns               |
| [Valkey/Redis Persistence](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-persistence-details.md) | RDB and AOF operations                               |
| [Valkey/Redis Replication](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-replication.md)         | Replication lag and synchronization status           |
| [Valkey/Redis Slowlog](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-valkey-redis-slowlog.md)                 | Slow command identification and bottleneck detection |

**ProxySQL**

| Dashboard                                                                                                                                             | Description                                                 |
| ----------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| [ProxySQL Instance Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-proxysql-instance-summary.md) | ProxySQL performance, connection pooling, and query routing |

**HA**

| Dashboard                                                                                                                                               | Description                                          |
| ------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------- |
| [PXC/Galera Node Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-pxc-galera-node-summary.md)       | Individual node health in PXC/Galera clusters        |
| [PXC/Galera Cluster Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-pxc-galera-cluster-summary.md) | Cluster-wide health and replication flow             |
| [PXC/Galera Nodes Compare](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-pxc-galera-nodes-compare.md)     | Compare metrics across PXC/Galera nodes              |
| [HAProxy Instance Summary](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-haproxy-instance-summary.md)     | HAProxy load balancer performance and backend health |
