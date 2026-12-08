# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

### Real-time Query Analytics (RTA) for MySQL

In addition to MongoDB, RTA now works with MySQL, Percona Server for MySQL and MariaDB services. You get the same live view of running queries, with pause, filters and CSV export, so you can see what's happening on your database while a problem is still going on.

For MySQL, RTA also shows:

- statements waiting for locks, the transactions holding those locks and how long they've been waiting, so you can end the transaction at the head of the chain
- inefficient queries, based on row counts and full table scans, while they're still running

RTA for MySQL needs PMM Client 3.12.0 or later on the database host, and you can also control it through the [Real-time Analytics API](https://percona-pmm.readme.io/reference/real-time-analytics). To get started, go to **Query Analytics > Real-time** and [start a session for a MySQL service](../use/qan/QAN-realtime-analytics-mysql.md#start-an-rta-session).

### Spot the hot shard in your MongoDB cluster

If you run a sharded MongoDB cluster, you can now see how the load is spread across your shards, and spot a shard that takes most of the traffic or is missing an index. Until now, the **MongoDB Sharded Cluster Summary** dashboard showed only the total operations on each shard, so you couldn't tell whether reads or writes caused the load, or whether a shard scanned far more documents than it returned.

Four new panels on the dashboard show the load on each shard: **Reads Per Shard** and **Writes Per Shard** show where the traffic goes, and **Documents Scanned Per Shard** and **Query Targeting Per Shard** help you tell a busy shard from one that's missing an index:

![The four per-shard panels: balanced reads, all writes on shard sh1, and shard sh2 scanning millions of documents per second with a query targeting value of about 370](../images/MongoDB_Cluster_Summary_per_shard.png)

To get started, [find your hot shards](../reference/dashboards/dashboard-mongodb-cluster-summary.md#operations-per-shard).

## 🔒 Security updates

- [PMM-15194](https://perconadev.atlassian.net/browse/PMM-15194): PMM now encrypts every credential it stores in a new format, including Valkey TLS certificates and keys and the S3 credentials of backup locations, which earlier versions stored unencrypted. Each credential is bound to the field it is stored in, so a value copied into another field doesn't decrypt. The first start after the upgrade re-encrypts the stored credentials with your existing key, and keeps the values it rewrites in a backup file. It also repairs credentials that key rotation corrupted before PMM 3.9.1, which the [PMM 3.9.1 release notes](3.9.1.md) asked you to re-add, using the previous key that the rotation left next to the key file. PMM Server no longer generates a new key when its key file is missing or doesn't match the stored credentials: it refuses to start instead. Back up the key file with your PMM data before you upgrade, because you can't downgrade afterward. In high availability mode, stop every PMM Server node before the upgrade, also with the PMM HA Helm chart. For details, see [Upgrade from PMM 3.11.0 or earlier](../admin/security/data_encryption.md#upgrade-from-pmm-3110-or-earlier).

## 📈 Improvements

- [PMM-15036](https://perconadev.atlassian.net/browse/PMM-15036): Added **Reads Per Shard**, **Writes Per Shard**, **Documents Scanned Per Shard** and **Query Targeting Per Shard** to the [MongoDB Sharded Cluster Summary](../reference/dashboards/dashboard-mongodb-cluster-summary.md) dashboard. **Operations Per Shard** now counts only `find`, `insert`, `update` and `delete` commands, so its values differ from earlier releases. The **Replica Set** filter is now named **Shard / Replica Set**.
- [PMM-15283](https://perconadev.atlassian.net/browse/PMM-15283): [Real-time Query Analytics](../use/qan/QAN-realtime-analytics-mysql.md) now works with MySQL, Percona Server for MySQL and MariaDB services, so you can see the statements running right now and find the transaction that's holding a lock they're waiting for. For MongoDB services, RTA now shows elapsed times under 10 seconds with millisecond precision, for example `1.500 s`, and the sessions list has a new **Technology** column.
- [PMM-15948](https://perconadev.atlassian.net/browse/PMM-15948): The **Apps** menu now lists the apps that are enabled in PMM Extensions, so a new app can appear in PMM without a PMM upgrade, and an app you disable in PMM Extensions leaves the menu. Opening a disabled app's page tells you that it's disabled. For details, see [Database management apps](../apps/index.md).

- [PMM-15530](https://perconadev.atlassian.net/browse/PMM-15530): Every tool on the [MCP endpoint](../api/mcp.md) now returns structured JSON next to its text. Most results link to the same data in PMM, and a result read over a time range names that window. Errors carry a code and say whether a retry can help. Long lists of services, variables and queries are paged with `limit` and `offset`. The new `pmm_catalog` tool lists the Query Analytics columns that `pmm_top_queries` accepts.
- [PMM-15529](https://perconadev.atlassian.net/browse/PMM-15529): On the [MCP endpoint](../api/mcp.md), `pmm_get_explain` and `pmm_get_schema` now work from a `query_ref` or from a `queryid` alone, and stay within your services. `pmm_query_detail` takes a `query_ref` too. A `query_ref` keeps the time window, so you can explain a query that you saw earlier. `pmm_get_schema` finds the tables of a MySQL query in a live plan. `pmm_query_detail` now reads only your services. `pmm_get_explain` no longer takes the `query` argument: for MongoDB, it explains the example that Query Analytics stored for the query. A `pmm_get_explain` call with `service_id` and `queryid` now searches only the last hour, unless it passes `period_from` and `period_to` or a `query_ref`. Before, such a call found MySQL and PostgreSQL queries of any age, and MongoDB queries of the last 24 hours. To explain an older query, pass `period_from` and `period_to` covering when it ran, or its `query_ref`. Live-inspection calls on one service (`pmm_get_schema`, and `pmm_get_explain` for MySQL and MongoDB) run one at a time per PMM Server replica, and a second call waits up to 10 seconds for the first.
- [PMM-15790](https://perconadev.atlassian.net/browse/PMM-15790): The [MCP endpoint](../api/mcp.md) now answers questions about your metrics. The new `pmm_query_metrics` tool runs a MetricsQL query, instant or over a range, and returns the largest series as points or summaries that fit in 16 KiB. The new `pmm_list_metrics` tool lists metric names, label names, label values and series. The new `pmm_service_health` tool reads the triage signals of one service and its node, taken from the PMM dashboards, and judges nothing. `pmm_catalog` with `kind=metrics` lists the metrics of MySQL, PostgreSQL, MongoDB and the node, each with its meaning, unit and a ready query. Queries are checked before they run: an expression reads at most 7 days and a selector matches at most 2,000 series, or the call fails with the reason. Metric calls are limited per caller and per PMM Server replica, and a call that is refused for its rate says in `retry_after` how long to wait. Label-based access control applies to every metrics tool. `pmm_top_queries` and `pmm_query_detail` now read a window of at most 30 days. For the limits, see [Metrics tools](../api/mcp.md#metrics-tools).

## ✅ Fixed issues

- [PMM-15773](https://perconadev.atlassian.net/browse/PMM-15773): Fixed an issue where a node could stop sending metrics when another `vmagent` process held the metrics queue of PMM Client. PMM Client now stops a `vmagent` that was left running from before it started. If another process takes the queue later, PMM Client logs which process holds it. PMM Server load no longer rises while a `vmagent` keeps failing to start.

- [PMM-15364](https://perconadev.atlassian.net/browse/PMM-15364): Fixed an issue where, on a PMM Server without internet access, the Home dashboard took up to a minute to load and PMM showed **Internal server error.** The Home dashboard now loads right away. The update check stops after 10 seconds, and PMM shows **Failed to check for PMM Server updates.** To skip the check in an air-gapped environment, turn off [Check for updates](../configure-pmm/advanced_settings.md#check-for-updates).
- [PMM-15919](https://perconadev.atlassian.net/browse/PMM-15919): Fixed the PMM UI becoming unavailable after upgrading from PMM 3.9.1 or earlier with your own Grafana database password in `GF_DATABASE_PASSWORD`, which the upgrade reset to the default. PMM now also creates its built-in alert rules when Grafana uses an external PostgreSQL database without TLS through `GF_DATABASE_URL`. PMM Server no longer records its database passwords in `pg_stat_statements` either, where Query Analytics for PMM Server's own PostgreSQL database could show them.
- [PMM-15965](https://perconadev.atlassian.net/browse/PMM-15965): Fixed an issue where the replica set filter on the [MongoDB Collections Overview](../reference/dashboards/dashboard-mongodb-collection_overview.md), [MongoDB Unused Indexes](../reference/dashboards/dashboard-mongodb-unused-indexes.md) and [MongoDB Oplog Details](../reference/dashboards/dashboard-mongodb-oplog-details.md) dashboards could list replica sets from other environments. The **Replication Set** and **Replica Set** filters now list only the replica sets in the selected **Environment**, so choosing one no longer leaves the dashboard empty.

- [PMM-15905](https://perconadev.atlassian.net/browse/PMM-15905): Fixed an issue where clearing the search in an **Inventory** table added `q=undefined` to the page address, so after a reload or from a shared link the table searched for "undefined" and showed no rows.

- [PMM-15901](https://perconadev.atlassian.net/browse/PMM-15901): Fixed an issue where the [Node Summary](../reference/dashboards/dashboard-node-summary.md) dashboard could show information about the wrong node, or miss some of its services. The dashboard now correctly shows the system details of the node you select instead of PMM Server, and lists all its monitored services, including arbiters, ProxySQL and Valkey, with whether each one is up or down. It also has new **Disk Operations** and **Disk IO Utilization** panels, so you can spot when the node's disks are overloaded.
- [PMM-16036](https://perconadev.atlassian.net/browse/PMM-16036): Fixed the **Queued Operations** and **Reads & Writes** panels on the [MongoDB Router Summary](../reference/dashboards/dashboard-mongodb-router-summary.md) dashboard showing no data for mongos routers on MongoDB 8.1 and later. On these versions, the panels now show the operations queued and running at the router's normal-priority ingress admission queue.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
